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
