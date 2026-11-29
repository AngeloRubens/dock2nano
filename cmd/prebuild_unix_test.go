//go:build !windows

package cmd

import (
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

// TestPrebuildDoesNotFollowALinkedWorkflowsDirectory: the directory of the
// workflows is read only when it is a directory, not a link to one.
func TestPrebuildDoesNotFollowALinkedWorkflowsDirectory(t *testing.T) {
	dir := t.TempDir()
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
	if err := os.Symlink(other, filepath.Join(dir, ".github", "workflows")); err != nil {
		t.Fatal(err)
	}
	f, err := dockerfile.Parse(strings.NewReader("FROM alpine\nCOPY app /app\n"))
	if err != nil {
		t.Fatal(err)
	}
	ws := prebuildChecks(prebuildInput{File: f, ContextDir: dir})
	if len(ws) != 1 {
		t.Errorf("warnings %q", ws)
	}
}
