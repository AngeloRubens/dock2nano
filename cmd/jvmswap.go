package cmd

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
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

// imageFS reads the paths of an image the way docker cp does: a link in a directory of the path is
// followed by the daemon, the link at the end of the path is not.
type imageFS struct {
	ctx context.Context
	rd  ImageReader
}

// errFirstEntry stops a walk after its first entry.
var errFirstEntry = errors.New("first entry")

// maxLinkHops is how many links are followed before a chain is given up.
const maxLinkHops = 8

// errLinkLimit says that a chain of links is longer than maxLinkHops or is a cycle: where it leads is not known, so
// the path is not copied.
var errLinkLimit = fmt.Errorf("a cycle or a chain of more than %d links", maxLinkHops)

// first returns the entry of a path itself (a link is not followed); found is false when the path is not in the image.
func (f imageFS) first(p string) (e docker.FileEntry, found bool, err error) {
	found, err = f.rd.Walk(f.ctx, p, func(en docker.FileEntry) error {
		e = en
		return errFirstEntry
	})
	if errors.Is(err, errFirstEntry) {
		err = nil
	}
	return e, found, err
}

func splitPathWords(s string) []string {
	var out []string
	for _, w := range strings.Split(s, "/") {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// realDir gives the directory that dir really is: the links among its components are resolved, one by one.
// A chain of more than maxLinkHops links (or a cycle) is errLinkLimit: it is not left as written, that would be taken as judged.
func (f imageFS) realDir(dir string) (string, error) {
	cur := "/"
	rest := splitPathWords(path.Clean(dir))
	hops := 0
	for len(rest) > 0 {
		c := rest[0]
		rest = rest[1:]
		switch c {
		case ".":
			continue
		case "..":
			cur = path.Dir(cur)
			continue
		}
		next := path.Join(cur, c)
		e, found, err := f.first(next)
		if err != nil {
			return "", err
		}
		if !found || e.Name != next || e.Link == "" {
			cur = next
			continue
		}
		if hops++; hops > maxLinkHops {
			return "", errLinkLimit
		}
		if path.IsAbs(e.Link) {
			cur = "/"
		}
		rest = append(splitPathWords(e.Link), rest...)
	}
	return cur, nil
}

// linkTarget gives the place that the link at p points to, with the links of its directories resolved: a relative
// target is relative to the directory the link really lies in, not to the one it is named by.
func (f imageFS) linkTarget(p, link string) (string, error) {
	t := path.Clean(link)
	if !path.IsAbs(link) {
		d, err := f.realDir(path.Dir(p))
		if err != nil {
			return "", err
		}
		t = path.Join(d, link)
	}
	if t == "/" {
		return t, nil
	}
	d, err := f.realDir(path.Dir(t))
	if err != nil {
		return "", err
	}
	return path.Join(d, path.Base(t)), nil
}

// realPath gives the place that p really is: the links of its directories are resolved and then the chain of links at
// its end. errLinkLimit when a chain is too long or a cycle.
func (f imageFS) realPath(p string) (string, error) {
	p = path.Clean(p)
	if p == "/" {
		return p, nil
	}
	d, err := f.realDir(path.Dir(p))
	if err != nil {
		return "", err
	}
	return f.follow(path.Join(d, path.Base(p)))
}

// follow gives the path at the end of the chain of links that starts at p (p itself when it is not a link).
// errLinkLimit when the chain has more than maxLinkHops links.
func (f imageFS) follow(p string) (string, error) {
	for i := 0; i <= maxLinkHops; i++ {
		e, found, err := f.first(p)
		if err != nil {
			return "", err
		}
		if !found || e.Name != p || e.Link == "" {
			return p, nil
		}
		if i == maxLinkHops {
			break
		}
		if p, err = f.linkTarget(p, e.Link); err != nil {
			return "", err
		}
	}
	return "", errLinkLimit
}

// closeFiles closes a reader of an image; a helper container that could not be removed is said, with the command that removes it.
func (a *App) closeFiles(rs *runState, service, image string, rd ImageReader) {
	if err := rd.Close(); err != nil {
		cmd := "docker rm -f <the container that docker ps -a shows for the image " + image + ", created and never started>"
		if i, ok := rd.(interface{ ID() string }); ok && i.ID() != "" {
			cmd = "docker rm -f " + i.ID()
		}
		a.twinSay(rs, service, fmt.Sprintf("the helper container made to read the files of image %s could not be removed (%v); it stays on this machine, remove it with: %s", image, err, cmd), true)
	}
}

// describeTarget says in words why Excluded does not let a path be copied, for a link that leads to it.
func describeTarget(target, why string) string {
	switch {
	case why == jvmswap.HoldsJavaHome:
		return "it is a link to " + target + ", which holds JAVA_HOME, the JVM of the original, which must not be copied over the JVM of the base"
	case why == "JAVA_HOME":
		return "it is a link to " + target + ", which is JAVA_HOME or inside it, the JVM of the original"
	case why == "the root":
		return "it is a link to the root"
	}
	return "it is a link to " + target + ", which is " + why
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
	if e, c, err := gen.EffectiveCommand(s, img, a.valueLookup()); err == nil {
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
	// closeFiles removes the helper container of the original. It is deferred before removeTag, so it runs after it (defers
	// run last in, first out): the helper container, which is made from the original by its ID, still exists when the
	// private tag is removed, and docker image rm without -f does not delete an image that a container uses. Pinned by
	// TestJvm5RemoveTagRunsBeforeTheHelperContainerIsClosed. Do not move this line below the removeTag defer.
	defer a.closeFiles(rs, s.Name, image, rd)
	fs := imageFS{ctx: ctx, rd: rd}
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
		if len(head) == 0 {
			// a java that is a link (/usr/bin/java to /opt/jdk/bin/java): the JVM is where it leads
			end, err := fs.follow(j)
			if errors.Is(err, errLinkLimit) {
				// a chain that cannot be followed: this java is not judged, the markers of Alpine decide
				continue
			}
			if err != nil {
				return readFail(err)
			}
			if end != j {
				j = end
				if head, found, err = rd.ReadFile(ctx, j, jvmswap.HeadSize); err != nil {
					return readFail(err)
				} else if !found {
					continue
				}
			}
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
			a.closeFiles(rs, s.Name, got, baseRd)
		}
	}()
	baseHas := func(p string) (bool, error) {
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

	// JAVA_HOME as written and as the links resolve it (JAVA_HOME=/opt/java, a link to /opt/jdk-21): both are the JVM of the original
	homes := []string{javaHome}
	if javaHome != "" {
		real, err := fs.realPath(javaHome)
		switch {
		case err == nil && real != path.Clean(javaHome):
			homes = append(homes, real)
		case err != nil && !errors.Is(err, errLinkLimit):
			return stepFail(err, "reading "+javaHome)
		}
	}
	if rs.jvmHomes == nil {
		rs.jvmHomes = map[string][]string{}
	}
	rs.jvmHomes[s.Name] = homes
	cands, skipped := jvmswap.Candidates(workdir, ep, cmd, env, homes...)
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
				full := path.Join(d, prog)
				e, found, err := fs.first(full)
				if err != nil {
					return stepFail(err, "looking for the program "+prog)
				}
				if found && e.Name == full && e.Link != "" {
					// a link is the program only when it leads to a regular file (a link to a directory is not: the shell skips it)
					end, err := fs.follow(full)
					if errors.Is(err, errLinkLimit) {
						continue
					}
					if err != nil {
						return stepFail(err, "looking for the program "+prog)
					}
					if e, found, err = fs.first(end); err != nil {
						return stepFail(err, "looking for the program "+prog)
					}
					found = found && e.Name == end
				}
				// a directory of that name is not the program
				if found && e.Regular {
					progPath = full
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
		// a program in /usr/local that lies inside JAVA_HOME is the JVM of the original: ExcludedTarget says so
		if jvmswap.ExcludedTarget(p, homes...) == "" {
			cands = append(cands, jvmswap.Candidate{Path: p, Source: "START"})
		}
	}
	var copies, absent, links []string
	var musls []string
	seenMusl := map[string]bool{}
	// linkSkips are the candidates that a link leads out of what may be copied, by the path that is named
	linkSkips := map[string]string{}
	var linkSkipped []jvmswap.Skipped
	skipByLink := func(p, why string, blocks bool) {
		linkSkips[p] = why
		linkSkipped = append(linkSkipped, jvmswap.Skipped{Path: p, Reason: why, Blocks: blocks})
	}
	// scan walks a path of the original and lists its musl files. A path that is a link is followed, as COPY follows it:
	// what the target holds is copied, so the target is scanned too, after the rules of the paths are applied to it.
	// skip is "" or the reason why the path must not be copied because of where its links lead.
	// nested are the links found inside the walks (not the path of a walk itself), by the candidate that was being scanned
	type nestedLink struct{ root, from, link string }
	var nested []nestedLink
	root := ""
	var scan func(p string, depth int) (found bool, skip string, blocks bool, err error)
	scan = func(p string, depth int) (bool, string, bool, error) {
		link := ""
		found, err := rd.Walk(ctx, p, func(e docker.FileEntry) error {
			if e.Name == p && e.Link != "" {
				link = e.Link
			} else if e.Link != "" {
				nested = append(nested, nestedLink{root, e.Name, e.Link})
			}
			if why := jvmswap.MuslFile(e.Name, e.Head); why != "" && !seenMusl[e.Name] {
				seenMusl[e.Name] = true
				musls = append(musls, fmt.Sprintf("%s (%s)", e.Name, why))
			}
			return nil
		})
		if err != nil || !found || link == "" {
			return found, "", false, err
		}
		target, err := fs.linkTarget(p, link)
		if errors.Is(err, errLinkLimit) {
			return found, "it leads through " + errLinkLimit.Error() + ", so where it ends is not known", false, nil
		}
		if err != nil {
			return found, "", false, err
		}
		if why := jvmswap.ExcludedTarget(target, homes...); why != "" {
			return found, describeTarget(target, why), why == jvmswap.HoldsJavaHome, nil
		}
		if depth >= maxLinkHops {
			// COPY follows up to 40 links: a longer chain is not judged here, so the path is left out
			return found, "it is " + errLinkLimit.Error() + ", so where it ends is not known", false, nil
		}
		tfound, skip, blocks, err := scan(target, depth+1)
		if err != nil || skip != "" {
			return found, skip, blocks, err
		}
		if !tfound {
			target += " (not in the image)"
		}
		links = append(links, p+" -> "+target)
		return found, "", false, nil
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
		// a link in a directory of the path (/jre/bin with /jre linked to JAVA_HOME) leads out of it: COPY follows it
		if dir := path.Dir(c.Path); dir != "/" {
			real, err := fs.realDir(dir)
			if errors.Is(err, errLinkLimit) {
				skipByLink(c.Path, "its directory "+dir+" leads through "+errLinkLimit.Error()+", so where the path is is not known", false)
				continue
			}
			if err != nil {
				return stepFail(err, "reading "+dir)
			}
			if real != dir {
				if why := jvmswap.ExcludedTarget(path.Join(real, path.Base(c.Path)), homes...); why != "" {
					skipByLink(c.Path, "its directory "+dir+" is a link to "+real+" and the path is "+why, why == jvmswap.HoldsJavaHome)
					continue
				}
			}
		}
		root = c.Path
		found, skip, blocks, err := scan(c.Path, 0)
		if err != nil {
			return stepFail(err, "reading "+c.Path)
		}
		if skip != "" {
			skipByLink(c.Path, skip, blocks)
			continue
		}
		if !found {
			if !slices.Contains(absent, c.Path) {
				absent = append(absent, c.Path)
			}
			continue
		}
		copies = append(copies, c.Path)
	}
	for _, k := range linkSkipped {
		if k.Blocks {
			return fail(fmt.Sprintf("the path %s is named by the image and %s; the JVM is not swapped when the files of the application are in a directory that holds it", k.Path, k.Reason))
		}
	}
	skipped = append(skipped, linkSkipped...)
	copies = jvmswap.Outermost(copies)
	if len(copies) == 0 {
		return fail("no path of the application (WORKDIR, or a path of the entrypoint, the command or the environment) was found in the image")
	}
	coveredBy := func(p string) bool {
		for _, c := range copies {
			if jvmswap.Under(p, c) {
				return true
			}
		}
		return false
	}
	// links inside the copied paths whose target is not copied: COPY keeps them as links, so in the derived image they are
	// dangling or lead to a file of the base
	var outLinks []string
	for _, n := range nested {
		if !coveredBy(n.root) {
			continue
		}
		t, err := fs.linkTarget(n.from, n.link)
		switch {
		case errors.Is(err, errLinkLimit):
			t = n.link + " (" + errLinkLimit.Error() + ")"
		case err != nil:
			return stepFail(err, "reading the link "+n.from)
		case coveredBy(t):
			continue
		}
		if l := n.from + " -> " + t; !slices.Contains(outLinks, l) {
			outLinks = append(outLinks, l)
		}
	}
	// the envPlan is known now: the PATH entries that the derived image puts in front are searched for the program of an env line
	envPlan, err := jvmswap.EnvPlan(img.Env, javaHome)
	if err != nil {
		return fail(err.Error())
	}
	var progLinks []jvmswap.Link
	// the program of the start is in the derived image: copied, or a program of the system or of the JVM that the base has
	if progPath != "" && path.Base(progPath) != "java" {
		in := coveredBy(progPath)
		if !in && linkSkips[progPath] == "" && jvmswap.ExcludedTarget(progPath, homes...) != "" {
			// a link in a directory of the system (/usr/bin/start) to a script that is copied: the link is not copied, so it is made
			end, err := fs.realPath(progPath)
			if err != nil && !errors.Is(err, errLinkLimit) {
				return stepFail(err, "reading "+progPath)
			}
			if err == nil && end != progPath && coveredBy(end) {
				in = true
				progLinks = append(progLinks, jvmswap.Link{Path: progPath, Target: end})
			}
		}
		switch {
		case linkSkips[progPath] != "":
			return fail(fmt.Sprintf("the program %s of the start (%s) is not copied: %s", prog, progPath, linkSkips[progPath]))
		case in:
			// a script that is copied needs its interpreter: the one of the base is used when it is not copied too
			head, found, err := rd.ReadFile(ctx, progPath, 256)
			if err != nil {
				return stepFail(err, "reading "+progPath)
			}
			if found && len(head) == 0 {
				// a link: COPY copies what it leads to, and that is the script
				end, err := fs.follow(progPath)
				if err != nil {
					return stepFail(err, "reading "+progPath)
				}
				if end != progPath {
					if head, found, err = rd.ReadFile(ctx, end, 256); err != nil {
						return stepFail(err, "reading "+end)
					}
				}
			}
			if interp := jvmswap.ShebangInterpreter(head); found && interp != "" {
				if !coveredBy(interp) {
					ok, err := baseHas(interp)
					if err != nil {
						return stepFail(err, "looking for "+interp+" in the base "+got)
					}
					if !ok {
						return fail(fmt.Sprintf("the script %s of the start names the interpreter %s, which the base %s does not have", progPath, interp, got))
					}
				}
				// #!/usr/bin/env ash: the program that env runs is looked for in the PATH of the base
				if envProg := jvmswap.ShebangProgram(head); envProg != "" {
					var dirs []string
					switch {
					case path.IsAbs(envProg):
						dirs = []string{path.Dir(envProg)}
						envProg = path.Base(envProg)
					case strings.Contains(envProg, "/"):
					default:
						// the derived image has the copied PATH entries in front of the PATH of the base
						for _, d := range envPlan.PathFront {
							if path.IsAbs(d) && coveredBy(d) {
								dirs = append(dirs, d)
							}
						}
						dirs = append(dirs, path.Join(jvmswap.JavaHomeOfBase, "bin"))
						dirs = append(dirs, strings.Split(jvmDefaultPath, ":")...)
					}
					if len(dirs) > 0 {
						okEnv := false
						for _, d := range dirs {
							full := path.Join(d, envProg)
							if coveredBy(full) {
								// a copied directory: the program is there when the original has it
								if inOriginal, err := has(full); err != nil {
									return stepFail(err, "reading "+full)
								} else if inOriginal {
									okEnv = true
									break
								}
								continue
							}
							ok, err := baseHas(full)
							if err != nil {
								return stepFail(err, "looking for "+full+" in the base "+got)
							}
							if ok {
								okEnv = true
								break
							}
						}
						if !okEnv {
							return fail(fmt.Sprintf("the script %s of the start runs %s through %s, and the base %s has no %s in its PATH", progPath, envProg, interp, got, envProg))
						}
					}
				}
			}
		case jvmswap.ExcludedTarget(progPath, homes...) == "":
			return fail(fmt.Sprintf("the program %s of the start (%s) is not among the copied paths: it is not in the image", prog, progPath))
		default:
			// a program of the system or of the JVM of the original (tini, su-exec, sh): the derived image has the one of the base, if the base has one
			what := "a program of the system of the original"
			if why := jvmswap.Excluded(progPath, homes...); why == "JAVA_HOME" || strings.Contains(why, "java program") {
				what = "a program of the JVM of the original (" + why + ")"
			}
			ok, err := baseHas(progPath)
			if err != nil {
				return stepFail(err, "looking for "+progPath+" in the base "+got)
			}
			if !ok {
				return fail(fmt.Sprintf("the program %s of the start (%s) is %s, and the base %s does not have it", prog, progPath, what, got))
			}
		}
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
		Links: progLinks, Env: envPlan.Keep, WorkDir: img.WorkingDir, User: img.User,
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
			if keep, err := a.removeTag(image, img.ID, from); keep != "" {
				a.twinSay(rs, s.Name, fmt.Sprintf("image %s: the private tag %s, made to build the derived image, is not removed: %s; it stays on this machine, remove it with: docker image rm %s", image, from, keep, from), true)
			} else if err != nil {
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
		OutLinks: outLinks, CarriedLinks: progLinks,
	})
	return tag, cfg, nil
}

// removeTag removes a private tag that was made for the build; the image stays under its own names. The tag is
// removed only when the image has another name: the decision is made on the RepoTags of the image, read by its ID,
// not on the name that the compose file gave (an original named by a bare ID, a digest or a name that moved has no
// other name, and removing its last tag would delete the image). Between this read and the removal another process
// could still remove the last other name; docker image rm has no "only if another tag is left", so that window stays,
// and it is the only one: no name is compared and no guess is made. docker image rm is called by the name, without -f.
func (a *App) removeTag(image, id, tag string) (string, error) {
	r, ok := a.Docker.(imageRemover)
	if !ok {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, err := a.Docker.Inspect(ctx, id)
	if err != nil {
		return fmt.Sprintf("the original image %s could not be inspected (%v), so it is not known whether the private tag is its last name", image, err), nil
	}
	if cfg == nil || cfg.ID != id {
		return "the original image " + image + " was not found by its ID, so it is not known whether the private tag is its last name", nil
	}
	for _, t := range cfg.RepoTags {
		if t != tag {
			return "", r.RemoveImage(ctx, tag)
		}
	}
	return "the original image " + image + " has no other name than the private tag (it is named by its ID or a digest, or its name moved during the run), so removing the tag would delete it", nil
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
	// OutLinks are links inside the copied paths whose target is not copied; CarriedLinks are links made in the derived image.
	OutLinks     []string
	CarriedLinks []jvmswap.Link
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
	for _, l := range r.CarriedLinks {
		say("image %s: the program %s of the start is a link in a directory of the system to %s, which is copied; the link is not copied, it is made in the derived image with ln -s (RUN mkdir -p %s && ln -sfn %s %s)", r.Image, l.Path, l.Target, path.Dir(l.Path), l.Target, l.Path)
	}
	if len(r.OutLinks) > 0 {
		list, more := r.OutLinks, ""
		if len(list) > maxMuslListed {
			more = fmt.Sprintf(" and %d more", len(list)-maxMuslListed)
			list = list[:maxMuslListed]
		}
		say("image %s: links inside the copied paths whose target is not copied: %s%s; COPY keeps a link as a link, so in the derived image each is dangling or leads to a file of the base, which may differ from the one of the original", r.Image, strings.Join(list, ", "), more)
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
