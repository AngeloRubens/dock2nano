package cmd

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/gen"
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

// jvmMkdirTemp and jvmWriteFile are the file calls of the swap, replaced by the tests.
var (
	jvmMkdirTemp = os.MkdirTemp
	jvmWriteFile = os.WriteFile
)

// imageTagger is a Docker that can give an image another name.
type imageTagger interface {
	TagImage(ctx context.Context, image, tag string) error
}

// imageRemover is a Docker that can remove an image.
type imageRemover interface {
	RemoveImage(ctx context.Context, image string) error
}

// defaultJVMDir is where the openjdk package of Alpine puts the JVM when the
// image has no JAVA_HOME (java is /usr/bin/java, a link into it).
const defaultJVMDir = "/usr/lib/jvm/default-jvm"

// jvmDefaultPath is the PATH of an image that has none.
const jvmDefaultPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// jvmSwap applies the second strategy to the image of a service, whose
// configuration is img. It returns the derived image and its configuration, or
// "" when the image is kept: not Java, not musl, or a step that failed (a
// warning says why). An error is returned only when the run was interrupted.
// The command, the working directory and the environment are those of the
// service, the fields of the compose file over the ones of the image.
func (a *App) jvmSwap(ctx context.Context, s *compose.Service, rs *runState, dir, image string, img *docker.ImageConfig) (string, *docker.ImageConfig, error) {
	if a.Files == nil || img == nil {
		return "", nil, nil
	}
	ep, cmd := img.Entrypoint, img.Cmd
	if e, c, err := gen.EffectiveCommand(s, img, a.LookupEnv); err == nil {
		ep, cmd = nil, c
		if e != nil {
			ep = *e
		}
	}
	workdir := img.WorkingDir
	if s.WorkingDir != "" {
		workdir = s.WorkingDir
	}
	env := append(slices.Clone(img.Env), a.serviceEnv(s, dir)...)
	if !jvmswap.IsJava(env, ep, cmd) {
		return "", nil, nil
	}
	// the files are read from the image by its ID when it has one, as they are copied from it by its ID: a tag may move meanwhile
	open := image
	if img.ID != "" {
		open = img.ID
	}
	rd, err := a.Files.OpenImage(ctx, open)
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
	imagePath := jvmDefaultPath
	if v, ok := jvmswap.EnvValue(env, "PATH"); ok {
		imagePath = v
	}
	javaHome, _ := jvmswap.EnvValue(img.Env, "JAVA_HOME")
	jvmDir := javaHome
	if jvmDir == "" {
		jvmDir = defaultJVMDir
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

	// is the JVM musl: the interpreter of its java file says it; the markers of Alpine only when no java file can be read
	readFail := func(err error) (string, *docker.ImageConfig, error) {
		if interrupted(ctx, err) {
			return "", nil, fmt.Errorf("interrupted while reading the Java image %s: %w", image, err)
		}
		a.twinSay(rs, s.Name, fmt.Sprintf("image %s is a Java image and its files could not be read to see whether its JVM is musl (%v); the image is kept", image, err), true)
		return "", nil, nil
	}
	javas := []string{path.Join(jvmDir, "bin/java")}
	if javaHome == "" {
		for _, d := range strings.Split(imagePath, ":") {
			if path.IsAbs(d) {
				javas = append(javas, path.Join(d, "java"))
			}
		}
	}
	musl, decided, loader, javaFound := false, false, "", ""
	for i, j := range javas {
		head, found, err := rd.ReadFile(ctx, j, jvmswap.HeadSize)
		if err != nil {
			return readFail(err)
		}
		if !found {
			continue
		}
		if m, known := jvmswap.MuslJava(head); known {
			musl, decided, loader = m, true, jvmswap.LoaderOf(head)
			if i > 0 {
				javaFound = j
			}
			break
		}
	}
	alpine := func() (bool, error) {
		for _, p := range []string{"/etc/alpine-release", "/lib/ld-musl-x86_64.so.1", "/lib/ld-musl-aarch64.so.1"} {
			found, err := has(p)
			if err != nil || found {
				return found, err
			}
		}
		return false, nil
	}
	if !decided {
		m, err := alpine()
		if err != nil {
			return readFail(err)
		}
		musl = m
	} else if !musl {
		// a java that names the glibc loader on an Alpine image is a real glibc one only when the glibc of Alpine is there:
		// libc6-compat and gcompat give the same loader name over musl. Never silent.
		isAlpine, err := alpine()
		if err != nil {
			return readFail(err)
		}
		if isAlpine && !strings.Contains(loader, "glibc-compat") {
			compat, err := has("/usr/glibc-compat")
			if err != nil {
				return readFail(err)
			}
			if !compat {
				a.twinSay(rs, s.Name, fmt.Sprintf("image %s is a Java image on Alpine whose java names the glibc loader %s and the image has no /usr/glibc-compat: a compatibility layer over musl (libc6-compat, gcompat) gives that name, so the JVM may be musl underneath and may not start on nanos; the Alpine Java image is kept, not replaced (docs/jvm-glibc.md)", image, loader), true)
			}
		}
	}
	if !musl {
		return "", nil, nil
	}
	if javaFound != "" && javaHome == "" {
		// the JVM was found through the PATH: its home is the JAVA_HOME of the original, for what is copied and what is left out
		home, system, ok := jvmswap.JVMHomeOfJava(javaFound)
		switch {
		case !ok:
			return fail(fmt.Sprintf("the java file %s of the original is found through the PATH and is not in a bin directory of a JVM, so the JVM home cannot be told and could be copied over the glibc JVM", javaFound))
		case !system:
			javaHome, jvmDir = home, home
		}
	}

	version, _ := jvmswap.EnvValue(img.Env, "JAVA_VERSION")
	major, ok := jvmswap.Major(version)
	if !ok {
		rel, found, err := rd.ReadFile(ctx, path.Join(jvmDir, "release"), 64<<10)
		if err != nil {
			return stepFail(err, "reading "+path.Join(jvmDir, "release"))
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
		return fail("the version of Java is not in JAVA_VERSION or in the release file of JAVA_HOME (without JAVA_HOME, of " + defaultJVMDir + ", where the openjdk package of Alpine puts it); the JVM of this image is not supported")
	}
	jdk, err := has(path.Join(jvmDir, "bin/javac"))
	if err != nil {
		return stepFail(err, "reading the JDK")
	}
	base := jvmswap.BaseImage(major, jdk)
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

	// the base is opened only when a program of the start that is not copied must be looked for in it
	var baseRd ImageReader
	defer func() {
		if baseRd != nil {
			baseRd.Close()
		}
	}()
	baseHas := func(p string) (bool, error) {
		if p != "" {
			return true, nil
		}
		if baseRd == nil {
			b, err := a.Files.OpenImage(ctx, got)
			if err != nil {
				return false, err
			}
			baseRd = b
		}
		_, found, err := baseRd.ReadFile(ctx, p, 1)
		return found, err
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

	cands, skipped := jvmswap.Candidates(workdir, ep, cmd, env, javaHome)
	for _, k := range skipped {
		if k.Blocks {
			return fail(fmt.Sprintf("the path %s is named by the image and %s; the JVM is not swapped when the files of the application are in a directory that holds it", k.Path, k.Reason))
		}
	}
	// the files of the program of the start that lie in /usr/local or /usr/share are copied, as the ones of -jar and -cp
	extra := jvmswap.StartTargets(ep, cmd)
	prog := jvmswap.Program(ep, cmd)
	progPath := ""
	if prog != "" {
		switch {
		case path.IsAbs(prog):
			progPath = path.Clean(prog)
		case strings.Contains(prog, "/"):
			progPath = path.Join(path.Join("/", workdir), prog)
		default:
			for _, d := range strings.Split(imagePath, ":") {
				if !path.IsAbs(d) {
					continue
				}
				found, err := has(path.Join(d, prog))
				if err != nil {
					return stepFail(err, "looking for the program "+prog)
				}
				if found {
					progPath = path.Join(d, prog)
					break
				}
			}
			if progPath == "" {
				return fail(fmt.Sprintf("the program %s of the start was not found in the PATH of the image (%s)", prog, imagePath))
			}
		}
		extra = append(extra, progPath)
	}
	for _, p := range extra {
		// java itself is the JVM of the base, wherever the original had it
		if path.Base(p) == "java" {
			continue
		}
		if jvmswap.CopyableSystem(p) || jvmswap.Excluded(p, javaHome) == "" {
			cands = append(cands, jvmswap.Candidate{Path: p, Source: "START"})
		}
	}
	var copies, absent, links []string
	var musls []string
	seenMusl := map[string]bool{}
	// scan walks a path of the original and lists its musl files. A path that is a link is followed, as COPY follows it:
	// what the target holds is copied, so the target is scanned too.
	var scan func(p string, depth int) (bool, error)
	scan = func(p string, depth int) (bool, error) {
		link := ""
		found, err := rd.Walk(ctx, p, func(e docker.FileEntry) error {
			if e.Name == p && e.Link != "" {
				link = e.Link
			}
			if why := jvmswap.MuslFile(e.Name, e.Head); why != "" && !seenMusl[e.Name] {
				seenMusl[e.Name] = true
				musls = append(musls, fmt.Sprintf("%s (%s)", e.Name, why))
			}
			return nil
		})
		if err != nil || !found || link == "" {
			return found, err
		}
		target := link
		if !path.IsAbs(target) {
			target = path.Join(path.Dir(p), target)
		}
		target = path.Clean(target)
		if depth >= 8 {
			links = append(links, p+" -> "+target+" (too many links, the target is not scanned)")
			return found, nil
		}
		tfound, err := scan(target, depth+1)
		if err != nil {
			return found, err
		}
		if !tfound {
			target += " (not in the image)"
		}
		links = append(links, p+" -> "+target)
		return found, nil
	}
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
		found, err := scan(c.Path, 0)
		if err != nil {
			return stepFail(err, "reading "+c.Path)
		}
		if !found {
			if !slices.Contains(absent, c.Path) {
				absent = append(absent, c.Path)
			}
			continue
		}
		copies = append(copies, c.Path)
	}
	copies = jvmswap.Outermost(copies)
	if len(copies) == 0 {
		return fail("no path of the application (WORKDIR, or a path of the entrypoint, the command or the environment) was found in the image")
	}
	// the program of the start is in the derived image: copied, or a program of the system or of the JVM that the base has
	if progPath != "" && path.Base(progPath) != "java" {
		in := false
		for _, c := range copies {
			if jvmswap.Under(progPath, c) {
				in = true
			}
		}
		switch {
		case in:
			// a script that is copied needs its interpreter: the one of the base is used when it is not copied too
			head, found, err := rd.ReadFile(ctx, progPath, 256)
			if err != nil {
				return stepFail(err, "reading "+progPath)
			}
			if interp := jvmswap.ShebangInterpreter(head); found && interp != "" {
				covered := false
				for _, c := range copies {
					if jvmswap.Under(interp, c) {
						covered = true
					}
				}
				if !covered {
					ok, err := baseHas(interp)
					if err != nil {
						return stepFail(err, "looking for "+interp+" in the base "+got)
					}
					if !ok {
						return fail(fmt.Sprintf("the script %s of the start names the interpreter %s, which the base %s does not have", progPath, interp, got))
					}
				}
			}
		case jvmswap.CopyableSystem(progPath) || jvmswap.Excluded(progPath, javaHome) == "":
			return fail(fmt.Sprintf("the program %s of the start (%s) is not among the copied paths: it is not in the image", prog, progPath))
		default:
			// a program of the system of the original (tini, su-exec, sh): the derived image has the one of the base, if the base has one
			ok, err := baseHas(progPath)
			if err != nil {
				return stepFail(err, "looking for "+progPath+" in the base "+got)
			}
			if !ok {
				return fail(fmt.Sprintf("the program %s of the start (%s) is a program of the system of the original, and the base %s does not have it", prog, progPath, got))
			}
		}
	}
	envPlan, err := jvmswap.EnvPlan(img.Env, javaHome)
	if err != nil {
		return fail(err.Error())
	}
	// the files are copied from the image by its ID, not by its tag, which may move while the build runs:
	// docker build cannot name an image by its ID in COPY --from, so the ID gets a private tag for the build
	from := image
	var tagger imageTagger
	if t, ok := a.Docker.(imageTagger); ok && img.ID != "" {
		tagger = t
		from = jvmSrcTag(s.Name, img.ID, jvmRunSuffix())
	}
	spec := jvmswap.Spec{
		Base: got, Original: from, Account: user.Create, Copies: copies,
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
	tmp, err := jvmMkdirTemp("", ToolName+"-jvm-")
	if err != nil {
		return fail(err.Error())
	}
	defer os.RemoveAll(tmp)
	dfPath := filepath.Join(tmp, "Dockerfile")
	if err := jvmWriteFile(dfPath, []byte(text), 0o600); err != nil {
		return fail(err.Error())
	}
	tag := jvmTag(s.Name, img.ID)
	if tagger != nil {
		if err := tagger.TagImage(ctx, img.ID, from); err != nil {
			return stepFail(err, "tagging the original image "+img.ID+" as "+from)
		}
		defer func() {
			if err := a.removeTag(from); err != nil {
				a.twinSay(rs, s.Name, fmt.Sprintf("image %s: the private tag %s, made to build the derived image, could not be removed (%v); it stays on this machine, remove it with: docker image rm %s", image, from, err, from), true)
			}
		}()
	}
	if err := a.Docker.Build(ctx, docker.BuildOptions{Context: tmp, Dockerfile: dfPath, Tag: tag, Quiet: true}); err != nil {
		if interrupted(ctx, err) {
			return "", nil, fmt.Errorf("interrupted while building the image with %s: %w", got, err)
		}
		return fail(fmt.Sprintf("the build of the derived image on %s failed (%v)", got, err))
	}
	cfg, err := a.Docker.Inspect(ctx, tag)
	if err != nil {
		// the derived image was built and is not used: it is removed
		removed := a.removeDerived(tag)
		if interrupted(ctx, err) {
			return "", nil, fmt.Errorf("interrupted while replacing the JVM of image %s: %w", image, err)
		}
		return fail(fmt.Sprintf("reading the derived image %s failed (%v); %s", tag, err, removed))
	}
	a.jvmSwapNotes(rs, s.Name, jvmReport{
		Image: image, Base: got, Tag: tag, Local: tl.local[got], Version: version, NewVersion: envOf(cfg, "JAVA_VERSION"),
		JavaHome: javaHome, Copies: copies, Absent: absent, Skipped: skipped, Env: envPlan,
		User: user, UserName: img.User, Musl: musls, Img: img, TwinWhy: rs.twinWhy[s.Name],
		ComposeUser: s.User, Volumes: img.Volumes, Chown: spec.Chown, Links: links,
	})
	return tag, cfg, nil
}

// removeTag removes a private tag that was made for the build; the image stays under its own names.
func (a *App) removeTag(tag string) error {
	r, ok := a.Docker.(imageRemover)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return r.RemoveImage(ctx, tag)
}

// removeDerived removes a derived image that is not used, and says what happened.
func (a *App) removeDerived(tag string) string {
	r, ok := a.Docker.(imageRemover)
	if !ok {
		return "the derived image " + tag + " that was built stays on this machine"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := r.RemoveImage(ctx, tag); err != nil {
		return fmt.Sprintf("the derived image %s that was built could not be removed (%v)", tag, err)
	}
	return "the derived image " + tag + " that was built is removed"
}

func envOf(c *docker.ImageConfig, name string) string {
	if c == nil {
		return ""
	}
	v, _ := jvmswap.EnvValue(c.Env, name)
	return v
}

// jvmRunSuffix is the part of the private tag that belongs to one run: two runs on the same
// daemon with the same service name and the same image do not share the tag, so that the removal
// of one cannot break the build of the other. Replaced by the tests.
var jvmRunSuffix = func() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// jvmSrcTag is the private tag under which the original image is copied from during the build.
// The derived tag (jvmTag) has no part of the run: it is the name that the compose file gets and
// it must stay after the run; two runs build the same image under it.
func jvmSrcTag(service, id, run string) string {
	return strings.Replace(jvmTag(service, id), "/jvm/", "/jvm-src/", 1) + "-" + tagComponent(run)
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
	// TwinWhy is what the libc twin rule found, "" when it had nothing to look for.
	TwinWhy string
	// ComposeUser is the user: of the compose file; Volumes the VOLUME paths of the original image.
	ComposeUser string
	Volumes     []string
	// Chown is the owner given to every copied file, "" when none.
	Chown string
	// Links are the copied paths that are links in the original, each with its target.
	Links []string
}

// jvmSwapNotes says the swap: it is never silent. Each line is printed as a
// warning and put in the report of the service.
func (a *App) jvmSwapNotes(rs *runState, name string, r jvmReport) {
	say := func(format string, args ...any) { a.twinSay(rs, name, fmt.Sprintf(format, args...), true) }
	local := ""
	if r.Local {
		local = " (an image of that name found on this machine was used, the registry was not asked)"
	}
	twin := r.TwinWhy
	if twin == "" {
		twin = "has no glibc twin"
	}
	say("image %s is a Java program on an Alpine (musl) JVM and %s; its JVM was replaced by %s (glibc)%s, in the derived image %s: the files of the application, the user, the environment and the start of the original were put on it. The base tag %s is a floating tag: it names the newest build of that major version on the day of the build, so the JVM of a later conversion may differ. This is an approximation, to be reviewed: the application may use native libraries linked to musl, and the JVM differs from the original (JAVA_VERSION of the original %s, of the base %s). --no-jvm-swap keeps the original (docs/jvm-glibc.md)",
		r.Image, twin, r.Base, local, r.Tag, r.Base, orNone(r.Version), orNone(r.NewVersion))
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
	if len(r.Env.Refused) > 0 {
		parts = append(parts, "refused, not written in the derived image: "+strings.Join(r.Env.Refused, "; "))
	}
	say("image %s: environment %s; WORKDIR, USER, EXPOSE, ENTRYPOINT and CMD are those of the original", r.Image, strings.Join(parts, "; "))
	notCarried := "the certificates that the image imported into its own truststore (/etc/ssl of Alpine, the cacerts of its JAVA_HOME): the derived image has the ones of the base, so a service that calls a server with a private certificate may fail; the HEALTHCHECK, the STOPSIGNAL and the labels of the image config; the derived image has the LANG and LC_ALL of the base (C.UTF-8 on eclipse-temurin), which the original may not have set"
	if len(r.Volumes) > 0 {
		notCarried += "; the VOLUME paths " + strings.Join(r.Volumes, ", ") + " (they are still named in the notes of the service)"
	}
	if r.ComposeUser != "" {
		notCarried += "; the user " + r.ComposeUser + " of the compose file is not created in the derived image (only the USER of the image is): if the base has no such user, the service fails or runs without a home"
	}
	say("image %s: not carried to the derived image: %s", r.Image, notCarried)
	if len(r.Links) > 0 {
		say("image %s: copied paths that are links in the original: %s; COPY follows a link and copies what its target holds, not the link, and the target was scanned for musl files", r.Image, strings.Join(r.Links, ", "))
	}
	if r.Chown != "" {
		say("image %s: every copied file was given to %s (uid:gid of the USER of the image) with --chown: files that belonged to root in the original are now owned by the user of the application, which can write them and could not in the original", r.Image, r.Chown)
	}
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
		files := fmt.Sprintf("%d copied files are", len(r.Musl))
		if len(r.Musl) == 1 {
			files = "1 copied file is"
		}
		say("image %s: %s linked to musl and will not load on glibc: %s%s", r.Image, files, strings.Join(list, ", "), more)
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
