package observe

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The directory before the wildcard of an Include is an absolute link of the image: the files
// that the pattern names must be read, or the miss must be said.
func TestWildcardBehindAnAbsoluteDirectoryLink(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf": "Include conf/sites/*/x.conf\n",
		"usr/local/apache2/real/a/x.conf":   "ErrorLog /dev/stderr\n",
	})
	if err := os.Symlink("/usr/local/apache2/real", filepath.Join(dir, "usr/local/apache2/conf/sites")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if len(got) != 1 || !strings.Contains(readFile(t, dir, "usr/local/apache2/real/a/x.conf"), "logs/error_log") {
		t.Errorf("ErrorLog /dev/stderr behind the link was not rewritten: changes %+v warnings %q", got, r.warn)
	}
}

// A file pattern matches a directory that is an absolute link of the image: the directory is
// resolved inside the package and its files are rewritten, as for the wildcard of the directory part.
func TestPatternMatchIsAnAbsoluteDirectoryLink(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf":  "Include conf/sites/*\n",
		"usr/local/apache2/conf/sites/.keep": "",
		"usr/local/apache2/real/x.conf":      "ErrorLog /dev/stderr\n",
	})
	if err := os.Symlink("/usr/local/apache2/real", filepath.Join(dir, "usr/local/apache2/conf/sites/link")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if len(got) != 1 || !strings.Contains(readFile(t, dir, "usr/local/apache2/real/x.conf"), "logs/error_log") {
		t.Errorf("changes %+v warnings %q", got, r.warn)
	}
}

// A chain of 10 includes whose last file includes the main file again, which was read already:
// nothing is cut, so the depth warning must not be given.
func TestNoDepthWarningWhenNothingIsCut(t *testing.T) {
	files := map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/c1.conf\nErrorLog /dev/stderr\n"}
	for i := 1; i <= 10; i++ {
		next := fmt.Sprintf("conf/c%d.conf", i+1)
		if i == 10 {
			next = "conf/httpd.conf"
		}
		files[fmt.Sprintf("usr/local/apache2/conf/c%d.conf", i)] = "Include " + next + "\n"
	}
	dir := apacheSysroot(t, files)
	r := &run{once: map[string]bool{}}
	r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if hasWarn(r, "deeper than") {
		t.Errorf("depth warning while every file was read: %q", r.warn)
	}
}
