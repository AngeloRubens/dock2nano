package carry

import (
	"os"
	"path/filepath"
	"testing"
)

// The limit of files is for files and links (File is "a file or a link that was added").
func TestOpusLinksCountForTheLimit(t *testing.T) {
	img := fakeImage{"/a": "/", "/a/f": "x", "/a/l1": "->f", "/a/l2": "->f", "/a/l3": "->f"}
	sys := t.TempDir()
	c := &Carrier{Source: img, Sysroot: sys, MaxFiles: 2}
	if res := dest(t, c, "/a", nil); len(res.Added) > 2 {
		t.Errorf("added %d with a limit of 2: %v", len(res.Added), res.Added)
	}
}

// A link whose target is not carried must not be added without a word.
func TestOpusDanglingLink(t *testing.T) {
	img := fakeImage{"/a": "/", "/a/abs": "->/etc/x", "/a/l": "->abs"}
	sys := t.TempDir()
	res := dest(t, &Carrier{Source: img, Sysroot: sys}, "/a", nil)
	if _, err := os.Stat(filepath.Join(sys, "a/l")); err != nil {
		t.Errorf("a link that leads nowhere is added: %v; why %q", res.Added, res.Why)
	}
}
