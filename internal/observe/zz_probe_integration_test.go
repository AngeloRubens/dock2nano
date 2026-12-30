//go:build integration

package observe_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// the longest argument that Linux takes (131071 bytes and the NUL), and 6000 arguments
func TestProbeLimitArguments(t *testing.T) {
	needDocker(t)
	long := strings.Repeat("A", 131071)
	for _, c := range []struct {
		name string
		args []string
	}{{"longest", []string{long}}, {"many", strings.Split(strings.Repeat("x ", 5999)+"last", " ")}} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			dir := t.TempDir()
			df := "FROM alpine:3.20\nRUN apk add --no-cache busybox-extras && mkdir /www && echo ok > /www/index.html\nEXPOSE 8080\n" +
				`CMD ["/usr/sbin/httpd","-f","-p","8080","-h","/www","-r","` + strings.Join(c.args, `","`) + `"]` + "\n"
			if c.name == "longest" {
				// BuildKit refuses a line over 65535 bytes: a script makes the argument
				df = "FROM alpine:3.20\nRUN apk add --no-cache busybox-extras && mkdir /www && echo ok > /www/index.html\nEXPOSE 8080\n" +
					`CMD ["/bin/sh","-c","exec /usr/sbin/httpd -f -p 8080 -h /www -r \"$(head -c 131071 /dev/zero | tr '\\0' A)\""]` + "\n"
			}
			if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(df), 0644); err != nil {
				t.Fatal(err)
			}
			tag := "d2n-probe-" + randomSuffix(t) + ":latest"
			t.Cleanup(func() { _ = exec.Command("docker", "rmi", "--force", tag).Run() })
			d := docker.Default()
			if err := d.Build(ctx, docker.BuildOptions{Context: dir, Tag: tag, Quiet: true}); err != nil {
				t.Fatalf("PROBE Build: %.300v", err)
			}
			res, err := observe.Observe(ctx, d, observe.Options{Image: tag, Seconds: 10})
			if err != nil {
				s := err.Error()
				t.Fatalf("PROBE Observe: %.300s ... %s", s, s[max(0, len(s)-300):])
			}
			t.Cleanup(func() { os.RemoveAll(res.Sysroot) })
			last := ""
			if len(res.Argv) > 0 {
				last = res.Argv[len(res.Argv)-1]
			}
			t.Logf("PROBE argv %d last %d bytes warnings %d", len(res.Argv), len(last), len(res.Warnings))
			if len(res.Argv) != 7+len(c.args) || last != c.args[len(c.args)-1] {
				t.Errorf("PROBE argv %d elements, last %d bytes", len(res.Argv), len(last))
			}
			for _, w := range res.Warnings {
				t.Logf("PROBE warning of %d bytes: %.120s", len(w), w)
			}
		})
	}
}
