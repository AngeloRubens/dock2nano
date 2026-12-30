package output

import (
	"os"
	"path/filepath"
	"testing"
)

func TestR2DanglingLinkIsAVolumeForOps(t *testing.T) {
	r := newVolumeRun(t)
	r.write(false)
	dir := filepath.Join(r.home, ".ops", "volumes")
	os.MkdirAll(dir, 0o755)
	if err := os.Symlink("/not/mounted/db.raw", filepath.Join(dir, "p_db-abc123:1.raw")); err != nil {
		t.Skip(err)
	}
	out, _ := r.run()
	if c := r.calls(); len(c) != 0 {
		t.Errorf("a second volume was made beside the link: %q\n%s", c, out)
	}
}
