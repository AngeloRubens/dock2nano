package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
	"github.com/AngeloRubens/dock2nano/internal/twin"
)

// The libc twin rule: an image whose tag is Alpine-based (musl) is observed
// and packaged as the glibc image of the same version, when that exists.
// --no-libc-swap turns it off. The files of the user are never changed: an
// image of a service is replaced in the run, and a Dockerfile is built from a
// copy in a temporary directory.

// swapLine is the line printed, and put in the report, for a swap.
func swapLine(service, from, to, where string) string {
	return fmt.Sprintf("service %s: image %s (Alpine, musl) replaced by %s (glibc), same version; check the result%s", service, from, to, where)
}

// twinResolver gives the first candidate that is on this machine or that the
// registry has.
func (a *App) twinResolver(ctx context.Context) twin.Resolve {
	return func(cands []string) (string, error) {
		for _, c := range cands {
			has, err := a.Docker.HasImage(ctx, c)
			if err != nil {
				return "", err
			}
			if has {
				return c, nil
			}
			ok, err := a.Docker.ManifestExists(ctx, c)
			if err != nil {
				return "", err
			}
			if ok {
				return c, nil
			}
		}
		return "", nil
	}
}

// keptAlpine ends the warning of a lookup that failed.
const keptAlpine = "the Alpine (musl) image is kept, so the program may not start on nanos (docs/limits.md, FUTEX_REQUEUE missing in nanos and Alpine redis does not start)"

// lookupFailure says how many attempts were made and the last error.
func lookupFailure(err error) string {
	var le *docker.LookupError
	if errors.As(err, &le) {
		return fmt.Sprintf("%d %s, last error: %v", le.Attempts, attemptsWord(le.Attempts), le.Err)
	}
	return fmt.Sprintf("last error: %v", err)
}

func attemptsWord(n int) string {
	if n == 1 {
		return "attempt"
	}
	return "attempts"
}

// twinSay prints a line of the rule and keeps it for the report of the service.
func (a *App) twinSay(rs *runState, service, line string, warning bool) {
	if warning {
		fmt.Fprintf(a.Stderr, "service %s: warning: %s\n", service, line)
		rs.twinNotes[service] = append(rs.twinNotes[service], fmt.Sprintf("service %s: %s", service, line))
		return
	}
	fmt.Fprintln(a.Stderr, line)
	rs.twinNotes[service] = append(rs.twinNotes[service], line)
}

// libcImage returns the image to observe for a service that is only an image:
// the glibc twin when the image is Alpine-based and the twin exists, else the
// image itself.
func (a *App) libcImage(ctx context.Context, s *compose.Service, rs *runState) string {
	cands, ok := twin.Candidates(s.Image)
	if !ok {
		return s.Image
	}
	got, err := a.twinResolver(ctx)(cands)
	switch {
	case err != nil:
		a.twinSay(rs, s.Name, fmt.Sprintf("image %s is Alpine and its glibc twin could not be looked up (%s); %s", s.Image, lookupFailure(err), keptAlpine), true)
		return s.Image
	case got == "":
		a.twinSay(rs, s.Name, fmt.Sprintf("image %s is Alpine and no glibc twin was found (tried %s); the Alpine image is kept", s.Image, strings.Join(cands, ", ")), true)
		return s.Image
	}
	a.twinSay(rs, s.Name, swapLine(s.Name, s.Image, got, ""), false)
	return got
}

// libcDockerfile applies the rule to the FROM lines of the Dockerfile of a
// build. It returns the path of a copy of the Dockerfile with the twins in its
// FROM lines and the function that removes it, or "" when no line changes. The
// Dockerfile of the user is not written.
func (a *App) libcDockerfile(ctx context.Context, s *compose.Service, bo docker.BuildOptions, rs *runState) (string, func(), error) {
	f, err := dockerfile.ParseFile(bo.Dockerfile)
	if err != nil {
		// docker says what is wrong with the file
		return "", nil, nil
	}
	last := -1
	if bo.Target != "" {
		if t := f.Stage(bo.Target); t != nil {
			for i, st := range f.Stages {
				if st == t {
					last = i
				}
			}
		}
	}
	ds, err := twin.Plan(f, last, a.twinResolver(ctx))
	if err != nil {
		a.twinSay(rs, s.Name, fmt.Sprintf("the Alpine images of the Dockerfile could not be looked up for a glibc twin (%s); the Dockerfile is built as it is, with its Alpine (musl) images, so the program may not start on nanos (docs/limits.md, FUTEX_REQUEUE missing in nanos and Alpine redis does not start)", lookupFailure(err)), true)
		return "", nil, nil
	}
	swapped := false
	for _, d := range ds {
		where := fmt.Sprintf(" (FROM at line %d of the Dockerfile, built from a copy; the file is not changed)", d.Line)
		if d.Twin != "" {
			swapped = true
			a.twinSay(rs, s.Name, swapLine(s.Name, d.Base, d.Twin, where), false)
			continue
		}
		a.twinSay(rs, s.Name, fmt.Sprintf("%s (FROM %s at line %d of the Dockerfile)", d.Note, d.Base, d.Line), true)
	}
	if !swapped {
		return "", nil, nil
	}
	text, err := os.ReadFile(bo.Dockerfile)
	if err != nil {
		return "", nil, nil
	}
	out, err := twin.Rewrite(string(text), ds)
	if err != nil {
		a.twinSay(rs, s.Name, fmt.Sprintf("the copy of the Dockerfile with the glibc twins could not be made (%v); the Dockerfile is built as it is", err), true)
		return "", nil, nil
	}
	dir, err := os.MkdirTemp("", ToolName+"-twin-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.RemoveAll(dir) }
	path := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(path, []byte(out), 0o600); err != nil {
		cleanup()
		return "", nil, err
	}
	// docker reads NAME.dockerignore beside the Dockerfile before the .dockerignore of the context
	if ign, err := os.ReadFile(bo.Dockerfile + ".dockerignore"); err == nil {
		if err := os.WriteFile(path+".dockerignore", ign, 0o600); err != nil {
			cleanup()
			return "", nil, err
		}
	}
	return path, cleanup, nil
}
