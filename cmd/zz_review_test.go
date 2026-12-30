package cmd

import (
	"archive/tar"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// reviewRun converts one built service and returns the report and the sysroot.
func reviewRun(t *testing.T, service, dockerfile string, ctxFiles, image map[string]string) (string, string) {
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

func reviewHas(sys, p string) bool {
	_, err := os.Lstat(filepath.Join(sys, p))
	return err == nil
}

// COPY . /etc/ with a dot file: the file itself is carried, not the file of the base without the dot.
func TestReviewDotFile(t *testing.T) {
	out, sys := reviewRun(t, "", "FROM alpine\nCOPY . /etc/\n", map[string]string{".profile": "mine"},
		map[string]string{"/etc": "/", "/etc/.profile": "mine", "/etc/profile": "of the base"})
	if !reviewHas(sys, "etc/.profile") {
		t.Errorf(".profile is not carried\n%s", out)
	}
	if reviewHas(sys, "etc/profile") {
		t.Errorf("/etc/profile of the base is carried\n%s", out)
	}
}

func TestReviewExclude(t *testing.T) {
	out, sys := reviewRun(t, "", "FROM alpine\nCOPY --exclude=profile conf/ /etc/\n", map[string]string{"conf/profile": "x", "conf/mine": "m"},
		map[string]string{"/etc": "/", "/etc/mine": "m", "/etc/profile": "of the base"})
	if reviewHas(sys, "etc/profile") {
		t.Errorf("/etc/profile of the base is carried for an excluded source\n%s", out)
	}
}

func TestReviewDockerignore(t *testing.T) {
	out, sys := reviewRun(t, "", "FROM alpine\nCOPY conf/ /etc/\n", map[string]string{"conf/profile": "x", "conf/mine": "m", ".dockerignore": "conf/profile\n"},
		map[string]string{"/etc": "/", "/etc/mine": "m", "/etc/profile": "of the base"})
	if reviewHas(sys, "etc/profile") {
		t.Errorf("/etc/profile of the base is carried for an ignored source\n%s", out)
	}
}

func TestReviewParents(t *testing.T) {
	out, sys := reviewRun(t, "", "FROM alpine\nCOPY --parents app/profile /etc/\n", map[string]string{"app/profile": "x"},
		map[string]string{"/etc": "/", "/etc/app": "/", "/etc/app/profile": "x", "/etc/profile": "of the base"})
	if reviewHas(sys, "etc/profile") {
		t.Errorf("/etc/profile of the base is carried\n%s", out)
	}
	if !reviewHas(sys, "etc/app/profile") {
		t.Errorf("the copied file is not carried\n%s", out)
	}
}

// docs: "paths under a bind mount or a tmpfs of the service are not carried".
func TestReviewTmpfsKey(t *testing.T) {
	out, sys := reviewRun(t, "    tmpfs:\n      - /app\n", "FROM alpine\nCOPY lazy.py /app/\n", map[string]string{"lazy.py": "x"},
		map[string]string{"/app": "/", "/app/lazy.py": "x"})
	if reviewHas(sys, "app/lazy.py") {
		t.Errorf("a file under a tmpfs of the service is carried\n%s", out)
	}
}

func TestReviewWorkdirSpace(t *testing.T) {
	out, sys := reviewRun(t, "", "FROM alpine\nWORKDIR /my app\nCOPY a ./\n", map[string]string{"a": "x"},
		map[string]string{"/my app": "/", "/my app/a": "x"})
	if !reviewHas(sys, "my app/a") {
		t.Errorf("the file is not carried\n%s", out)
	}
}

type reviewFiles struct{ images map[string]map[string]string }

func (f reviewFiles) OpenImage(ctx context.Context, image string) (ImageReader, error) {
	opened := []string{}
	ff := &fakeFiles{images: f.images}
	rd, err := ff.OpenImage(ctx, image)
	if err != nil {
		return nil, err
	}
	return reviewReader{rd, carryReader{carryFiles{files: f.images[image], opened: &opened}}}, nil
}

type reviewReader struct {
	ImageReader
	c carryReader
}

func (r reviewReader) Tar(ctx context.Context, p string, fn func(*tar.Header, io.Reader) (bool, error)) (bool, error) {
	return r.c.Tar(ctx, p, fn)
}

// A musl JRE that the Dockerfile copies, on a service whose JVM is replaced by a glibc one: the
// musl JVM must not be put back in the package.
func TestReviewJvmSwap(t *testing.T) {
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
	h.app.Files = reviewFiles{images: map[string]map[string]string{"dock2nano/camel/web:latest": files, camelID: files}}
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
	if got := h.names(); len(got) != 1 || !strings.Contains(got[0], "/jvm/") {
		t.Fatalf("observed %v, the JVM was not replaced\n%s\n%s", got, h.stdout, h.stderr)
	}
	if reviewHas(sys, "jre/bin/java") {
		t.Errorf("the musl java of the original is in the package\n%s", h.stdout)
	}
}
