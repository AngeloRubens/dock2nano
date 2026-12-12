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
func TestIncludeDirectoryWithLinksToItselfEnds(t *testing.T) {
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
func TestLongContinuationIsLinear(t *testing.T) {
	text := strings.Repeat("a\\\n", 1300000) + "ErrorLog /dev/stderr\n"
	if len(text) > maxApacheConf {
		t.Fatalf("precondition: %d bytes is over the cap", len(text))
	}
	within(t, 30*time.Second, func() { rewriteApacheLogs("f", text) })
}

// apache joins a line that ends with one backslash, not with two ("match [^\\]\\[\r]\n only" in
// ap_cfg_getline of server/util.c): a line that ends with an escaped backslash does not swallow
// the next directive, which here names the console and must be rewritten or said.
func TestDoubleBackslashIsNotAContinuation(t *testing.T) {
	_, ch, warns := rewriteApacheLogs("f", "Define DIR C:\\\\\nErrorLog /proc/self/fd/2\n")
	if len(ch) == 0 && len(warns) == 0 {
		t.Errorf("ErrorLog /proc/self/fd/2 after a line ending with \\\\ was neither rewritten nor said")
	}
}

// apache 2.4 reads a configuration line of about 12 KiB, and much more (httpd -t on httpd:2.4-alpine
// accepts it): the tool joins it as one line and rewrites the directive that follows its own.
func TestLongContinuedLineIsJoinedAsOne(t *testing.T) {
	text := "Define V \\\n" + strings.Repeat(strings.Repeat("a", 100)+"\\\n", 130) + "b\nErrorLog /dev/stderr\n"
	ll := logicalLines(strings.Split(text, "\n"))
	if len(ll) < 2 || ll[0].Last != 132 || len(ll[0].Text) < 12000 {
		t.Fatalf("the long line was not joined: %d lines, first %d..%d, %d bytes", len(ll), ll[0].First, ll[0].Last, len(ll[0].Text))
	}
	_, ch, warns := rewriteApacheLogs("f", text)
	if len(ch) != 1 || len(warns) != 0 {
		t.Errorf("changes %+v warnings %q", ch, warns)
	}
}

func TestTripleBackslashIsNotAContinuationEither(t *testing.T) {
	_, ch, _ := rewriteApacheLogs("f", "Define X a\\\\\\\nErrorLog /dev/stderr\n")
	if len(ch) != 1 {
		t.Errorf("the ErrorLog after a line with three backslashes was not read as its own line: %+v", ch)
	}
}

func TestWildcardInTheDirectoryPartIsResolved(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf": "Include conf/*/x.conf\n",
		"usr/local/apache2/conf/a/x.conf":   "ErrorLog /dev/stderr\n",
		"usr/local/apache2/conf/b/x.conf":   "CustomLog /dev/stdout combined\n",
	})
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if len(got) != 2 {
		t.Errorf("changes %+v warnings %q", got, r.warn)
	}
}

func TestBadIncludePatternIsSaid(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Include conf/[\n"})
	r := &run{once: map[string]bool{}}
	r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if !hasWarn(r, "is not valid") {
		t.Errorf("warnings %q", r.warn)
	}
}

// The Include of an absolute path of the host does not read or change the host file: the path is
// looked for inside the package, where it is not.
func TestRewriteHttpdLogsDoesNotFollowALinkOutOfTheSysroot(t *testing.T) {
	outside := t.TempDir()
	secret := filepath.Join(outside, "outside.conf")
	if err := os.WriteFile(secret, []byte("ErrorLog /dev/stderr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret2 := filepath.Join(outside, "outside2.conf")
	if err := os.WriteFile(secret2, []byte("ErrorLog /dev/stderr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := apacheSysroot(t, map[string]string{"usr/local/apache2/conf/httpd.conf": "Include " + secret + "\nInclude conf/extra/*.conf\n"})
	if err := os.MkdirAll(filepath.Join(dir, "usr/local/apache2/conf/extra"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret2, filepath.Join(dir, "usr/local/apache2/conf/extra/link.conf")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	if got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil); got != nil {
		t.Errorf("changes = %+v", got)
	}
	for _, f := range []string{secret, secret2} {
		if b, _ := os.ReadFile(f); string(b) != "ErrorLog /dev/stderr\n" {
			t.Errorf("a file outside the sysroot was changed: %q", b)
		}
	}
	if !hasWarn(r, "not in the package") {
		t.Errorf("the link to the host file was not said: %q", r.warn)
	}
}

// A wildcard in the directory part of an Include that matches a directory which is an absolute
// link of the image: the directory is resolved inside the package and its files are read.
func TestWildcardDirectoryThatIsAnAbsoluteLinkIsResolved(t *testing.T) {
	dir := apacheSysroot(t, map[string]string{
		"usr/local/apache2/conf/httpd.conf": "Include conf/*/x.conf\n",
		"usr/local/apache2/real/x.conf":     "ErrorLog /dev/stderr\n",
	})
	if err := os.Symlink("/usr/local/apache2/real", filepath.Join(dir, "usr/local/apache2/conf/link")); err != nil {
		t.Fatal(err)
	}
	r := &run{once: map[string]bool{}}
	got := r.rewriteHttpdLogs(dir, "/usr/local/apache2/bin/httpd", nil)
	if len(got) != 1 || !strings.Contains(readFile(t, dir, "usr/local/apache2/real/x.conf"), "logs/error_log") {
		t.Errorf("changes %+v warnings %q", got, r.warn)
	}
}
