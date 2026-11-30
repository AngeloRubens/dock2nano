//go:build !windows

package cmd

import (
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
