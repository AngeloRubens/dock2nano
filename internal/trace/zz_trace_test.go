package trace

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// 400 execve lines of 130 KB (52 MB) and the longest argument
func TestProbeBigLog(t *testing.T) {
	long := strings.Repeat("A", 131071)
	var b strings.Builder
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&b, "%d    execve(\"/bin/x\", [\"x\", \"%s\"], 0x7ffecc1a9c00 /* 64 vars */) = -1 ENOENT (No such file or directory)\n", 10, long)
	}
	fmt.Fprintf(&b, "%d    execve(\"/bin/y\", [\"y\", \"%s\"], 0x7ffecc1a9c00 /* 64 vars */) = 0\n", 10, long)
	raw := []byte(b.String())
	at := time.Now()
	e, ok := FinalExec(raw)
	t.Logf("BIGLOG %d bytes FinalExec %v", len(raw), time.Since(at))
	if !ok || len(e.Argv) != 2 || e.Argv[1] != long {
		t.Errorf("BIGLOG argv %d", len(e.Argv))
	}
	at = time.Now()
	TouchedPaths(raw, "/", 0)
	t.Logf("BIGLOG TouchedPaths %v", time.Since(at))
}
