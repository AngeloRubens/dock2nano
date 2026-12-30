package cmd

import (
	"archive/tar"
	"context"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

func TestCopyDests(t *testing.T) {
	ctxDir := t.TempDir()
	for _, f := range []string{"a.sh", "b.sh", "conf/x.conf", "conf/sub/y.conf", "app.war"} {
		p := filepath.Join(ctxDir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := dockerfile.Parse(strings.NewReader(`ARG NAME=svc
ARG PARENT=build
FROM golang AS build
COPY . /src
FROM ubuntu AS rt
ARG NAME
WORKDIR /opt/$NAME
COPY a.sh b.sh bin/
COPY *.sh /usr/local/bin/
FROM rt
ENV D=data
COPY app.war $CATALINA_HOME/webapps/
COPY conf /etc/
WORKDIR sub
COPY --from=build /out/tool ./
COPY --from=build /out/ /
ADD https://example.com/f.tar.gz?x=1 /usr/bin/
COPY ["a.sh", "${D}/"]
COPY <<END <<NOTES $D/
hello
END
world
NOTES
COPY a.sh $NOPE
COPY a.sh '$D'
`))
	if err != nil {
		t.Fatal(err)
	}
	c := copyContext{
		in:    prebuildInput{File: f, ContextDir: ctxDir},
		image: &docker.ImageConfig{Env: []string{"CATALINA_HOME=/usr/local/tomcat"}},
	}
	var got []string
	for _, d := range c.dests() {
		p := d.path
		if p == "" {
			p = "?" + d.written
		}
		got = append(got, p+" "+strings.Join(d.names, ","))
	}
	want := []string{
		"/opt/svc/bin a.sh,b.sh",
		"/usr/local/bin a.sh,b.sh",
		"/usr/local/tomcat/webapps app.war",
		"/etc sub/y.conf,x.conf",
		"/opt/svc/sub tool",
		"/ ",
		"/usr/bin f.tar.gz",
		"/opt/svc/sub/data a.sh",
		"/opt/svc/sub/data END,NOTES",
		"?$NOPE a.sh",
		"/opt/svc/sub/$D a.sh",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The working directory of a base image is asked for when a relative destination comes before the
// first absolute WORKDIR.
func TestCopyDestsBaseWorkDir(t *testing.T) {
	f, err := dockerfile.Parse(strings.NewReader("FROM tomcat\nCOPY a here/\nWORKDIR /z\nCOPY a b\n"))
	if err != nil {
		t.Fatal(err)
	}
	c := copyContext{in: prebuildInput{File: f}, image: &docker.ImageConfig{WorkingDir: "/z"}}
	d := c.dests()
	if d[0].path != "" || d[0].why == "" || d[1].path != "/z/b" {
		t.Errorf("without the base: %+v", d)
	}
	c.baseDir = func(image string) (string, bool) { return "/usr/local/" + image, true }
	if d := c.dests(); d[0].path != "/usr/local/tomcat/here" {
		t.Errorf("with the base: %+v", d)
	}
}

// carryFiles is an image for --carry-copied: path -> content, "/" for a directory.
type carryFiles struct {
	files  map[string]string
	opened *[]string
}

func (c carryFiles) OpenImage(_ context.Context, image string) (ImageReader, error) {
	*c.opened = append(*c.opened, image)
	return carryReader{c}, nil
}

type carryReader struct{ c carryFiles }

func (carryReader) ReadFile(context.Context, string, int64) ([]byte, bool, error) {
	return nil, false, nil
}
func (carryReader) Walk(context.Context, string, func(docker.FileEntry) error) (bool, error) {
	return false, nil
}
func (carryReader) Close() error { return nil }
func (carryReader) ID() string   { return "helper" }

func (r carryReader) Tar(_ context.Context, p string, fn func(*tar.Header, io.Reader) (bool, error)) (bool, error) {
	if _, ok := r.c.files[p]; !ok {
		return false, nil
	}
	var names []string
	for n := range r.c.files {
		if n == p || strings.HasPrefix(n, p+"/") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		body := r.c.files[n]
		h := &tar.Header{Name: strings.TrimPrefix(n, strings.TrimSuffix(path.Dir(p), "/")+"/"), Mode: 0o644, Typeflag: tar.TypeReg}
		if body == "/" {
			h.Typeflag, body = tar.TypeDir, ""
		}
		h.Size = int64(len(body))
		if more, err := fn(h, strings.NewReader(body)); err != nil || !more {
			return true, err
		}
	}
	return true, nil
}

// carryHarness is a project with a built service and one with an image only; sysroot gives the
// sysroot of the observation of the built one.
func carryHarness(t *testing.T) (*harness, *[]string, func() string) {
	h := newHarness(t)
	h.write("Dockerfile", "FROM alpine\nRUN true\nCOPY lazy.py /app/\nCOPY gone /gone\n")
	h.write("compose.yaml", "services:\n  web:\n    build: .\n  db:\n    image: redis\n")
	h.dock.have["redis"] = true
	opened := &[]string{}
	big := strings.Repeat("x", 3<<20)
	h.app.Files = carryFiles{files: map[string]string{"/app": "/", "/app/lazy.py": big}, opened: opened}
	var web string
	observeFake := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		r, err := observeFake(ctx, o)
		if err == nil {
			r.Sysroot = t.TempDir()
			if o.ServiceName == "web" {
				web = r.Sysroot
			}
		}
		return r, err
	}
	return h, opened, func() string { return web }
}

func TestCarryCopiedFlag(t *testing.T) {
	volume := func(h *harness) string {
		for _, p := range h.wrote[0].Compose.Packages {
			if strings.Contains(p.Name, "web") {
				return p.BaseVolumeSz
			}
		}
		return ""
	}
	h, opened, sysroot := carryHarness(t)
	h.mustRun(0, "convert", "--no-hub", "--no-libc-swap")
	if len(*opened) != 0 || strings.Contains(h.stdout.String(), "carry-copied") {
		t.Errorf("without the flag: opened %v\n%s", *opened, h.stdout)
	}
	if _, err := os.Stat(filepath.Join(sysroot(), "app/lazy.py")); err == nil {
		t.Errorf("without the flag the file is added")
	}
	was := volume(h)

	h, opened, sysroot = carryHarness(t)
	h.mustRun(0, "convert", "--no-hub", "--no-libc-swap", "--carry-copied")
	if _, err := os.Stat(filepath.Join(sysroot(), "app/lazy.py")); err != nil {
		t.Errorf("the file is not added: %v\n%s", err, h.stdout)
	}
	if len(*opened) != 1 || !strings.HasSuffix((*opened)[0], "/web:latest") {
		t.Errorf("opened %v", *opened)
	}
	out := h.stdout.String()
	for _, want := range []string{
		`carry-copied line 3: COPY to "/app": added 1 files, 3.0 MiB: "/app/lazy.py" (3.0 MiB)`,
		`carry-copied line 4: COPY to "/gone": it is not in the built image`,
		"files made by RUN are not covered",
		"the service has an image and no Dockerfile, so there is nothing to carry",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
	if is := volume(h); was != "256m" || is != "259m" {
		t.Errorf("base_volume_sz %s -> %s, want 256m -> 259m", was, is)
	}
}

// A file under a bind mount of the service is hidden at run time and is not carried.
func TestCarryCopiedMount(t *testing.T) {
	h, _, sysroot := carryHarness(t)
	h.write("v/x", "x")
	h.write("compose.yaml", "services:\n  web:\n    build: .\n    volumes: [\"./v:/app\"]\n")
	h.mustRun(0, "convert", "--no-hub", "--no-libc-swap", "--carry-copied")
	if _, err := os.Stat(filepath.Join(sysroot(), "app/lazy.py")); err == nil {
		t.Errorf("a file under a mount is carried")
	}
	if !strings.Contains(h.stdout.String(), "under the mount at") {
		t.Errorf("the mount is not said:\n%s", h.stdout)
	}
}

// carryRun converts one built service and returns the report and the sysroot.
func carryRun(t *testing.T, service, dockerfile string, ctxFiles, image map[string]string) (string, string) {
	t.Helper()
	h := newHarness(t)
	h.write("ctx/Dockerfile", dockerfile)
	for n, c := range ctxFiles {
		h.write("ctx/"+n, c)
	}
	h.write("compose.yaml", "services:\n  web:\n    build: ./ctx\n"+service)
	opened := &[]string{}
	h.app.Files = carryFiles{files: image, opened: opened}
	sys := t.TempDir()
	observeFake := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		r, err := observeFake(ctx, o)
		if err == nil {
			r.Sysroot = sys
		}
		return r, err
	}
	h.mustRun(0, "convert", "--no-hub", "--no-libc-swap", "--carry-copied")
	return h.stdout.String(), sys
}

func inSysroot(sys, p string) bool {
	_, err := os.Lstat(filepath.Join(sys, p))
	return err == nil
}

// COPY . /etc/ with a dot file: the file itself is carried, not the file of the base without the dot.
func TestCarryCopiedDotFile(t *testing.T) {
	out, sys := carryRun(t, "", "FROM alpine\nCOPY . /etc/\n", map[string]string{".profile": "mine"},
		map[string]string{"/etc": "/", "/etc/.profile": "mine", "/etc/profile": "of the base"})
	if !inSysroot(sys, "etc/.profile") {
		t.Errorf(".profile is not carried\n%s", out)
	}
	if inSysroot(sys, "etc/profile") {
		t.Errorf("/etc/profile of the base is carried\n%s", out)
	}
}

func TestCarryCopiedExclude(t *testing.T) {
	out, sys := carryRun(t, "", "FROM alpine\nCOPY --exclude=profile conf/ /etc/\n", map[string]string{"conf/profile": "x", "conf/mine": "m"},
		map[string]string{"/etc": "/", "/etc/mine": "m", "/etc/profile": "of the base"})
	if inSysroot(sys, "etc/profile") {
		t.Errorf("/etc/profile of the base is carried for an excluded source\n%s", out)
	}
}

func TestCarryCopiedDockerignore(t *testing.T) {
	out, sys := carryRun(t, "", "FROM alpine\nCOPY conf/ /etc/\n", map[string]string{"conf/profile": "x", "conf/mine": "m", ".dockerignore": "conf/profile\n"},
		map[string]string{"/etc": "/", "/etc/mine": "m", "/etc/profile": "of the base"})
	if inSysroot(sys, "etc/profile") {
		t.Errorf("/etc/profile of the base is carried for an ignored source\n%s", out)
	}
}

func TestCarryCopiedParents(t *testing.T) {
	out, sys := carryRun(t, "", "FROM alpine\nCOPY --parents app/profile /etc/\n", map[string]string{"app/profile": "x"},
		map[string]string{"/etc": "/", "/etc/app": "/", "/etc/app/profile": "x", "/etc/profile": "of the base"})
	if inSysroot(sys, "etc/profile") {
		t.Errorf("/etc/profile of the base is carried\n%s", out)
	}
	if !inSysroot(sys, "etc/app/profile") {
		t.Errorf("the copied file is not carried\n%s", out)
	}
}

// docs: "paths under a bind mount or a tmpfs of the service are not carried".
func TestCarryCopiedTmpfsKey(t *testing.T) {
	out, sys := carryRun(t, "    tmpfs:\n      - /app\n", "FROM alpine\nCOPY lazy.py /app/\n", map[string]string{"lazy.py": "x"},
		map[string]string{"/app": "/", "/app/lazy.py": "x"})
	if inSysroot(sys, "app/lazy.py") {
		t.Errorf("a file under a tmpfs of the service is carried\n%s", out)
	}
}

func TestCarryCopiedWorkdirSpace(t *testing.T) {
	out, sys := carryRun(t, "", "FROM alpine\nWORKDIR /my app\nCOPY a ./\n", map[string]string{"a": "x"},
		map[string]string{"/my app": "/", "/my app/a": "x"})
	if !inSysroot(sys, "my app/a") {
		t.Errorf("the file is not carried\n%s", out)
	}
}

type taggedFiles struct{ images map[string]map[string]string }

func (f taggedFiles) OpenImage(ctx context.Context, image string) (ImageReader, error) {
	opened := []string{}
	ff := &fakeFiles{images: f.images}
	rd, err := ff.OpenImage(ctx, image)
	if err != nil {
		return nil, err
	}
	return taggedReader{rd, carryReader{carryFiles{files: f.images[image], opened: &opened}}}, nil
}

type taggedReader struct {
	ImageReader
	c carryReader
}

func (r taggedReader) Tar(ctx context.Context, p string, fn func(*tar.Header, io.Reader) (bool, error)) (bool, error) {
	return r.c.Tar(ctx, p, fn)
}

// A musl JRE that the Dockerfile copies, on a service whose JVM is replaced by a glibc one: the
// musl JVM must not be put back in the package.
func TestCarryCopiedJvmSwap(t *testing.T) {
	h := newHarness(t)
	h.write("ctx/Dockerfile", "FROM alpine AS jre\nFROM alpine\nCOPY --from=jre /jre /jre\nCOPY app.jar /app/\n")
	h.write("ctx/app.jar", "PK")
	h.write("compose.yaml", "name: camel\nservices:\n  web:\n    build: ./ctx\n")
	cfg := &docker.ImageConfig{ID: camelID, RepoTags: []string{"dock2nano/camel/web:latest"}}
	cfg.Env = []string{"PATH=/jre/bin:/usr/bin:/bin", "JAVA_HOME=/jre", "JAVA_VERSION=jdk-21.0.13+2"}
	cfg.Entrypoint = []string{"java", "-jar", "/app/app.jar"}
	files := map[string]string{
		"/etc": "/", "/etc/alpine-release": "3.19.1\n", "/etc/passwd": "root:x:0:0:root:/root:/bin/ash\n", "/etc/group": "root:x:0:root\n",
		"/jre": "/", "/jre/bin": "/", "/jre/bin/java": muslELF("/lib/ld-musl-x86_64.so.1"), "/jre/release": "JAVA_VERSION=\"21.0.13\"\n",
		"/app": "/", "/app/app.jar": "PK",
	}
	h.dock.manifests = map[string]bool{"eclipse-temurin:21-jre": true}
	h.dock.images["dock2nano/camel/web:latest"] = cfg
	h.dock.images["dock2nano/jvm/web:abcdef012345"] = &docker.ImageConfig{Env: []string{"JAVA_HOME=/opt/java/openjdk", "JAVA_VERSION=jdk-21.0.14+7"}}
	h.app.Files = taggedFiles{images: map[string]map[string]string{"dock2nano/camel/web:latest": files, camelID: files}}
	sys := t.TempDir()
	observeFake := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		r, err := observeFake(ctx, o)
		if err == nil {
			r.Sysroot = sys
		}
		return r, err
	}
	h.mustRun(0, "convert", "--no-hub", "--carry-copied")
	if got := h.names(); len(got) != 1 || !strings.Contains(got[0], "/jvm/") {
		t.Fatalf("observed %v, the JVM was not replaced\n%s\n%s", got, h.stdout, h.stderr)
	}
	if inSysroot(sys, "jre/bin/java") {
		t.Errorf("the musl java of the original is in the package\n%s", h.stdout)
	}
	if !inSysroot(sys, "app/app.jar") || !strings.Contains(h.stdout.String(), "the JVM of the service was replaced by a glibc one") {
		t.Errorf("the application is not carried or the replacement is not said\n%s", h.stdout)
	}
}

func TestCarryCopiedOnbuild(t *testing.T) {
	out, _ := carryRun(t, "", "FROM alpine AS base\nONBUILD COPY a /a\nFROM base\n", map[string]string{"a": "x"}, nil)
	if !strings.Contains(out, "ONBUILD COPY is not carried") {
		t.Errorf("ONBUILD is not said\n%s", out)
	}
}

func TestCarryCopiedHeredocWithSource(t *testing.T) {
	out, sys := carryRun(t, "", "FROM alpine\nCOPY <<EOF extra.txt /etc/\nhello\nEOF\n", map[string]string{"extra.txt": "x"},
		map[string]string{"/etc": "/", "/etc/EOF": "hello", "/etc/extra.txt": "x"})
	if !inSysroot(sys, "etc/extra.txt") || !inSysroot(sys, "etc/EOF") {
		t.Errorf("a file of the instruction is not carried\n%s", out)
	}
}

// A pattern that cannot be applied exactly leaves the names of a directory unknown, not of a named file.
func TestCarryCopiedDockerignoreException(t *testing.T) {
	out, sys := carryRun(t, "", "FROM alpine\nCOPY conf/ /etc/\nCOPY one /etc/\n", map[string]string{"conf/mine": "m", "one": "1", ".dockerignore": "*\n!conf\n!one\n"},
		map[string]string{"/etc": "/", "/etc/mine": "m", "/etc/one": "1"})
	if inSysroot(sys, "etc/mine") || !inSysroot(sys, "etc/one") || !strings.Contains(out, "are not known") {
		t.Errorf("an exception of .dockerignore\n%s", out)
	}
}

func TestCarryCopiedDockerignoreBesideDockerfile(t *testing.T) {
	out, sys := carryRun(t, "", "FROM alpine\nCOPY conf/ /etc/\n", map[string]string{"conf/profile": "x", "conf/mine": "m", "Dockerfile.dockerignore": "**/profile\n"},
		map[string]string{"/etc": "/", "/etc/mine": "m", "/etc/profile": "of the base"})
	if inSysroot(sys, "etc/profile") || !inSysroot(sys, "etc/mine") {
		t.Errorf("Dockerfile.dockerignore is not applied\n%s", out)
	}
}

func TestParseIgnore(t *testing.T) {
	l, ok := parseIgnore([]byte("# c\n\n/a/b\n*.log\n**/tmp\nd?r/\n"))
	if !ok {
		t.Fatal("not read")
	}
	for p, want := range map[string]bool{"a/b": true, "a/b/c": true, "a/c": false, "x.log": true, "s/x.log": false, "tmp": true, "s/t/tmp/f": true, "dir/f": true, "s/dir": false} {
		if l.match(p) != want {
			t.Errorf("%s: ignored %v", p, !want)
		}
	}
	for _, s := range []string{"!a", "a/**/b", "a**", "[ab]", `a\b`} {
		if _, ok := parseIgnore([]byte(s)); ok {
			t.Errorf("%q is taken as exact", s)
		}
	}
}

func TestCarryCopiedBuildArgsAndTarget(t *testing.T) {
	h := newHarness(t)
	h.write("ctx/Dockerfile", "FROM alpine AS one\nARG DIR=/default\nCOPY a $DIR/\nFROM alpine AS two\nCOPY b /two/\n")
	h.write("ctx/a", "x")
	h.write("ctx/b", "y")
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: ./ctx\n      target: one\n      args:\n        DIR: /given\n")
	h.app.Files = carryFiles{files: map[string]string{"/given": "/", "/given/a": "x", "/two": "/", "/two/b": "y", "/default": "/", "/default/a": "x"}, opened: &[]string{}}
	sys := t.TempDir()
	observeFake := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		r, err := observeFake(ctx, o)
		if err == nil {
			r.Sysroot = sys
		}
		return r, err
	}
	h.mustRun(0, "convert", "--no-hub", "--no-libc-swap", "--carry-copied")
	if !inSysroot(sys, "given/a") || inSysroot(sys, "default/a") || inSysroot(sys, "two/b") {
		t.Errorf("the argument or the target is not used\n%s", h.stdout)
	}
}

func TestCarryCopiedOpensByID(t *testing.T) {
	h, opened, _ := carryHarness(t)
	h.write("compose.yaml", "name: p\nservices:\n  web:\n    build: .\n")
	h.dock.images["dock2nano/p/web:latest"] = &docker.ImageConfig{ID: camelID, Cmd: []string{"/x"}}
	h.mustRun(0, "convert", "--no-hub", "--no-libc-swap", "--carry-copied")
	if len(*opened) != 1 || (*opened)[0] != camelID {
		t.Errorf("opened %v\n%s", *opened, h.stdout)
	}
}

type cancelFiles struct{ cancel context.CancelFunc }

func (f cancelFiles) OpenImage(context.Context, string) (ImageReader, error) {
	f.cancel()
	return nil, context.Canceled
}

func TestCarryCopiedCancelledOpen(t *testing.T) {
	h, _, _ := carryHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.app.Files = cancelFiles{cancel}
	if code := h.app.Run(ctx, []string{"convert", "--no-hub", "--no-libc-swap", "--carry-copied"}); code == 0 || len(h.wrote) != 0 {
		t.Errorf("the run goes on: status %d\n%s", code, h.stdout)
	}
}
