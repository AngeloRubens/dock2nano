//go:build !windows

package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
)

// TestPrebuildDoesNotWaitOnSpecialFiles puts a pipe, and a link to a device,
// where the checks look for the files of the context: the tool must go on.
func TestPrebuildDoesNotWaitOnSpecialFiles(t *testing.T) {
	rows := []struct {
		name  string
		setup func(t *testing.T, dir string)
	}{
		{"Makefile is a pipe", func(t *testing.T, dir string) {
			if err := syscall.Mkfifo(filepath.Join(dir, "Makefile"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"Taskfile is a pipe", func(t *testing.T, dir string) {
			if err := syscall.Mkfifo(filepath.Join(dir, "Taskfile.yml"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"package.json is a pipe", func(t *testing.T, dir string) {
			if err := syscall.Mkfifo(filepath.Join(dir, "package.json"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"Makefile is a link to a device", func(t *testing.T, dir string) {
			if err := os.Symlink("/dev/zero", filepath.Join(dir, "Makefile")); err != nil {
				t.Fatal(err)
			}
		}},
		{".github/workflows is a pipe", func(t *testing.T, dir string) {
			if err := os.MkdirAll(filepath.Join(dir, ".github"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(filepath.Join(dir, ".github", "workflows"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"a workflow file is a pipe", func(t *testing.T, dir string) {
			if err := os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(filepath.Join(dir, ".github", "workflows", "ci.yml"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			dir := t.TempDir()
			r.setup(t, dir)
			f, err := dockerfile.Parse(strings.NewReader("FROM alpine\nCOPY app /app\n"))
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan []string, 1)
			go func() { done <- prebuildChecks(prebuildInput{File: f, ContextDir: dir, Single: true}) }()
			select {
			case ws := <-done:
				if count(ws, "is not in the build context") != 1 || count(ws, "candidates for the step") != 0 {
					t.Errorf("warnings %q", ws)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the checks wait on a file that is not a regular file")
			}
		})
	}
}

// prebuildUnixHints runs the checks on a context where a file is missing and
// returns the lines of the hint, or nil when there is none.
func prebuildUnixHints(t *testing.T, dir string) []string {
	t.Helper()
	f, err := dockerfile.Parse(strings.NewReader("FROM alpine\nCOPY app /app\n"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan []string, 1)
	go func() { done <- prebuildChecks(prebuildInput{File: f, ContextDir: dir}) }()
	select {
	case ws := <-done:
		for _, w := range ws {
			if strings.Contains(w, "candidates for the step") {
				return strings.Split(w, "\n")[1:]
			}
		}
		return nil
	case <-time.After(5 * time.Second):
		t.Fatal("the checks wait on a file")
	}
	return nil
}

// A link to a regular file of the context is read, like the file itself, and
// so is a link to the directory of the workflows.
func TestPrebuildReadsLinksToRegularFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "real.mk"), []byte("build:\n\ttrue\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.mk", filepath.Join(dir, "Makefile")); err != nil {
		t.Fatal(err)
	}
	lines := prebuildUnixHints(t, dir)
	if len(lines) != 1 || !strings.Contains(lines[0], "found in Makefile") {
		t.Errorf("link to a Makefile: %q", lines)
	}

	dir = t.TempDir()
	other := filepath.Join(dir, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "ci.yml"), []byte("steps:\n  - run: make release\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".github"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../other", filepath.Join(dir, ".github", "workflows")); err != nil {
		t.Fatal(err)
	}
	lines = prebuildUnixHints(t, dir)
	if len(lines) != 1 || !strings.Contains(lines[0], "ci.yml: run: make release") {
		t.Errorf("link to the workflows directory: %q", lines)
	}
}

// A pipe that has a writer with data in it is not read, by its name or through
// a link: only a regular file is.
func TestPrebuildDoesNotReadAPipeWithData(t *testing.T) {
	for _, link := range []bool{false, true} {
		dir := t.TempDir()
		fifo := filepath.Join(dir, "Makefile")
		if link {
			fifo = filepath.Join(dir, "fifo")
		}
		if err := syscall.Mkfifo(fifo, 0o644); err != nil {
			t.Fatal(err)
		}
		// a read and write open does not wait for the other end
		w, err := os.OpenFile(fifo, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.WriteString("build:\n\ttrue\n"); err != nil {
			t.Fatal(err)
		}
		if link {
			if err := os.Symlink("fifo", filepath.Join(dir, "Makefile")); err != nil {
				t.Fatal(err)
			}
		}
		if lines := prebuildUnixHints(t, dir); lines != nil {
			t.Errorf("link %v: the pipe was read: %q", link, lines)
		}
		w.Close()
	}
}

// A link whose target is outside the context is not followed, for a file and
// for the directory of the workflows.
func TestPrebuildRefusesLinksOutOfTheContext(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "real.mk"), []byte("build:\n\ttrue\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "ci.yml"), []byte("steps:\n  - run: make release\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	rel, err := filepath.Rel(dir, filepath.Join(outside, "real.mk"))
	if err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"Makefile": filepath.Join(outside, "real.mk"), "makefile": rel} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "gr.yaml"), []byte("builds: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "gr.yaml"), filepath.Join(dir, ".goreleaser.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".github"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, ".github", "workflows")); err != nil {
		t.Fatal(err)
	}
	if lines := prebuildUnixHints(t, dir); lines != nil {
		t.Errorf("a link out of the context was followed: %q", lines)
	}
}

// A workflow entry that links to a regular file is read; entries that link to a
// directory do not use one of the places for workflow files.
func TestPrebuildWorkflowLinks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "real.yml"), []byte("steps:\n  - run: make release\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wf := filepath.Join(dir, ".github", "workflows")
	if err := os.MkdirAll(wf, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../real.yml", filepath.Join(wf, "ci.yml")); err != nil {
		t.Fatal(err)
	}
	lines := prebuildUnixHints(t, dir)
	if len(lines) != 1 || !strings.Contains(lines[0], "ci.yml: run: make release") {
		t.Errorf("link to a workflow: %q", lines)
	}

	dir = t.TempDir()
	wf = filepath.Join(dir, ".github", "workflows")
	if err := os.MkdirAll(wf, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxWorkflowFiles; i++ {
		if err := os.Symlink("../..", filepath.Join(wf, fmt.Sprintf("a%02d.yml", i))); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(wf, "z.yml"), []byte("steps:\n  - run: make release\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lines = prebuildUnixHints(t, dir)
	if len(lines) != 1 || !strings.Contains(lines[0], "z.yml: run: make release") {
		t.Errorf("links to directories used the places: %q", lines)
	}
}

// The listing of a directory is made inside the context too: a link to a
// directory outside it is an error.
func TestOSFSReadDirInRefusesALinkOutOfTheDirectory(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "ci.yml"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "wf")); err != nil {
		t.Fatal(err)
	}
	if es, err := (osFS{}).ReadDirIn(dir, "wf"); err == nil {
		t.Errorf("listed %v", es)
	}
	if err := os.MkdirAll(filepath.Join(dir, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "real", "b.yml"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "real", "a.yml"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	es, err := (osFS{}).ReadDirIn(dir, "real")
	if err != nil || len(es) != 2 || es[0].Name() != "a.yml" {
		t.Errorf("listing %v, %v", es, err)
	}
}
