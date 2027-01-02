//go:build unix

package observe

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The shell command that asks a container for a file is run here for real: a missing file is M, a
// FIFO is N and is not opened (head on it would never return), a regular file is F and its bytes.
func TestReadFileCmdOnRealFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "script"), []byte("#!/bin/sh\nexec \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big"), []byte(strings.Repeat("x", MaxReadFile+10)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o644); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(name string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := readFileCmd(filepath.Join(dir, name))
		c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
		// a head that is blocked on a FIFO keeps the pipe open: do not wait for it for ever
		c.WaitDelay = time.Second
		out, err := c.Output()
		if err != nil {
			return "error: " + err.Error()
		}
		return string(out)
	}
	if got := run("missing"); got != "M\n" {
		t.Errorf("missing: %q", got)
	}
	if got := run("fifo"); got != "N\n" {
		t.Errorf("fifo: %q", got)
	}
	if got := run("dir"); got != "N\n" {
		t.Errorf("directory: %q", got)
	}
	if got := run("script"); got != "F\n#!/bin/sh\nexec \"$@\"\n" {
		t.Errorf("script: %q", got)
	}
	if got := run("big"); !strings.HasPrefix(got, "F\n") || len(got) != 2+MaxReadFile+1 {
		t.Errorf("big: %d bytes", len(got))
	}
}
