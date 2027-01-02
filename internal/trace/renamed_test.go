package trace

import (
	"reflect"
	"testing"
)

func TestRenamedPaths(t *testing.T) {
	const text = `7 rename("/d/tmp-1", "/d/a") = 0
7 renameat(AT_FDCWD, "tmp-2", AT_FDCWD, "b") = 0
7 renameat2(AT_FDCWD, "/d/tmp-3", AT_FDCWD, "/d/c", RENAME_NOREPLACE) = 0
7 renameat(5, "tmp-4", 5, "unknown") = 0
7 renameat(5, "tmp-5", AT_FDCWD, "d") = 0
7 rename("/d/gone", "/d/failed") = -1 ENOENT (No such file or directory)
7 rename("/d/tmp-6", "/d/e" <unfinished ...>
8 rename("/d/tmp-7", "/d/refused" <unfinished ...>
7 <... rename resumed>) = 0
8 <... rename resumed>) = -1 EACCES (Permission denied)
9 rename("/d/tmp-8", "/d/never" <unfinished ...>
`
	want := []string{"/d/a", "/d/c", "/d/e", "/w/b", "/w/d"}
	if got := RenamedPaths([]byte(text), "/w", 0); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
