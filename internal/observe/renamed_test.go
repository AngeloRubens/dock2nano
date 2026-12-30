package observe

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// redis writes temp-N.rdb and renames it to dump.rdb
func TestCarryRenamedIntoPlace(t *testing.T) {
	for _, on := range []bool{true, false} {
		s := newScene(t)
		s.d.traceTxt += `11 openat(AT_FDCWD, "/data/temp-1.rdb", O_WRONLY|O_CREAT|O_TRUNC, 0644) = 8` + "\n" +
			`11 rename("/data/temp-1.rdb", "/data/dump.rdb") = 0` + "\n" +
			`11 rename("/data/x", "/elsewhere/y") = 0` + "\n"
		s.d.files["/data/dump.rdb"] = entry{data: "rows"}
		s.d.files["/elsewhere/y"] = entry{data: "other"}
		if on {
			s.o.CarryRenamed = []string{"/data"}
		}
		res, err := s.observe(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		_, statErr := os.Stat(filepath.Join(res.Sysroot, "data", "dump.rdb"))
		if (statErr == nil) != on || slices.Contains(res.Made, "/data/dump.rdb") != on {
			t.Errorf("on=%v: carried: %v, made = %v", on, statErr, res.Made)
		}
		if slices.Contains(res.Made, "/elsewhere/y") {
			t.Errorf("made = %v", res.Made)
		}
	}
}
