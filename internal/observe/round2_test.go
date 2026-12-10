package observe

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// within runs f and fails when it does not end in d. The goroutine of a red run is left behind.
func within(t *testing.T, d time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		f()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("did not end in %s", d)
	}
}

// An included directory with links to itself: the walk of directories has no set of visited
// directories, so k links give k^depth walks (the file cap counts only new files).
func TestRound2IncludeDirectoryWithLinksToItselfEnds(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf":    "Include conf/extra\n",
		"usr/local/apache2/conf/extra/vh.conf": "ErrorLog /dev/stderr\n",
	})
	for i := 0; i < 6; i++ {
		if err := os.Symlink(".", filepath.Join(dir, fmt.Sprintf("usr/local/apache2/conf/extra/loop%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	r := &run{once: map[string]bool{}}
	within(t, 30*time.Second, func() { r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil) })
}

// A file under the 4 MiB cap made of continued lines: the joiner copies the growing line at each
// step, so the work grows with the square of the length.
func TestRound2LongContinuationIsLinear(t *testing.T) {
	text := strings.Repeat("a\\\n", 1300000) + "ErrorLog /dev/stderr\n"
	if len(text) > maxApacheConf {
		t.Fatalf("precondition: %d bytes is over the cap", len(text))
	}
	within(t, 30*time.Second, func() { rewriteApacheLogs("f", text) })
}

// apache joins a line that ends with one backslash, not with two ("match [^\\]\\[\r]\n only" in
// ap_cfg_getline of server/util.c): a line that ends with an escaped backslash does not swallow
// the next directive, which here names the console and must be rewritten or said.
func TestRound2DoubleBackslashIsNotAContinuation(t *testing.T) {
	_, ch, warns := rewriteApacheLogs("f", "Define DIR C:\\\\\nErrorLog /proc/self/fd/2\n")
	if len(ch) == 0 && len(warns) == 0 {
		t.Errorf("ErrorLog /proc/self/fd/2 after a line ending with \\\\ was neither rewritten nor said")
	}
}
