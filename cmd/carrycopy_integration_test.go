//go:build integration

package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/carry"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
)

// --carry-copied on a real image: the destinations of a multi-stage Dockerfile are resolved and
// read with docker cp.
func TestCarryCopiedRealImage(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"Dockerfile": `FROM busybox AS build
RUN mkdir -p /out && echo built > /out/tool
FROM busybox AS rt
WORKDIR /srv
ARG SUB=data
COPY files/ $SUB/
FROM rt
COPY --from=build /out/tool /usr/bin/
COPY files/a.txt /etc/
COPY files/gone /gone
RUN rm /gone && ln -s /etc/passwd data/abs && ln -s a.txt data/rel && ln data/a.txt data/hard
CMD ["sh"]
`,
		"files/a.txt": "a", "files/sub/b.txt": "b", "files/gone": "g",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	d := docker.Default()
	tag := "carry-it/app:t"
	if err := d.Build(ctx, docker.BuildOptions{Context: dir, Dockerfile: filepath.Join(dir, "Dockerfile"), Tag: tag, Quiet: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = jvmDocker(t, "image", "rm", "-f", tag) })
	f, err := dockerfile.ParseFile(filepath.Join(dir, "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := d.Inspect(ctx, tag)
	if err != nil {
		t.Fatal(err)
	}
	rd, err := d.OpenImage(ctx, tag)
	if err != nil {
		t.Fatal(err)
	}
	defer rd.Close()
	sys := t.TempDir()
	c := &carry.Carrier{Source: rd, Sysroot: sys}
	var report []string
	for _, dest := range (copyContext{in: prebuildInput{File: f, ContextDir: dir}, image: cfg}).dests() {
		res, err := c.Dest(ctx, dest.path, dest.names)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range carryLines(dest, res) {
			report = append(report, it.Message)
		}
	}
	t.Log(strings.Join(report, "\n"))
	for p, want := range map[string]string{"srv/data/a.txt": "a", "srv/data/sub/b.txt": "b", "srv/data/hard": "a", "usr/bin/tool": "built\n", "etc/a.txt": "a"} {
		if got, err := os.ReadFile(filepath.Join(sys, p)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", p, got, err, want)
		}
	}
	if to, err := os.Readlink(filepath.Join(sys, "srv/data/rel")); err != nil || to != "a.txt" {
		t.Errorf("relative link: %q %v", to, err)
	}
	// nothing of the base image in the system directories, no absolute link, no removed file
	for _, p := range []string{"usr/bin/env", "bin", "etc/passwd", "srv/data/abs", "gone"} {
		if _, err := os.Lstat(filepath.Join(sys, p)); err == nil {
			t.Errorf("%s is carried", p)
		}
	}
}
