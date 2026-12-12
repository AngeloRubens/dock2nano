package cmd

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// gunicorn reads options from the environment variable GUNICORN_CMD_ARGS (gunicorn/app/base.py,
// get_cmd_args_from_env) as if they were on the command line. With
// GUNICORN_CMD_ARGS="--certfile=/c.pem --keyfile=/k.pem" in the environment of the image the server
// speaks HTTPS; the start mode replaces the command by uvicorn, which does not read that variable,
// so the service is observed again and packaged as plain HTTP without a word. The command line
// handler withholds --certfile; the variable has to withhold too.
func TestGunicornCmdArgsInTheEnvironmentWithholds(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Env: []string{"GUNICORN_CMD_ARGS=--certfile=/c.pem --keyfile=/k.pem"}, Cmd: []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8443", "app:app"}}
	argv := []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8443", "app:app"}
	h := replacedHarness(t, img, "/usr/local/bin/python3.12", argv)
	inner := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		res, err := inner(ctx, o)
		if res != nil {
			res.Env = append(res.Env, img.Env...)
		}
		return res, err
	}
	h.mustRun(0, "convert")
	if len(h.observed) != 1 {
		t.Errorf("GUNICORN_CMD_ARGS sets certfile, and the command was replaced: the second observation ran %q", h.observed[len(h.observed)-1].Cmd)
	}
}

// the reader of the copy of the image tells a file that is not there from one that is there and
// cannot be read: the second one withholds the command when gunicorn loads it
func TestSysrootReaderTellsMissingFromUnreadable(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app", "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app", "big"), make([]byte, maxReadFile+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app", "ok"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(root, "app", "out")); err != nil {
		t.Skipf("no symlink here: %v", err)
	}
	read := sysrootReader(root)
	if d, ok := read("/app/missing"); ok || d != nil {
		t.Errorf("missing: %q, %v", d, ok)
	}
	for _, n := range []string{"dir", "big", "out"} {
		if d, ok := read("/app/" + n); ok || d == nil {
			t.Errorf("%s exists and cannot be read: data nil %v, ok %v", n, d == nil, ok)
		}
	}
	if d, ok := read("/app/ok"); !ok || string(d) != "x" {
		t.Errorf("ok: %q, %v", d, ok)
	}
}

// an empty GUNICORN_CMD_ARGS sets no option: the command is replaced
func TestGunicornCmdArgsEmptyDoesNotWithhold(t *testing.T) {
	if hasEnvValue([]string{"A=1", "GUNICORN_CMD_ARGS="}, "GUNICORN_CMD_ARGS") || hasEnvValue([]string{"GUNICORN_CMD_ARGS_X=1"}, "GUNICORN_CMD_ARGS") {
		t.Errorf("an empty value or another variable counts")
	}
	if !hasEnvValue([]string{"GUNICORN_CMD_ARGS=--x"}, "GUNICORN_CMD_ARGS") {
		t.Errorf("a value does not count")
	}
}
