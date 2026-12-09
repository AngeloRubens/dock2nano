package observe

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// reviewSaid says whether a console target was rewritten or named in a warning.
func reviewSaid(r *run, got []ApacheLog) bool {
	return len(got) > 0 || len(r.warn) > 0
}

// TransferLog takes a target as CustomLog does: a console target there is left without a word.
func TestReviewTransferLogConsoleIsNotSilent(t *testing.T) {
	_, ch, warns := rewriteApacheLogs("f", "TransferLog /dev/stdout\n")
	if len(ch) == 0 && len(warns) == 0 {
		t.Errorf("TransferLog /dev/stdout was neither rewritten nor warned")
	}
}

// A directive continued on the next line with a backslash (apache joins the lines).
func TestReviewContinuedDirectiveIsNotSilent(t *testing.T) {
	_, ch, warns := rewriteApacheLogs("f", "ErrorLog \\\n    /proc/self/fd/2\n")
	if len(ch) == 0 && len(warns) == 0 {
		t.Errorf("a continued ErrorLog /proc/self/fd/2 was neither rewritten nor warned")
	}
}

// More files than the cap: the console target in a file past the cap is left without a word.
func TestReviewFileCapIsNotSilent(t *testing.T) {
	files := map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/extra/*.conf\n"}
	for i := 0; i < 250; i++ {
		files[fmt.Sprintf("usr/local/apache2/conf/extra/f%03d.conf", i)] = "# empty\n"
	}
	files["usr/local/apache2/conf/extra/z.conf"] = "ErrorLog /dev/stderr\n"
	dir := apacheSysroot(t, files)
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if !reviewSaid(r, got) {
		t.Errorf("the walk stopped at the cap of files and said nothing; z.conf = %q", readFile(t, dir, "usr/local/apache2/conf/extra/z.conf"))
	}
}

// Include of a directory reads its subdirectories too (apache 2.4: "all files in that directory
// and any subdirectory").
func TestReviewIncludeDirectoryReadsSubdirectories(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/extra\n", "usr/local/apache2/conf/extra/sub/vh.conf": "ErrorLog /dev/stderr\n"})
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if !reviewSaid(r, got) {
		t.Errorf("a file in a subdirectory of an included directory was not read and nothing was said")
	}
}

// ServerRoot in the main file changes where relative paths point, but the main file itself was
// found with the ServerRoot of the command line: it must still be read.
func TestReviewServerRootDirectiveDoesNotLoseTheMainFile(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf": "ServerRoot \"/srv/apache\"\nErrorLog /proc/self/fd/2\n",
	})
	if err := os.MkdirAll(filepath.Join(dir, "srv/apache"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if !reviewSaid(r, got) {
		t.Errorf("the main file with its own ServerRoot was not rewritten: %q", readFile(t, dir, "usr/local/apache2/conf/httpd.conf"))
	}
}

// The log file of the configuration is a link to the console, and the directive names the file:
// the link must be removed or the case said.
func TestReviewConsoleLinkWithAFileDirectiveIsNotSilent(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "ErrorLog logs/error_log\n"})
	logs := filepath.Join(dir, "usr/local/apache2/logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/stderr", filepath.Join(logs, "error_log")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	_, lerr := os.Lstat(filepath.Join(logs, "error_log"))
	if lerr == nil && !reviewSaid(r, got) {
		t.Errorf("logs/error_log -> /dev/stderr was kept and nothing was said")
	}
}

// A configuration file reached through an absolute link inside the image (a common layout) is
// skipped without a word when the link is refused.
func TestReviewAbsoluteLinkInsideTheImageIsNotSilent(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/extra/*.conf\n", "usr/local/apache2/conf/real/vhost.conf": "ErrorLog /dev/stderr\n"})
	if err := os.MkdirAll(filepath.Join(dir, "usr/local/apache2/conf/extra"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/local/apache2/conf/real/vhost.conf", filepath.Join(dir, "usr/local/apache2/conf/extra/vhost.conf")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if !reviewSaid(r, got) {
		t.Errorf("a file behind an absolute link of the image was skipped and nothing was said")
	}
}

// A link that leads out of the sysroot must never be written through.
func TestReviewLinkOutOfTheSysrootIsNotWritten(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "outside.conf")
	if err := os.WriteFile(secret, []byte("ErrorLog /dev/stderr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/extra/*.conf\n"})
	if err := os.MkdirAll(filepath.Join(dir, "usr/local/apache2/conf/extra"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dir, "usr/local/apache2/conf/extra/x.conf")); err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Rel(filepath.Join(dir, "usr/local/apache2/conf/extra"), secret)
	if err := os.Symlink(rel, filepath.Join(dir, "usr/local/apache2/conf/extra/y.conf")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if b, _ := os.ReadFile(secret); string(b) != "ErrorLog /dev/stderr\n" {
		t.Errorf("a file outside the sysroot was changed: %q", b)
	}
	t.Logf("warnings: %q", r.warn)
}
