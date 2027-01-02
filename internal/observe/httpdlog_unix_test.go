//go:build unix

package observe

import (
	"path/filepath"
	"syscall"
	"testing"
)

// A file named by an Include that is not a regular file (a fifo) is said, not skipped without a word.
func TestIncludeOfAFifoIsSaid(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/pipe.conf\n"})
	if err := syscall.Mkfifo(filepath.Join(dir, "usr/local/apache2/conf/pipe.conf"), 0o644); err != nil {
		t.Skip("no fifo: ", err)
	}
	r := &run{once: map[string]bool{}}
	r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if !hasWarn(r, "is not a regular file") {
		t.Errorf("warnings %q", r.warn)
	}
}
