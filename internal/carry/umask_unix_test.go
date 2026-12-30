//go:build unix

package carry

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestCarryModesWhateverTheUmask(t *testing.T) {
	sys := t.TempDir()
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	dest(t, &Carrier{Source: fakeImage{"/app": "/", "/app/sub": "/", "/app/sub/f": "x", "/app/empty": "/"}, Sysroot: sys}, "/app", nil)
	for p, want := range map[string]os.FileMode{"app": 0o755, "app/sub": 0o755, "app/sub/f": 0o644, "app/empty": 0o755} {
		fi, err := os.Stat(filepath.Join(sys, p))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != want {
			t.Errorf("%s: mode %o, want %o", p, fi.Mode().Perm(), want)
		}
	}
}
