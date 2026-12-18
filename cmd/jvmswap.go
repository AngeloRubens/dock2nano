package cmd

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/jvmswap"
)

// The JVM swap, the second strategy for a Java image on Alpine (musl) that
// the libc twin rule could not replace: a musl JVM does not start on nanos
// (docs/jvm-glibc.md). The image is replaced by a derived image: the glibc
// Eclipse Temurin JVM of the same major version with the files of the
// application, the user, the environment and the start of the original on it.
// --no-jvm-swap turns it off, and so does --no-libc-swap.

// ImageFiles opens an image to read its files without running it.
type ImageFiles interface {
	OpenImage(ctx context.Context, image string) (ImageReader, error)
}

// ImageReader reads the files of one image. Close must be called.
type ImageReader interface {
	// ReadFile reads up to max bytes of a file; found is false when the path
	// is not in the image.
	ReadFile(ctx context.Context, p string, max int64) (data []byte, found bool, err error)
	// Walk calls fn for the path and everything below it.
	Walk(ctx context.Context, p string, fn func(docker.FileEntry) error) (found bool, err error)
	Close() error
}

// dockerFiles adapts *docker.Client to ImageFiles.
type dockerFiles struct{ c *docker.Client }

func (d dockerFiles) OpenImage(ctx context.Context, image string) (ImageReader, error) {
	f, err := d.c.OpenImage(ctx, image)
	if err != nil {
		return nil, err
	}
	return f, nil
}

// maxMuslListed is how many files of the scan are named in the warning.
const maxMuslListed = 20

// jvmSwapNotApplied is the end of the warning of a swap that did not happen.
const jvmSwapNotApplied = "the Alpine image is kept, so the JVM may not start on nanos (docs/jvm-glibc.md)"

// jvmSwap applies the second strategy to the image of a service, whose
// configuration is img. It returns the derived image and its configuration, or
// "" when the image is kept: not Java, not Alpine, or a step that failed (a
// warning says why). An error is returned only when the run was interrupted.
func (a *App) jvmSwap(ctx context.Context, s *compose.Service, rs *runState, image string, img *docker.ImageConfig) (string, *docker.ImageConfig, error) {
	if a.Files == nil || img == nil || !jvmswap.IsJava(img.Env, img.Entrypoint, img.Cmd) {
		return "", nil, nil
	}
	rd, err := a.Files.OpenImage(ctx, image)
	if err != nil {
		if interrupted(ctx, err) {
			return "", nil, fmt.Errorf("interrupted while reading the Java image %s: %w", image, err)
		}
		a.twinSay(rs, s.Name, fmt.Sprintf("image %s is a Java image and could not be opened to see whether its JVM is musl (%v); the image is kept", image, err), true)
		return "", nil, nil
	}
	defer rd.Close()
	has := func(p string) (bool, error) {
		_, found, err := rd.ReadFile(ctx, p, 1)
		return found, err
	}
	musl := false
	for _, p := range []string{"/etc/alpine-release", "/lib/ld-musl-x86_64.so.1", "/lib/ld-musl-aarch64.so.1"} {
		found, err := has(p)
		if err != nil {
			if interrupted(ctx, err) {
				return "", nil, fmt.Errorf("interrupted while reading the Java image %s: %w", image, err)
			}
			a.twinSay(rs, s.Name, fmt.Sprintf("image %s is a Java image and its files could not be read to see whether its JVM is musl (%v); the image is kept", image, err), true)
			return "", nil, nil
		}
		if found {
			musl = true
			break
		}
	}
	if !musl {
		return "", nil, nil
	}
	fail := func(why string) (string, *docker.ImageConfig, error) {
		a.twinSay(rs, s.Name, fmt.Sprintf("image %s is a Java program on an Alpine (musl) JVM and its JVM could not be replaced by a glibc one: %s; %s", image, why, jvmSwapNotApplied), true)
		return "", nil, nil
	}
	// a read or a copy that failed: the run may have been interrupted
	stepFail := func(err error, what string) (string, *docker.ImageConfig, error) {
		if interrupted(ctx, err) {
			return "", nil, fmt.Errorf("interrupted while replacing the JVM of image %s: %w", image, err)
		}
		return fail(fmt.Sprintf("%s failed (%v)", what, err))
	}

	javaHome, _ := jvmswap.EnvValue(img.Env, "JAVA_HOME")
	version, _ := jvmswap.EnvValue(img.Env, "JAVA_VERSION")
	major, ok := jvmswap.Major(version)
	if !ok && javaHome != "" {
		rel, found, err := rd.ReadFile(ctx, path.Join(javaHome, "release"), 64<<10)
		if err != nil {
			return stepFail(err, "reading "+path.Join(javaHome, "release"))
		}
		if found {
			for _, line := range strings.Split(string(rel), "\n") {
				if v, ok := strings.CutPrefix(strings.TrimSpace(line), "JAVA_VERSION="); ok {
					version = strings.Trim(v, `"`)
					major, ok = jvmswap.Major(version)
					break
				}
			}
		}
	}
	if major == 0 {
		return fail("the version of Java is not in JAVA_VERSION or in the release file of JAVA_HOME")
	}
	jdk := false
	if javaHome != "" {
		jdk, err = has(path.Join(javaHome, "bin/javac"))
		if err != nil {
			return stepFail(err, "reading the JDK")
		}
	}
	_ = jdk
	base := jvmswap.BaseImage(major, false)
	resolve, tl := a.twinResolver(ctx)
	got, err := resolve([]string{base})
	switch {
	case err != nil && interrupted(ctx, err):
		return "", nil, fmt.Errorf("interrupted while looking up %s: %w", base, err)
	case err != nil:
		return fail(fmt.Sprintf("the glibc image %s could not be looked up (%s)", base, lookupFailure(err)))
	case got == "":
		return fail(fmt.Sprintf("the glibc image %s does not exist", base))
	}

	var passwd, group []byte
	if strings.TrimSpace(img.User) != "" {
		for _, f := range []struct {
			p   string
			dst *[]byte
		}{{"/etc/passwd", &passwd}, {"/etc/group", &group}} {
			data, _, err := rd.ReadFile(ctx, f.p, 1<<20)
			if err != nil {
				return stepFail(err, "reading "+f.p)
			}
			*f.dst = data
		}
	}
	user, err := jvmswap.ResolveUser(img.User, string(passwd), string(group))
	if err != nil {
		return fail(err.Error())
	}

	cands, skipped := jvmswap.Candidates(img.WorkingDir, img.Entrypoint, img.Cmd, img.Env, javaHome)
	var copies, absent []string
	var musls []string
	seenMusl := map[string]bool{}
	for _, c := range cands {
		covered := false
		for _, p := range copies {
			if c.Path == p || strings.HasPrefix(c.Path, p+"/") {
				covered = true
			}
		}
		if covered {
			continue
		}
		found, err := rd.Walk(ctx, c.Path, func(e docker.FileEntry) error {
			if why := jvmswap.MuslFile(e.Name, e.Head); why != "" && !seenMusl[e.Name] {
				seenMusl[e.Name] = true
				musls = append(musls, fmt.Sprintf("%s (%s)", e.Name, why))
			}
			return nil
		})
		if err != nil {
			return stepFail(err, "reading "+c.Path)
		}
		if !found {
			absent = append(absent, c.Path)
			continue
		}
		copies = append(copies, c.Path)
	}
	copies = jvmswap.Outermost(copies)
	if len(copies) == 0 {
		return fail("no path of the application (WORKDIR, or a path of the entrypoint, the command or the environment) was found in the image")
	}
	envPlan, err := jvmswap.EnvPlan(img.Env, javaHome)
	if err != nil {
		return fail(err.Error())
	}
	spec := jvmswap.Spec{
		Base: got, Original: image, Account: user.Create, Copies: copies,
		Env: envPlan.Keep, WorkDir: img.WorkingDir, User: img.User,
		Expose: img.ExposedPorts, Entrypoint: img.Entrypoint, Cmd: img.Cmd,
	}
	if user.Create != nil {
		spec.Chown = fmt.Sprintf("%d:%d", user.Create.UID, user.Create.GID)
	}
	text, err := jvmswap.Dockerfile(spec)
	if err != nil {
		return fail(err.Error())
	}
	dir, err := os.MkdirTemp("", ToolName+"-jvm-")
	if err != nil {
		return fail(err.Error())
	}
	defer os.RemoveAll(dir)
	dfPath := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(dfPath, []byte(text), 0o600); err != nil {
		return fail(err.Error())
	}
	tag := jvmTag(s.Name, img.ID)
	if err := a.Docker.Build(ctx, docker.BuildOptions{Context: dir, Dockerfile: dfPath, Tag: tag, Quiet: true}); err != nil {
		if interrupted(ctx, err) {
			return "", nil, fmt.Errorf("interrupted while building the image with %s: %w", got, err)
		}
		return fail(fmt.Sprintf("the build of the derived image on %s failed (%v)", got, err))
	}
	cfg, err := a.Docker.Inspect(ctx, tag)
	if err != nil {
		return stepFail(err, "reading the derived image "+tag)
	}
	a.jvmSwapNotes(rs, s.Name, jvmReport{
		Image: image, Base: got, Tag: tag, Local: tl.local[got], Version: version, NewVersion: envOf(cfg, "JAVA_VERSION"),
		JavaHome: javaHome, Copies: copies, Absent: absent, Skipped: skipped, Env: envPlan,
		User: user, UserName: img.User, Musl: musls, Img: img,
	})
	return tag, cfg, nil
}

func envOf(c *docker.ImageConfig, name string) string {
	if c == nil {
		return ""
	}
	v, _ := jvmswap.EnvValue(c.Env, name)
	return v
}

// jvmTag names the derived image of a service: one per service and per
// original image.
func jvmTag(service, id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		id = id[:12]
	}
	if id == "" {
		id = "latest"
	}
	return ToolName + "/jvm/" + tagComponent(service) + ":" + tagComponent(id)
}

// jvmReport is what the notes of a swap say.
type jvmReport struct {
	Image, Base, Tag    string
	Local               bool
	Version, NewVersion string
	JavaHome            string
	Copies, Absent      []string
	Skipped             []jvmswap.Skipped
	Env                 jvmswap.EnvResult
	User                jvmswap.UserResult
	UserName            string
	Musl                []string
	Img                 *docker.ImageConfig
}

// jvmSwapNotes says the swap: it is never silent. Each line is printed as a
// warning and put in the report of the service.
func (a *App) jvmSwapNotes(rs *runState, name string, r jvmReport) {
	say := func(format string, args ...any) { a.twinSay(rs, name, fmt.Sprintf(format, args...), true) }
	local := ""
	if r.Local {
		local = " (an image of that name found on this machine was used, the registry was not asked)"
	}
	say("image %s is a Java program on an Alpine (musl) JVM and has no glibc twin; its JVM was replaced by %s (glibc)%s, in the derived image %s: the files of the application, the user, the environment and the start of the original were put on it. This is an approximation, to be reviewed: the application may use native libraries linked to musl, and the JVM differs from the original (JAVA_VERSION of the original %s, of the base %s). --no-jvm-swap keeps the original (docs/jvm-glibc.md)",
		r.Image, r.Base, local, r.Tag, orNone(r.Version), orNone(r.NewVersion))
	say("image %s: paths copied from the original: %s", r.Image, strings.Join(r.Copies, ", "))
	if len(r.Absent) > 0 {
		say("image %s: paths named by the image that are not in it, so not copied: %s", r.Image, strings.Join(r.Absent, ", "))
	}
	if len(r.Skipped) > 0 {
		var l []string
		for _, s := range r.Skipped {
			l = append(l, s.Path+" ("+s.Reason+")")
		}
		say("image %s: paths named by the image that are not copied: %s", r.Image, strings.Join(l, ", "))
	}
	var parts []string
	if len(r.Env.Keep) > 0 {
		var names []string
		for _, e := range r.Env.Keep {
			names = append(names, e.Name)
		}
		parts = append(parts, "kept: "+strings.Join(names, ", "))
	}
	if len(r.Env.Dropped) > 0 {
		parts = append(parts, "left out, the base sets them: "+strings.Join(r.Env.Dropped, ", "))
	}
	if len(r.Env.Changed) > 0 {
		parts = append(parts, "kept in part: "+strings.Join(r.Env.Changed, "; "))
	}
	if len(parts) == 0 {
		parts = append(parts, "the image has none")
	}
	say("image %s: environment %s; WORKDIR, USER, EXPOSE, ENTRYPOINT and CMD are those of the original; labels and VOLUME are not carried", r.Image, strings.Join(parts, "; "))
	if r.JavaHome != "" && r.JavaHome != jvmswap.JavaHomeOfBase && r.Img != nil {
		if mentions(r.Img, r.JavaHome) {
			say("image %s: its JAVA_HOME was %s and the base has %s; the entrypoint, the command or the environment name the old path, which the derived image does not have", r.Image, r.JavaHome, jvmswap.JavaHomeOfBase)
		}
	}
	say("image %s: %s", r.Image, r.User.Note)
	if len(r.Musl) > 0 {
		list := r.Musl
		more := ""
		if len(list) > maxMuslListed {
			more = fmt.Sprintf(" and %d more", len(list)-maxMuslListed)
			list = list[:maxMuslListed]
		}
		say("image %s: %d copied files are linked to musl and will not load on glibc: %s%s", r.Image, len(r.Musl), strings.Join(list, ", "), more)
	}
}

func orNone(s string) string {
	if s == "" {
		return "not set"
	}
	return s
}

// mentions reports whether the entrypoint, the command or a variable that is
// kept names the path.
func mentions(img *docker.ImageConfig, p string) bool {
	for _, l := range [][]string{img.Entrypoint, img.Cmd, img.Env} {
		for _, w := range l {
			if strings.Contains(w, p) && !strings.HasPrefix(w, "JAVA_HOME=") && !strings.HasPrefix(w, "PATH=") && !strings.HasPrefix(w, "LD_LIBRARY_PATH=") {
				return true
			}
		}
	}
	return false
}
