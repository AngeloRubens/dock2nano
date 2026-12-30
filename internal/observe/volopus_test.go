package observe

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// redis writes temp-N.rdb and renames it to dump.rdb
func TestVolOpusRenamedIntoPlace(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/data/temp-1.rdb", O_WRONLY|O_CREAT|O_TRUNC, 0644) = 8` + "\n" +
		`11 rename("/data/temp-1.rdb", "/data/dump.rdb") = 0` + "\n"
	s.d.files["/data/dump.rdb"] = entry{data: "rows"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(res.Sysroot, "data", "dump.rdb")); err != nil {
		t.Errorf("not carried: %v", err)
	}
	if !slices.Contains(res.Made, "/data/dump.rdb") {
		t.Errorf("made = %v", res.Made)
	}
}
