//go:build !windows

package cmd

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The warning about a special file that is not copied is printed once, though the start mode
// makes a second observation that copies the bind again.
func TestStartModeSecondObservationDoesNotRepeatTheBindWarnings(t *testing.T) {
	h := httpdHarness(t, httpdImage())
	h.write("compose.yaml", "services:\n  web:\n    image: httpd:2.4\n    volumes:\n      - ./data:/data\n")
	h.write("data/seed", "x")
	if err := syscall.Mkfifo(filepath.Join(h.dir, "data", "pipe"), 0o644); err != nil {
		t.Skip("no fifo: ", err)
	}
	h.mustRun(0, "convert")
	if len(h.observed) != 2 {
		t.Fatalf("observations: %d", len(h.observed))
	}
	if n := strings.Count(h.stderr.String(), "the special file pipe"); n != 1 {
		t.Errorf("the warning was printed %d times:\n%s", n, h.stderr)
	}
}
