package cmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/carry"
	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
	"github.com/AngeloRubens/dock2nano/internal/gen"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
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
		if to, ok := strings.CutPrefix(body, "->"); ok {
			h.Typeflag, h.Linkname, body = tar.TypeSymlink, to, ""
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

// The stage of a FROM with a variable is carried when the value is known, else the report names
// the FROM.
func TestCarryCopiedFromVariable(t *testing.T) {
	image := map[string]string{"/app": "/", "/app/late": "x", "/other": "/", "/other/other": "y"}
	files := map[string]string{"late": "x", "other": "y"}
	const stage = "FROM alpine AS rt-amd64\nCOPY late /app/\n"
	for name, tc := range map[string]struct {
		df, service string
		carried     bool
	}{
		"nested":  {df: "ARG A=rt\nARG B=$A-amd64\n" + stage + "FROM $B\n", carried: true},
		"given":   {df: "ARG B=nothing\n" + stage + "FROM $B\n", service: "      args:\n        B: rt-amd64\n", carried: true},
		"arch":    {df: stage + "FROM rt-$TARGETARCH\n", carried: true},
		"unknown": {df: stage + "FROM rt-$TARGETVARIANT\n"},
		"no arg":  {df: "ARG B\n" + stage + "FROM ${B}\n"},
		// the FROM of an image cannot be a stage
		"image": {df: stage + "FROM alpine:$V\n"},
	} {
		h := newHarness(t)
		h.write("ctx/Dockerfile", tc.df+"COPY other /other/\n")
		for n, c := range files {
			h.write("ctx/"+n, c)
		}
		h.write("compose.yaml", "name: p\nservices:\n  web:\n    build:\n      context: ./ctx\n"+tc.service)
		h.dock.images["dock2nano/p/web:latest"] = &docker.ImageConfig{OS: "linux", Architecture: "amd64", Cmd: []string{"/x"}}
		h.app.Files = carryFiles{files: image, opened: &[]string{}}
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
		out := h.stdout.String()
		if !inSysroot(sys, "other/other") || inSysroot(sys, "app/late") != tc.carried {
			t.Errorf("%s: carried %v, want %v\n%s", name, inSysroot(sys, "app/late"), tc.carried, out)
		}
		said := strings.Contains(out, "the value of a variable in it is not known")
		if want := name == "unknown" || name == "no arg"; said != want {
			t.Errorf("%s: unknown value said %v, want %v\n%s", name, said, want, out)
		}
	}
}

// A source that does not tell the names must not be reported as a file that the image lacks.
func TestCarryCopiedSourceThatDoesNotTell(t *testing.T) {
	var pack bytes.Buffer
	z := gzip.NewWriter(&pack)
	tw := tar.NewWriter(z)
	if err := tw.WriteHeader(&tar.Header{Name: "tool", Typeflag: tar.TypeReg, Mode: 0o644, Size: 1}); err != nil {
		t.Fatal(err)
	}
	tw.Write([]byte("t"))
	tw.Close()
	z.Close()
	for name, tc := range map[string]struct{ df, want string }{
		"directory": {"FROM alpine AS build\nFROM alpine\nCOPY --from=build /out /opt\n", "whose files are put under their own names"},
		"archive":   {"FROM alpine\nADD out.tar.gz /opt/\n", "the names of the files the instruction added are not known"},
	} {
		out, _ := carryRun(t, "", tc.df, map[string]string{"out.tar.gz": pack.String()}, map[string]string{"/opt": "/", "/opt/tool": "t"})
		if !strings.Contains(out, tc.want) || strings.Contains(out, "it is not in the built image") {
			t.Errorf("%s: wrong reason\n%s", name, out)
		}
	}
	// a file that ADD does not unpack keeps its name
	out, sys := carryRun(t, "", "FROM alpine\nADD notes.gz /opt/\n", map[string]string{"notes.gz": "x"}, map[string]string{"/opt": "/", "/opt/notes.gz": "x"})
	if !inSysroot(sys, "opt/notes.gz") {
		t.Errorf("a file that is not an archive is not carried\n%s", out)
	}
}

// A volume with nocopy hides what the image has, as a bind mount does.
func TestCarryCopiedNocopyVolume(t *testing.T) {
	for _, service := range []string{
		"    volumes: [\"data:/app:nocopy\"]\nvolumes:\n  data:\n",
		"    volumes:\n      - type: volume\n        source: data\n        target: /app\n        volume:\n          nocopy: true\nvolumes:\n  data:\n",
		"    volumes:\n      - type: tmpfs\n        target: /app\n",
	} {
		out, sys := carryRun(t, service, "FROM alpine\nCOPY late /app/\n", map[string]string{"late": "x"},
			map[string]string{"/app": "/", "/app/late": "x"})
		if inSysroot(sys, "app/late") {
			t.Errorf("%q: a file that the volume hides is carried\n%s", service, out)
		}
	}
}

// JAVA_HOME inside a carried destination: the destination that holds it is carried, what is inside
// JAVA_HOME is not.
func TestCarryCopiedJavaHomeInside(t *testing.T) {
	excluded := swapExcludes([]string{"/srv/app/jre"})
	sys := t.TempDir()
	image := carryReader{carryFiles{files: map[string]string{"/srv": "/", "/srv/app": "/", "/srv/app/app.jar": "PK", "/srv/app/jre": "/", "/srv/app/jre/bin": "/", "/srv/app/jre/bin/java": "musl"}}}
	res, err := (&carry.Carrier{Source: image, Sysroot: sys, Excluded: excluded}).Dest(context.Background(), "/srv/app", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !inSysroot(sys, "srv/app/app.jar") || inSysroot(sys, "srv/app/jre/bin/java") || len(res.Why) != 1 {
		t.Errorf("added %v why %q", res.Added, res.Why)
	}
}

// countedFiles counts the helper containers that are open; cancel, when set, ends the run while
// a file is read.
type countedFiles struct {
	carryFiles
	open, closed *int
	cancel       context.CancelFunc
}

func (f countedFiles) OpenImage(context.Context, string) (ImageReader, error) {
	*f.open++
	return countedReader{carryReader{f.carryFiles}, f}, nil
}

type countedReader struct {
	carryReader
	f countedFiles
}

func (r countedReader) Close() error { *r.f.closed++; return nil }

func (r countedReader) Tar(ctx context.Context, p string, fn func(*tar.Header, io.Reader) (bool, error)) (bool, error) {
	if r.f.cancel != nil {
		r.f.cancel()
		return false, context.Canceled
	}
	return r.carryReader.Tar(ctx, p, fn)
}

func TestCarryCopiedClosesTheHelper(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		h, _, _ := carryHarness(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		open, closed := 0, 0
		f := countedFiles{carryFiles: carryFiles{files: map[string]string{"/app": "/", "/app/lazy.py": "x"}}, open: &open, closed: &closed}
		if cancelled {
			f.cancel = cancel
		}
		h.app.Files = f
		code := h.app.Run(ctx, []string{"convert", "--no-hub", "--no-libc-swap", "--carry-copied"})
		if open != 1 || closed != 1 {
			t.Errorf("cancelled %v: %d opened, %d closed", cancelled, open, closed)
		}
		if cancelled != (code != 0) || cancelled && len(h.wrote) != 0 {
			t.Errorf("cancelled %v: status %d\n%s", cancelled, code, h.stdout)
		}
	}
}

func TestCarryCopiedWholeHubPackage(t *testing.T) {
	items, err := (&App{}).carryCopied(context.Background(), &compose.Project{}, t.TempDir(), t.TempDir(), []*compose.Service{{Name: "web", Build: &compose.Build{}}},
		map[string]gen.ServiceInput{"web": {HubWhole: true, Observed: &observe.Result{Sysroot: t.TempDir()}}}, nil, &runState{})
	if err != nil || len(items) != 1 || items[0].Kind != plan.Unsupported || !strings.Contains(items[0].Message, "the package of the hub is used whole") {
		t.Errorf("%+v %v", items, err)
	}
}

// With --parents the part of the source before /./ is not kept, and a variable that ENV sets after
// the line, or twice in a stage that is reached through a variable, is not guessed from the image.
func TestCopyDestsPivotAndEnv(t *testing.T) {
	ctxDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ctxDir, "x/app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "x/app/profile"), []byte("p"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := dockerfile.Parse(strings.NewReader("ARG B=one\nFROM alpine AS one\nENV T=/a\nENV T=/b\nFROM $B\nCOPY --parents x/./app/profile /etc/\nCOPY x/app/profile $D/\nCOPY x/app/profile $T/\nENV D=/later\n"))
	if err != nil {
		t.Fatal(err)
	}
	c := copyContext{in: prebuildInput{File: f, ContextDir: ctxDir}, image: &docker.ImageConfig{Env: []string{"D=/later", "T=/b"}}}
	var got []string
	for _, d := range c.dests() {
		p := d.path
		if p == "" {
			p = "?" + d.written
		}
		got = append(got, p+" "+strings.Join(d.names, ","))
	}
	want := []string{"/etc app/profile", "?$D/ profile", "?$T/ profile"}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCarryLinesCapAndEmpty(t *testing.T) {
	var res carry.Result
	for i := range maxCarryListed + 5 {
		res.Why = append(res.Why, fmt.Sprintf("reason %d.", i))
	}
	lines := carryLines(copyDest{verb: "COPY", path: "/a"}, res)
	if len(lines) != 1 || !strings.Contains(lines[0].Message, "and 5 more") || strings.Contains(lines[0].Message, fmt.Sprintf("reason %d.", maxCarryListed)) {
		t.Errorf("%+v", lines)
	}
	lines = carryLines(copyDest{verb: "COPY", path: "/a"}, carry.Result{Dirs: []string{"/a/logs"}})
	if len(lines) != 1 || !strings.Contains(lines[0].Message, `added 1 empty directories: "/a/logs"`) {
		t.Errorf("%+v", lines)
	}
}

// Two stages for the platforms; what docker builds of the Dockerfiles that the tests of the
// variables of a FROM use is in TestFromVariablesAsDocker.
const platformStages = "FROM busybox AS rt-amd64\nCOPY a /app/who\nFROM busybox AS rt-arm64\nCOPY b /app/who\n"

func TestFromVariables(t *testing.T) {
	for name, tc := range map[string]struct{ head, from, want string }{
		"default of a platform name": {"ARG TARGETARCH=arm64\n", "rt-$TARGETARCH", "rt-arm64"},
		"unset, default word":        {"ARG B\n", "${B:-rt-arm64}", "rt-arm64"},
		"unset, word without colon":  {"ARG B\n", "${B-rt-arm64}", "rt-arm64"},
		"unset, suffix":              {"ARG V\n", "rt-arm64${V:+-$V}", "rt-arm64"},
		"unset, suffix no colon":     {"ARG V\n", "rt-arm64${V+-x}", "rt-arm64"},
		"unset in a default":         {"ARG V\nARG B=rt-arm64$V\n", "$B", "rt-arm64"},
		"empty is not unset":         {"ARG V=\n", "rt-arm64${V-x}", "rt-arm64"},
		"declared again":             {"ARG B=rt-arm64\nARG B\n", "${B:-rt-amd64}", "rt-arm64"},
	} {
		f, err := dockerfile.Parse(strings.NewReader(tc.head + platformStages + "FROM " + tc.from + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		chain, unknown := stageChain(prebuildInput{File: f}, &docker.ImageConfig{OS: "linux", Architecture: "amd64"})
		if unknown != nil || len(chain) != 2 || chain[0].Name != tc.want {
			t.Errorf("%s: %d stages, first %q, unknown %v", name, len(chain), chain[0].Name, unknown != nil)
		}
	}
}

// The files of a git source, or of an archive that --unpack=true unpacks, are not known: the
// report does not say that they are not in the image.
func TestCarryCopiedAddNamesNotKnown(t *testing.T) {
	for _, add := range []string{
		"ADD https://github.com/x/tool.git /opt/",
		"ADD https://github.com/x/tool.git?branch=main /opt/",
		"ADD https://github.com/x/tool#v1 /opt/",
		"ADD git@github.com:x/tool /opt/",
		"ADD --unpack=true https://example.com/tool.tar.gz /opt/",
	} {
		out, _ := carryRun(t, "", "FROM alpine\n"+add+"\n", nil, map[string]string{"/opt": "/", "/opt/tool": "t"})
		if !strings.Contains(out, "the names of the files the instruction added are not known") || strings.Contains(out, "it is not in the built image") {
			t.Errorf("%q: wrong reason\n%s", add, out)
		}
	}
}

func TestCarryCopiedAddNoUnpack(t *testing.T) {
	var pack bytes.Buffer
	tw := tar.NewWriter(&pack)
	if err := tw.WriteHeader(&tar.Header{Name: "tool", Typeflag: tar.TypeReg, Mode: 0o644, Size: 1}); err != nil {
		t.Fatal(err)
	}
	tw.Write([]byte("t"))
	tw.Close()
	out, sys := carryRun(t, "", "FROM alpine\nADD --unpack=false out.tar /opt/\n", map[string]string{"out.tar": pack.String()},
		map[string]string{"/opt": "/", "/opt/out.tar": "x"})
	if !inSysroot(sys, "opt/out.tar") {
		t.Errorf("the archive that is not unpacked is not carried\n%s", out)
	}
}

// A link written with a "./" at its start is kept.
func TestCarryCopiedDotSlashLink(t *testing.T) {
	out, sys := carryRun(t, "", "FROM alpine\nCOPY a /a\n", nil, map[string]string{"/a": "/", "/a/f": "x", "/a/l": "->./f"})
	if to, err := os.Readlink(filepath.Join(sys, "a/l")); err != nil || to != "./f" {
		t.Errorf("link %q %v\n%s", to, err, out)
	}
}

// A link that leads to nothing in the image too is a note.
func TestCarryCopiedDanglingInImage(t *testing.T) {
	out, _ := carryRun(t, "", "FROM alpine\nCOPY a /a\n", nil, map[string]string{"/a": "/", "/a/l": "->nowhere"})
	if !strings.Contains(out, "  note carry-copied line 2: COPY to \"/a\": 1 links that lead to nothing in the built image either") || strings.Contains(out, "unsupported carry-copied") {
		t.Errorf("not a note\n%s", out)
	}
}

// The links are judged after all the destinations: the target of one of the first is
// brought by the second.
func TestCarryCopiedLinksJudgedAtTheEnd(t *testing.T) {
	h := newHarness(t)
	h.write("ctx/Dockerfile", "FROM alpine\nCOPY a /a\nCOPY b /b\n")
	h.write("compose.yaml", "services:\n  web:\n    build: ./ctx\n")
	h.app.Files = carryFiles{files: map[string]string{"/a": "/", "/a/l": "->seen", "/a/seen": "->/b/x", "/b": "/", "/b/x": "x"}, opened: &[]string{}}
	sys := t.TempDir()
	// the observation saw the absolute link, not its target
	if err := os.MkdirAll(filepath.Join(sys, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/b/x", filepath.Join(sys, "a/seen")); err != nil {
		t.Fatal(err)
	}
	observeFake := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		r, err := observeFake(ctx, o)
		if err == nil {
			r.Sysroot = sys
		}
		return r, err
	}
	h.mustRun(0, "convert", "--no-hub", "--no-libc-swap", "--carry-copied")
	if out := h.stdout.String(); strings.Contains(out, "lead to nothing") {
		t.Errorf("judged too early\n%s", out)
	}
}
