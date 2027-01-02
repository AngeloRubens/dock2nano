//go:build !windows

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The .env is a regular file when it is checked and a pipe when it is opened:
// the check after the opening must see it. Without that check the pipe is
// opened without waiting and read as an empty file, with no warning.
func TestDotEnvReplacedByAPipeAfterTheCheckIsNotRead(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	if err := os.WriteFile(p, []byte("A=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := betweenStatAndOpen
	t.Cleanup(func() { betweenStatAndOpen = old })
	betweenStatAndOpen = func() {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(p, 0o644); err != nil {
			t.Skip(err)
		}
	}
	data, err := readDotEnv(dir)
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("data %q, err %v: a pipe that replaced the file was read", data, err)
	}
}
