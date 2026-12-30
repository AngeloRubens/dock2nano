//go:build integration

package cmd

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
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

// The whole convert on a Debian image: a FROM with TARGETARCH, and the flag adds to the package
// without taking anything from it.
func TestCarryCopiedRealConvert(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"compose.yaml": "name: carry-conv\nservices:\n  web:\n    build: .\n    tmpfs: /app/tmp\n",
		"Dockerfile": `FROM debian:bookworm-slim AS base-amd64
WORKDIR /srv/site
COPY early.txt ./
FROM busybox AS build
RUN mkdir -p /out && echo tool > /out/tool
FROM base-$TARGETARCH
WORKDIR /app
COPY --from=build /out /opt
ADD pack.tar.gz /usr/local/share/
COPY run.sh /bin/
COPY conf/ /etc/myapp/
COPY late.txt tmp/t.txt ./
COPY tmp/ /app/tmp/
RUN chmod 4111 late.txt && ln late.txt hard && ln -s late.txt rel && ln -s /etc/passwd abs && mkfifo pipe && mkdir empty && touch "$(printf 'bad\377name')"
CMD ["sleep","60"]
`,
		"early.txt": "early", "late.txt": "late", "run.sh": "#!/bin/sh\n", "conf/a/b.conf": "b", "tmp/t.txt": "t", "pk/in.txt": "in",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("tar", "-czf", filepath.Join(dir, "pack.tar.gz"), "-C", filepath.Join(dir, "pk"), "in.txt").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	run := func(extra ...string) (string, map[string]bool) {
		home, out := t.TempDir(), t.TempDir()
		var stdout, stderr bytes.Buffer
		app := newApp()
		app.Stdout, app.Stderr = &stdout, &stderr
		app.Getwd = func() (string, error) { return dir, nil }
		args := append([]string{"convert", "-f", filepath.Join(dir, "compose.yaml"), "--ops-home", home, "-o", out, "--seconds", "8", "--no-hub"}, extra...)
		if code := app.Run(context.Background(), args); code != 0 {
			t.Fatalf("status %d\n%s\n%s", code, stderr.String(), stdout.String())
		}
		files := map[string]bool{}
		filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
			if _, rel, ok := strings.Cut(p, "/sysroot/"); ok && err == nil {
				files["/"+rel] = true
			}
			return nil
		})
		return stdout.String(), files
	}
	plainOut, plain := run()
	out, got := run("--carry-copied")
	t.Log(out)
	if strings.Contains(plainOut, "carry-copied") {
		t.Error("the report without the flag names it")
	}
	for p := range plain {
		if !got[p] {
			t.Errorf("%s is only in the package made without the flag", p)
		}
	}
	for _, p := range []string{"/srv/site/early.txt", "/app/late.txt", "/app/hard", "/app/rel", "/app/empty", "/etc/myapp/a/b.conf"} {
		if !got[p] {
			t.Errorf("%s is missing", p)
		}
	}
	for _, p := range []string{"/app/abs", "/app/pipe", "/app/tmp/t.txt"} {
		if got[p] {
			t.Errorf("%s is carried", p)
		}
	}
	for _, want := range []string{"the names of the files the instruction added are not known", "whose files are put under their own names", "empty directories"} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q", want)
		}
	}
}

// What docker does with the variables of a FROM and with ADD --unpack, on which the tests
// of carrycopy_test.go rely.
func TestFromVariablesAsDocker(t *testing.T) {
	for name, tc := range map[string]struct{ df, want string }{
		"platform default":   {"ARG TARGETARCH=arm64\n" + platformStages + "FROM rt-$TARGETARCH\n", "b"},
		"unset word":         {"ARG B\n" + platformStages + "FROM ${B:-rt-arm64}\n", "b"},
		"unset word, no :":   {"ARG B\n" + platformStages + "FROM ${B-rt-arm64}\n", "b"},
		"unset suffix":       {"ARG V\n" + platformStages + "FROM rt-arm64${V:+-$V}\n", "b"},
		"unset suffix no :":  {"ARG V\n" + platformStages + "FROM rt-arm64${V+-x}\n", "b"},
		"empty is not unset": {"ARG V=\n" + platformStages + "FROM rt-arm64${V-x}\n", "b"},
		"declared again":     {"ARG B=rt-arm64\nARG B\n" + platformStages + "FROM ${B:-rt-amd64}\n", "b"},
	} {
		dir := t.TempDir()
		for n, c := range map[string]string{"Dockerfile": tc.df, "a": "a", "b": "b"} {
			if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if out, err := exec.Command("docker", "build", "-t", "dock2nano-from-test", dir).CombinedOutput(); err != nil {
			t.Errorf("%s: build: %v\n%s", name, err, out)
			continue
		}
		out, err := exec.Command("docker", "run", "--rm", "dock2nano-from-test", "cat", "/app/who").CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Errorf("%s: docker gives %q (%v), want %q", name, out, err, tc.want)
		}
	}
}
