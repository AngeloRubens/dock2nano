//go:build unix

package observe

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Review round 6, major 2. docker (runc) looks a bare entrypoint up in the PATH of the image as
// exec.LookPath does: a file that has no execute bit is skipped and the next directory is tried
// (the workflow review6-docker.yml shows it on a real container). The answer of readFileCmd is the
// same for an executable script and for one with mode 0644, so replaceableEntrypoint judges the
// first existing candidate even when docker runs a later one: a script of the user that does more
// is then replaced on the strength of a script that docker never runs.
func TestReadFileCmdTellsANonExecutableFile(t *testing.T) {
	dir := t.TempDir()
	body := []byte("#!/bin/sh\nexec \"$@\"\n")
	if err := os.WriteFile(filepath.Join(dir, "exec"), body, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "noexec"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(name string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := readFileCmd(filepath.Join(dir, name))
		out, err := exec.CommandContext(ctx, cmd[0], cmd[1:]...).Output()
		if err != nil {
			return "error: " + err.Error()
		}
		return string(out)
	}
	if a, b := run("exec"), run("noexec"); a == b {
		t.Errorf("an executable and a non-executable file get the same answer %q: the candidate that docker skips is judged", a)
	}
}
