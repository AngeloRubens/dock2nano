package observe

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// etcd makes wal.tmp/0.wal and renames the directory; clickhouse does it for each part
func TestR2DirectoryRenamedIntoPlace(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/data/wal.tmp/0.wal", O_RDWR|O_CREAT, 0600) = 8` + "\n" +
		`11 rename("/data/wal.tmp", "/data/wal") = 0` + "\n"
	s.d.files["/data/wal"] = entry{dir: true}
	s.d.files["/data/wal/0.wal"] = entry{data: "rows"}
	s.o.CarryRenamed = []string{"/data"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(res.Sysroot, "data", "wal", "0.wal")); err != nil {
		_, dirErr := os.Stat(filepath.Join(res.Sysroot, "data", "wal"))
		t.Errorf("%v (the directory: %v); vanished %d; warnings mention it: %v", err, dirErr, res.Vanished, strings.Contains(strings.Join(res.Warnings, "\n"), "/data/wal"))
	}
}
