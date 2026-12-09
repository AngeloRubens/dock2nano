package observe

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// said says whether a console target was rewritten or named in a warning.
func said(r *run, got []ApacheLog) bool {
	return len(got) > 0 || len(r.warn) > 0
}

// TransferLog takes a target as CustomLog does: a console target there is left without a word.
func TestTransferLogConsoleIsNotSilent(t *testing.T) {
	_, ch, warns := rewriteApacheLogs("f", "TransferLog /dev/stdout\n")
	if len(ch) == 0 && len(warns) == 0 {
		t.Errorf("TransferLog /dev/stdout was neither rewritten nor warned")
	}
}

// A directive continued on the next line with a backslash (apache joins the lines).
func TestContinuedDirectiveIsNotSilent(t *testing.T) {
	_, ch, warns := rewriteApacheLogs("f", "ErrorLog \\\n    /proc/self/fd/2\n")
	if len(ch) == 0 && len(warns) == 0 {
		t.Errorf("a continued ErrorLog /proc/self/fd/2 was neither rewritten nor warned")
	}
}

// More files than the cap: the console target in a file past the cap is left without a word.
func TestFileCapIsNotSilent(t *testing.T) {
	files := map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/extra/*.conf\n"}
	for i := 0; i < 250; i++ {
		files[fmt.Sprintf("usr/local/apache2/conf/extra/f%03d.conf", i)] = "# empty\n"
	}
	files["usr/local/apache2/conf/extra/z.conf"] = "ErrorLog /dev/stderr\n"
	dir := apacheSysroot(t, files)
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if !said(r, got) {
		t.Errorf("the walk stopped at the cap of files and said nothing; z.conf = %q", readFile(t, dir, "usr/local/apache2/conf/extra/z.conf"))
	}
}

// Include of a directory reads its subdirectories too (apache 2.4: "all files in that directory
// and any subdirectory").
func TestIncludeDirectoryReadsSubdirectories(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/extra\n", "usr/local/apache2/conf/extra/sub/vh.conf": "ErrorLog /dev/stderr\n"})
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if !said(r, got) {
		t.Errorf("a file in a subdirectory of an included directory was not read and nothing was said")
	}
}

// ServerRoot in the main file changes where relative paths point, but the main file itself was
// found with the ServerRoot of the command line: it must still be read.
func TestServerRootDirectiveDoesNotLoseTheMainFile(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf": "ServerRoot \"/srv/apache\"\nErrorLog /proc/self/fd/2\n",
	})
	if err := os.MkdirAll(filepath.Join(dir, "srv/apache"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if !said(r, got) {
		t.Errorf("the main file with its own ServerRoot was not rewritten: %q", readFile(t, dir, "usr/local/apache2/conf/httpd.conf"))
	}
}

// The log file of the configuration is a link to the console, and the directive names the file:
// the link must be removed or the case said.
func TestConsoleLinkWithAFileDirectiveIsNotSilent(t *testing.T) {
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
	if lerr == nil && !said(r, got) {
		t.Errorf("logs/error_log -> /dev/stderr was kept and nothing was said")
	}
}

// A configuration file reached through an absolute link inside the image (a common layout) is
// skipped without a word when the link is refused.
func TestAbsoluteLinkInsideTheImageIsNotSilent(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/extra/*.conf\n", "usr/local/apache2/conf/real/vhost.conf": "ErrorLog /dev/stderr\n"})
	if err := os.MkdirAll(filepath.Join(dir, "usr/local/apache2/conf/extra"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/local/apache2/conf/real/vhost.conf", filepath.Join(dir, "usr/local/apache2/conf/extra/vhost.conf")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if !said(r, got) {
		t.Errorf("a file behind an absolute link of the image was skipped and nothing was said")
	}
}

// A link that leads out of the sysroot must never be written through.
func TestLinkOutOfTheSysrootIsNotWritten(t *testing.T) {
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

func hasWarn(r *run, sub string) bool {
	for _, w := range r.warn {
		if strings.Contains(w, sub) {
			return true
		}
	}
	return false
}

func TestRewriteTransferLogAndGlobalLog(t *testing.T) {
	out, ch, _ := rewriteApacheLogs("f", "TransferLog /dev/stdout\nGlobalLog /proc/self/fd/1 combined\nErrorLog logs/real.log\n")
	want := "TransferLog \"logs/access_log\"\nGlobalLog \"logs/access_log\" combined\nErrorLog logs/real.log\n"
	if out != want || len(ch) != 2 {
		t.Errorf("out %q changes %+v", out, ch)
	}
}

func TestContinuedDirectiveIsRewrittenAsOneLine(t *testing.T) {
	out, ch, _ := rewriteApacheLogs("f", "Listen 80\nErrorLog \\\n    /proc/self/fd/2\nCustomLog /dev/stdout \\\n  combined\nListen 81\n")
	want := "Listen 80\nErrorLog     \"logs/error_log\"\nCustomLog \"logs/access_log\" combined\nListen 81\n"
	if len(ch) != 2 || out != want {
		t.Errorf("out %q changes %+v", out, ch)
	}
	// a pipe on a continued line is named with the number of its first line
	_, _, warns := rewriteApacheLogs("f", "Listen 80\nCustomLog \\\n  \"|/bin/x\" combined\n")
	if len(warns) != 1 || !strings.Contains(warns[0], "line 2") {
		t.Errorf("warns %q", warns)
	}
}

func TestIncludeDirectoryReadsSubdirectoriesInOrder(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf":     "Include conf/extra\n",
		"usr/local/apache2/conf/extra/b.conf":   "ErrorLog /dev/stderr\n",
		"usr/local/apache2/conf/extra/a/c.conf": "CustomLog /dev/stdout combined\n",
	})
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if len(got) != 2 || got[0].Directive != "CustomLog" || got[1].Directive != "ErrorLog" {
		t.Errorf("changes %+v", got)
	}
}

func TestCapsAreSaidOncePerCause(t *testing.T) {
	files := map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/extra/*.conf\nInclude conf/deep0.conf\nInclude conf/big.conf\nInclude conf/dir.conf\n"}
	for i := 0; i < 250; i++ {
		files[fmt.Sprintf("usr/local/apache2/conf/extra/f%03d.conf", i)] = "# empty\n"
	}
	for i := 0; i < 13; i++ {
		files[fmt.Sprintf("usr/local/apache2/conf/deep%d.conf", i)] = fmt.Sprintf("Include conf/deep%d.conf\n", i+1)
	}
	files["usr/local/apache2/conf/big.conf"] = "#" + strings.Repeat("x", maxApacheConf) + "\n"
	dir := apacheSysroot(t, files)
	if err := os.MkdirAll(filepath.Join(dir, "usr/local/apache2/conf/dir.conf"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/null", filepath.Join(dir, "usr/local/apache2/conf/dev.conf")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	for _, sub := range []string{"more than 200 configuration files", "deeper than 10", "over 4 MiB", "is not a regular file"} {
		n := 0
		for _, w := range r.warn {
			if strings.Contains(w, sub) {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%q said %d times, want 1; warnings %q", sub, n, r.warn)
		}
	}
}

func TestMissingMainFileAndBrokenLinkAreSaid(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/other.conf": "# x\n"})
	r := &run{once: map[string]bool{}}
	r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if !hasWarn(r, "not in the package") {
		t.Errorf("a missing main file was not said: %q", r.warn)
	}
}

// The link of the logs directory to the console is removed with no log directive rewritten at all.
func TestConsoleLinksRemovedWithoutAnyDirective(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Listen 80\n"})
	logs := filepath.Join(dir, "usr/local/apache2/logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/stdout", filepath.Join(logs, "access_log")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if _, err := os.Lstat(filepath.Join(logs, "access_log")); err == nil {
		t.Errorf("the link to /dev/stdout was kept")
	}
	if len(got) != 1 || got[0].Directive != "link" || got[0].Old != "/dev/stdout" {
		t.Errorf("the removal was not reported: %+v", got)
	}
}

func TestMainFileWithAServerRootIsRewrittenAndRelativePathsFollowIt(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf": "ServerRoot \"/srv/apache\"\nInclude conf/x.conf\n",
		"srv/apache/conf/x.conf":            "ErrorLog /dev/stderr\n",
	})
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if len(got) != 1 || !strings.Contains(readFile(t, dir, "srv/apache/conf/x.conf"), "logs/error_log") {
		t.Errorf("changes %+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "srv/apache/logs")); err != nil {
		t.Errorf("logs of the new ServerRoot: %v", err)
	}
}

// A file link and a directory link, absolute and relative, that lead out of the package: nothing
// outside is read or written.
func TestLinksOutOfTheSysrootAreNeverFollowed(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "outside.conf")
	if err := os.WriteFile(secret, []byte("ErrorLog /dev/stderr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/f/*.conf\nInclude conf/d/*.conf\nInclude conf/rd/*.conf\n"})
	conf := filepath.Join(dir, "usr/local/apache2/conf")
	for _, d := range []string{"f"} {
		if err := os.MkdirAll(filepath.Join(conf, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	rel, _ := filepath.Rel(filepath.Join(conf, "f"), secret)
	for name, target := range map[string]string{"f/abs.conf": secret, "f/rel.conf": rel} {
		if err := os.Symlink(target, filepath.Join(conf, name)); err != nil {
			t.Fatal(err)
		}
	}
	relDir, _ := filepath.Rel(conf, outside)
	if err := os.Symlink(outside, filepath.Join(conf, "d")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(relDir, filepath.Join(conf, "rd")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if b, _ := os.ReadFile(secret); string(b) != "ErrorLog /dev/stderr\n" {
		t.Errorf("a file outside the sysroot was changed: %q", b)
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 1 {
		t.Errorf("a file was made outside the sysroot: %v", entries)
	}
}

// A relative link inside the package is followed and the file it leads to is the one rewritten.
func TestRelativeLinkInsideThePackageIsFollowed(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf":   "Include conf/extra/*.conf\n",
		"usr/local/apache2/conf/real/vh.conf": "ErrorLog /dev/stderr\n",
	})
	if err := os.MkdirAll(filepath.Join(dir, "usr/local/apache2/conf/extra"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../real/vh.conf", filepath.Join(dir, "usr/local/apache2/conf/extra/vh.conf")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if len(got) != 1 || !strings.Contains(readFile(t, dir, "usr/local/apache2/conf/real/vh.conf"), "logs/error_log") {
		t.Errorf("changes %+v", got)
	}
}
