//go:build !windows

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// a .env that is a pipe is not opened (it would wait for a writer): it is a warning
func TestDotEnvThatIsAPipeIsNotRead(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: web\n      dockerfile: ${DF:-Dockerfile}\n")
	if err := syscall.Mkfifo(filepath.Join(h.dir, ".env"), 0o644); err != nil {
		t.Skip(err)
	}
	h.write("web/Dockerfile", "FROM alpine\nEXPOSE 80\n")
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "is not read") {
		t.Fatalf("stderr %q", h.stderr.String())
	}
}

// docker compose reads a .env that is a link to a file outside the project
// directory (a shared env file); the tool reads it too.
func TestDotEnvLinkOutsideTheDirectoryIsRead(t *testing.T) {
	h := newHarness(t)
	h.write("proj/compose.yaml", "services:\n  web:\n    build:\n      context: ${CTX_DIR}\n")
	h.write("proj/web/Dockerfile", "FROM alpine\nEXPOSE 80\n")
	h.write("shared.env", "CTX_DIR=web\n")
	if err := os.Symlink("../shared.env", filepath.Join(h.dir, "proj", ".env")); err != nil {
		t.Skip(err)
	}
	h.mustRun(0, "convert", "-f", filepath.Join(h.dir, "proj", "compose.yaml"))
	if len(h.dock.builds) != 1 || h.dock.builds[0].Context != filepath.Join(h.dir, "proj", "web") {
		t.Fatalf("builds = %+v, stderr %q", h.dock.builds, h.stderr.String())
	}
}

// a link to a pipe is not opened either
func TestDotEnvLinkToAPipeIsNotRead(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: web\n      dockerfile: ${DF:-Dockerfile}\n")
	if err := syscall.Mkfifo(filepath.Join(h.dir, "fifo"), 0o644); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink("fifo", filepath.Join(h.dir, ".env")); err != nil {
		t.Skip(err)
	}
	h.write("web/Dockerfile", "FROM alpine\nEXPOSE 80\n")
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "is not read") {
		t.Fatalf("stderr %q", h.stderr.String())
	}
}
