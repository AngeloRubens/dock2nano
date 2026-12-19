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
// and packaged as the glibc image of the same tag without the Alpine part,
// when that exists.
// --no-libc-swap turns it off. The files of the user are never changed: an
// image of a service is replaced in the run, and a Dockerfile is built from a
// copy in a temporary directory.

// swapLine is the line printed, and put in the report, for a swap.
// extra says what the reader should know about the pick: a local image of
// that tag was taken before the registry was asked, and a floating tag.
func swapLine(service, from, to, where string, local bool) string {
	var extra string
	if local {
		extra += "; an image " + to + " found on this machine was used, the registry was not asked, so it may not be the current one"
	}
	if strings.HasSuffix(to, ":latest") {
		extra += "; " + from + " has a floating tag, so the twin is the floating " + to
	}
	return fmt.Sprintf("service %s: image %s (Alpine, musl) replaced by %s (glibc), same tag without the Alpine part%s; check the result%s", service, from, to, extra, where)
}

// interrupted reports whether a lookup ended because the run was cancelled.
func interrupted(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, context.Canceled)
}

// twinLookup records which candidates were taken from this machine.
type twinLookup struct{ local map[string]bool }

// twinResolver gives the first candidate that is on this machine or that the
// registry has.
func (a *App) twinResolver(ctx context.Context) (twin.Resolve, *twinLookup) {
	tl := &twinLookup{local: map[string]bool{}}
	return func(cands []string) (string, error) {
		for _, c := range cands {
			has, err := a.Docker.HasImage(ctx, c)
			if err != nil {
				return "", err
			}
			if has {
				tl.local[c] = true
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
	}, tl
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
func (rs *runState) setTwinWhy(service, why string) {
	if rs.twinWhy == nil {
		rs.twinWhy = map[string]string{}
	}
	rs.twinWhy[service] = why
}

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
func (a *App) libcImage(ctx context.Context, s *compose.Service, rs *runState) (string, error) {
	cands, ok := twin.Candidates(s.Image)
	if !ok {
		if twin.HasDigest(s.Image) && twin.IsAlpine(s.Image) {
			a.twinSay(rs, s.Name, fmt.Sprintf("image %s is Alpine and is pinned by a digests, which names that exact image, so it has no glibc twin; the Alpine image is kept", s.Image), true)
			rs.setTwinWhy(s.Name, "is pinned by a digest, which names that exact image, so it has no glibc twin")
		}
		return s.Image, nil
	}
	resolve, tl := a.twinResolver(ctx)
	got, err := resolve(cands)
	switch {
	case err != nil && interrupted(ctx, err):
		return s.Image, fmt.Errorf("interrupted while looking up the glibc twin of image %s: %w", s.Image, err)
	case err != nil:
		a.twinSay(rs, s.Name, fmt.Sprintf("image %s is Alpine and its glibc twin could not be looked up (%s); %s", s.Image, lookupFailure(err), keptAlpine), true)
		rs.setTwinWhy(s.Name, fmt.Sprintf("may have a glibc twin, but the lookup failed (%s), so none was used", lookupFailure(err)))
		return s.Image, nil
	case got == "":
		a.twinSay(rs, s.Name, fmt.Sprintf("image %s is Alpine and no glibc twin was found (tried %s); the Alpine image is kept", s.Image, strings.Join(cands, ", ")), true)
		rs.setTwinWhy(s.Name, fmt.Sprintf("has no glibc twin (tried %s)", strings.Join(cands, ", ")))
		return s.Image, nil
	}
	a.twinSay(rs, s.Name, swapLine(s.Name, s.Image, got, "", tl.local[got]), false)
	return got, nil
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
	resolve, tl := a.twinResolver(ctx)
	ds, err := twin.PlanWithArgs(f, last, resolve, bo.Args)
	if err != nil {
		if interrupted(ctx, err) {
			return "", nil, fmt.Errorf("interrupted while looking up the glibc twins of the Dockerfile: %w", err)
		}
		a.twinSay(rs, s.Name, fmt.Sprintf("the Alpine images of the Dockerfile could not be looked up for a glibc twin (%s); the Dockerfile is built as it is, with its Alpine (musl) images, so the program may not start on nanos (docs/limits.md, FUTEX_REQUEUE missing in nanos and Alpine redis does not start)", lookupFailure(err)), true)
		rs.setTwinWhy(s.Name, fmt.Sprintf("may have glibc twins in its Dockerfile, but the lookup failed (%s), so none was used", lookupFailure(err)))
		return "", nil, nil
	}
	swapped := false
	for _, d := range ds {
		if d.Twin != "" {
			swapped = true
			continue
		}
		kind := d.Kind
		if kind == "" {
			kind = "FROM"
		}
		a.twinSay(rs, s.Name, fmt.Sprintf("%s (%s %s at line %d of the Dockerfile)", d.Note, kind, d.Base, d.Line), true)
		rs.setTwinWhy(s.Name, fmt.Sprintf("kept an Alpine stage of its Dockerfile: %s (%s %s at line %d)", d.Note, kind, d.Base, d.Line))
	}
	if !swapped {
		return "", nil, nil
	}
	text, err := os.ReadFile(bo.Dockerfile)
	if err != nil {
		a.twinSay(rs, s.Name, fmt.Sprintf("the copy of the Dockerfile with the glibc twins could not be made (the Dockerfile could not be read: %v); the Dockerfile is built as it is, with its Alpine (musl) images", err), true)
		return "", nil, nil
	}
	out, err := twin.Rewrite(string(text), ds)
	if err != nil {
		a.twinSay(rs, s.Name, fmt.Sprintf("the copy of the Dockerfile with the glibc twins could not be made (%v); the Dockerfile is built as it is, with its Alpine (musl) images", err), true)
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
	// the copy is made: now the swaps are said
	for _, d := range ds {
		if d.Twin != "" {
			where := fmt.Sprintf(" (FROM at line %d of the Dockerfile, built from a copy; the file is not changed)", d.Line)
			a.twinSay(rs, s.Name, swapLine(s.Name, d.Base, d.Twin, where, tl.local[d.Twin]), false)
			if rs.twinSwaps == nil {
				rs.twinSwaps = map[string][]string{}
			}
			rs.twinSwaps[s.Name] = append(rs.twinSwaps[s.Name], fmt.Sprintf("%s to %s (line %d)", d.Base, d.Twin, d.Line))
		}
	}
	return path, cleanup, nil
}
