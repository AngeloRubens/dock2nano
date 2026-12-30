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
)

// The whole convert on a Debian image, with and without the flag.
func TestOpusRealConvert(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"compose.yaml": "name: opus\nservices:\n  web:\n    build: .\n    tmpfs: /app/tmp\n",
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
	run := func(extra ...string) (string, map[string]string) {
		home, out := t.TempDir(), t.TempDir()
		var stdout, stderr bytes.Buffer
		app := newApp()
		app.Stdout, app.Stderr = &stdout, &stderr
		app.Getwd = func() (string, error) { return dir, nil }
		args := append([]string{"convert", "-f", filepath.Join(dir, "compose.yaml"), "--ops-home", home, "-o", out, "--seconds", "8", "--no-hub"}, extra...)
		if code := app.Run(context.Background(), args); code != 0 {
			t.Fatalf("status %d\n%s\n%s", code, stderr.String(), stdout.String())
		}
		files := map[string]string{}
		filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
			_, rel, ok := strings.Cut(p, "/sysroot/")
			if err != nil || !ok {
				return nil
			}
			info, _ := d.Info()
			s := info.Mode().String()
			if d.Type().IsRegular() {
				b, _ := os.ReadFile(p)
				if len(b) < 50 {
					s += " " + string(b)
				}
			}
			files["/"+rel] = s
			return nil
		})
		return stdout.String(), files
	}
	plainOut, plain := run()
	out, got := run("--carry-copied")
	if strings.Contains(plainOut, "carry-copied") {
		t.Error("the report without the flag names it")
	}
	for p, s := range got {
		if _, ok := plain[p]; !ok {
			t.Logf("ADDED %s %s", p, s)
		}
	}
	for p := range plain {
		if _, ok := got[p]; !ok {
			t.Logf("ONLY WITHOUT %s", p)
		}
	}
	t.Logf("report:\n%s", out)
	if _, ok := got["/srv/site/early.txt"]; !ok && !strings.Contains(out, "early.txt") && !strings.Contains(out, "/srv/site") && !strings.Contains(out, "TARGETARCH") {
		t.Error("the COPY of the stage base-amd64 is neither carried nor reported")
	}
	for _, p := range []string{"/app/late.txt", "/app/hard", "/etc/myapp/a/b.conf"} {
		if _, ok := got[p]; !ok {
			t.Errorf("%s is missing", p)
		}
	}
	for _, p := range []string{"/app/abs", "/app/pipe", "/app/tmp/t.txt"} {
		if _, ok := got[p]; ok {
			t.Errorf("%s is carried", p)
		}
	}
}
