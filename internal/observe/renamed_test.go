package observe

import (
	"context"
	"fmt"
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

// etcd makes wal.tmp/0.wal and renames the directory; clickhouse does it for each part
func TestCarryDirectoryRenamedIntoPlace(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/data/wal.tmp/0.wal", O_RDWR|O_CREAT, 0600) = 8` + "\n" +
		`11 rename("/data/wal.tmp", "/data/wal") = 0` + "\n" +
		// made outside the directory of the volume, then moved into it, and moved again
		`11 openat(AT_FDCWD, "/work/new/parts/p1", O_WRONLY|O_CREAT, 0600) = 9` + "\n" +
		`11 rename("/work/new", "/data/tmp_all") = 0` + "\n" +
		`11 rename("/data/tmp_all", "/data/all") = 0` + "\n"
	s.d.files["/data/wal"] = entry{dir: true}
	s.d.files["/data/wal/0.wal"] = entry{data: "rows"}
	s.d.files["/data/all"] = entry{dir: true}
	s.d.files["/data/all/parts/p1"] = entry{data: "part"}
	s.o.CarryRenamed = []string{"/data"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/data/wal/0.wal", "/data/all/parts/p1"} {
		if _, err := os.Stat(filepath.Join(res.Sysroot, filepath.FromSlash(p))); err != nil || !slices.Contains(res.Made, p) {
			t.Errorf("%s: %v; made = %v", p, err, res.Made)
		}
	}
}

// one temporary directory used again for each part: every file was in one part only, and docker
// is not asked for the files of the parts before
func TestCarryDirectoryUsedAgain(t *testing.T) {
	const parts = 50
	s := newScene(t)
	for i := range parts {
		s.d.traceTxt += fmt.Sprintf("11 openat(AT_FDCWD, \"/data/tmp/f%d\", O_WRONLY|O_CREAT, 0600) = 8\n", i) +
			fmt.Sprintf("11 rename(\"/data/tmp\", \"/data/part%d\") = 0\n", i)
		s.d.files[fmt.Sprintf("/data/part%d", i)] = entry{dir: true}
		s.d.files[fmt.Sprintf("/data/part%d/f%d", i, i)] = entry{data: "rows"}
	}
	s.o.CarryRenamed = []string{"/data"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := range parts {
		if p := fmt.Sprintf("/data/part%d/f%d", i, i); !slices.Contains(res.Made, p) {
			t.Errorf("%s is not in made", p)
		}
	}
	if len(s.d.copied) > 10*parts {
		t.Errorf("docker was asked for %d paths", len(s.d.copied))
	}
}
