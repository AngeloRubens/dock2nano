package observe

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The directory before the wildcard of an Include is an absolute link of the image: the files
// that the pattern names must be read, or the miss must be said.
func TestReview3WildcardBehindAnAbsoluteDirectoryLink(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf": "Include conf/sites/*/x.conf\n",
		"usr/local/apache2/real/a/x.conf":   "ErrorLog /dev/stderr\n",
	})
	if err := os.Symlink("/usr/local/apache2/real", filepath.Join(dir, "usr/local/apache2/conf/sites")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if len(got) == 0 && len(r.warn) == 0 {
		t.Errorf("ErrorLog /dev/stderr behind the link was neither rewritten nor said")
	}
}

// A file pattern matches a directory that is an absolute link of the image: the directory is
// resolved inside the package and its files are rewritten, as for the wildcard of the directory part.
func TestReview3PatternMatchIsAnAbsoluteDirectoryLink(t *testing.T) {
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
func TestReview3NoDepthWarningWhenNothingIsCut(t *testing.T) {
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

// docs/limits.md and the comment of maxLogicalLine say that apache refuses a logical line longer
// than 8192 bytes. httpd 2.4 is asked: a configuration with a continued line of about 12 KiB.
func TestReview3ApacheRefusesALineLongerThanTheCap(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("no docker")
	}
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("Define LONGVALUE \\\n")
	for i := 0; i < 120; i++ {
		b.WriteString(strings.Repeat("a", 100) + "\\\n")
	}
	b.WriteString("b\n")
	if err := os.WriteFile(filepath.Join(dir, "extra.conf"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	ll := logicalLines(strings.Split(b.String(), "\n"))
	if !ll[0].TooLong {
		t.Fatalf("precondition: the line is not over the cap of the tool")
	}
	out, err := exec.Command("docker", "run", "--rm", "-v", dir+":/x:ro", "httpd:2.4-alpine", "sh", "-c",
		"cat /usr/local/apache2/conf/httpd.conf /x/extra.conf > /tmp/h.conf && httpd -t -f /tmp/h.conf").CombinedOutput()
	t.Logf("httpd -t: %v\n%s", err, out)
	if err == nil {
		t.Errorf("httpd accepts a logical line of %d bytes, over the cap of %d that is said to be the limit of apache", len(ll[0].Text), maxLogicalLine)
	}
}
