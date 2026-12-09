package observe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An image whose configuration directory is an absolute link (conf/extra -> /some/dir). The reads
// go through os.Root, but the write goes through the host path sysroot/.../conf/extra/x.conf, which
// the host kernel resolves through the link to /some/dir of the HOST. host is a directory of the
// host; the image has the same path inside the sysroot with a console target in it.
func TestReviewWriteDoesNotFollowAnAbsoluteDirectoryLinkOnTheHost(t *testing.T) {
	host := t.TempDir()
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/extra/*.conf\n"})
	inImage := filepath.Join(dir, strings.TrimPrefix(host, "/"))
	if err := os.MkdirAll(inImage, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inImage, "vhost.conf"), []byte("ErrorLog /dev/stderr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(host, filepath.Join(dir, "usr/local/apache2/conf/extra")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	t.Logf("changes %+v warnings %q", got, r.warn)
	entries, _ := os.ReadDir(host)
	for _, e := range entries {
		t.Errorf("a file was written in a directory of the host, outside the sysroot: %s", filepath.Join(host, e.Name()))
	}
}
