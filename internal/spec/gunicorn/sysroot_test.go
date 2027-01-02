package gunicorn

import (
	"os"
	"path/filepath"
	"testing"
)

// sysrootReader does not read a file larger than the limit: the part that was read would be taken
// for the whole file
func TestSysrootReaderLimit(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "small"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "exact"), make([]byte, maxReadFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big"), make([]byte, maxReadFile+1), 0o644); err != nil {
		t.Fatal(err)
	}
	read := sysrootReader(dir)
	if d, ok := read("/small"); !ok || string(d) != "abc" {
		t.Errorf("small: %q, %v", d, ok)
	}
	if d, ok := read("/exact"); !ok || len(d) != maxReadFile {
		t.Errorf("exactly the limit: %d, %v", len(d), ok)
	}
	if d, ok := read("/big"); ok {
		t.Errorf("a file above the limit was read: %d bytes", len(d))
	}
	if _, ok := read("/missing"); ok {
		t.Errorf("a missing file was read")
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

// a copy of the image that cannot be opened does not say that a file is missing
func TestSysrootReaderWithNoSysroot(t *testing.T) {
	if d, ok := sysrootReader(filepath.Join(t.TempDir(), "no-such-sysroot"))("/app/x"); ok || d == nil {
		t.Errorf("a sysroot that cannot be opened: data nil %v, ok %v", d == nil, ok)
	}
}
