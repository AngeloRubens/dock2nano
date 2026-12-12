package observe

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func stoppedResultOf(t *testing.T, logs string) *Result {
	t.Helper()
	s := newScene(t)
	s.d.notRunning = true
	s.d.tracedCode = 1
	s.d.logs = logs
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func stoppedWarningOf(t *testing.T, logs string) string {
	t.Helper()
	res := stoppedResultOf(t, logs)
	for _, w := range res.Warnings {
		if strings.Contains(w, "stopped with status 1") {
			return w
		}
	}
	t.Fatalf("no stopped warning: %q", res.Warnings)
	return ""
}

// A message line that starts with "at " and holds " (" is not a frame: it is not removed from the log.
func TestAtMessageWithParenthesisIsKept(t *testing.T) {
	w := stoppedWarningOf(t, "starting broker\nat least 2 CPUs are required (found 1)\nexiting\n")
	if !strings.Contains(w, "at least 2 CPUs") {
		t.Errorf("the cause is lost: %q", w)
	}
	for _, l := range []string{
		"at least 2 CPUs are required (found 1)",
		"at startup: config missing",
		"at 12: unexpected token (line 3)",
		"at the end (of the file) the section is missing",
		"at connect (the host is down)",
	} {
		if stackFrameLine.MatchString(l) {
			t.Errorf("%q is not a frame", l)
		}
	}
	// the same message in a log long enough for the frames of the first part to be removed: it is
	// still in the log that is kept
	for _, after := range []int{30, 20} {
		long := strings.Repeat("filler line of the log of a program\n", 40) +
			"at least 2 CPUs are required (found 1)\n" + strings.Repeat("more filler of the log of a program\n", after)
		if res := stoppedResultOf(t, long); !strings.Contains(res.StoppedLog, "at least 2 CPUs") {
			t.Errorf("the message is removed from the kept log of %d bytes: %q", len(long), res.StoppedLog)
		}
	}
}

// Go and runc write "no such file or directory" in lower case; a 4 line log of an entrypoint loses it.
func TestLowercaseNoSuchFileIsKept(t *testing.T) {
	w := stoppedWarningOf(t, "entrypoint: starting app\nopen /etc/app/tls/key.pem: no such file or directory\nentrypoint: app exited with code 1\nentrypoint: cleaning up\n")
	if !strings.Contains(w, "no such file or directory") {
		t.Errorf("the cause is lost: %q", w)
	}
}

// The lower case texts of the errors of Go and of the shell are causes.
func TestLowercaseCausesAreCauseLines(t *testing.T) {
	for _, l := range []string{
		"open /etc/app/tls/key.pem: no such file or directory",
		"dial tcp 10.0.0.5:5432: connect: connection refused",
		"lookup db on 127.0.0.11:53: no such host",
		"listen tcp :8080: bind: address already in use",
		"fork/exec /app/run: exec format error",
		"unable to open the database",
		"could not resolve the host",
		"can't open file 'main.py'",
		"command not found",
	} {
		if !causeLine.MatchString(l) {
			t.Errorf("%q is a cause", l)
		}
	}
}

// A logged metric whose second word is a word is not a usage text.
func TestLoggedMetricWithUsedAndMaxIsNotAUsageText(t *testing.T) {
	for _, log := range []string{
		"2026-12-12 10:00:01 INFO [MemoryMonitor] Usage: used 312MB, max 512MB\n",
		"2026-12-12 10:00:01 INFO [cache] Usage: entries 1200, size 45 MB\n",
	} {
		if printsUsage(log) {
			t.Errorf("printsUsage(%q) = true", log)
		}
	}
}

// A Go panic with a stack of 11 frames: the panic line is more than 1 KiB before the end.
func TestGoPanicHeaderSurvives(t *testing.T) {
	w := stoppedWarningOf(t, goPanicLog())
	if !strings.Contains(w, "nil pointer dereference") {
		t.Errorf("the panic line is lost: %q", w)
	}
	// the first three lines of the last KiB are shown as they are, whatever they are; a frame that
	// is not one of them is not
	if strings.Contains(w, "command.go:987") {
		t.Errorf("a frame is shown: %q", w)
	}
}

func goPanicLog() string {
	logs := "2026/12/12 10:00:00 starting api v1.4.2\n" +
		"panic: runtime error: invalid memory address or nil pointer dereference\n" +
		"[signal SIGSEGV: segmentation violation code=0x1 addr=0x18 pc=0x8c4a1f]\n\n" +
		"goroutine 1 [running]:\n"
	for _, f := range []string{"database/sql.(*DB).conn(0x0, {0xb2c5e8, 0xc000124000}, 0x1)\n\t/usr/local/go/src/database/sql/sql.go:1309 +0x5f",
		"database/sql.(*DB).PingContext.func1(0x5?)\n\t/usr/local/go/src/database/sql/sql.go:874 +0x2f",
		"database/sql.(*DB).retry(0xc0001a5d40?, 0xc0001a5d38)\n\t/usr/local/go/src/database/sql/sql.go:1538 +0x42",
		"database/sql.(*DB).PingContext(0x0, {0xb2c5e8, 0xc000124000})\n\t/usr/local/go/src/database/sql/sql.go:873 +0x6e",
		"github.com/example/api/internal/store.(*Store).Ping(...)\n\t/src/internal/store/store.go:42",
		"github.com/example/api/cmd.serve(0xc0001b6000, {0xc00012e1a0, 0x0, 0x0})\n\t/src/cmd/serve.go:31 +0x85",
		"github.com/spf13/cobra.(*Command).execute(0xc0001b6000, {0xc00012e180, 0x0, 0x0})\n\t/go/pkg/mod/github.com/spf13/cobra@v1.8.0/command.go:987 +0xab1",
		"github.com/spf13/cobra.(*Command).ExecuteC(0x1234560)\n\t/go/pkg/mod/github.com/spf13/cobra@v1.8.0/command.go:1115 +0x3ff",
		"github.com/spf13/cobra.(*Command).Execute(...)\n\t/go/pkg/mod/github.com/spf13/cobra@v1.8.0/command.go:1039",
		"github.com/example/api/cmd.Execute()\n\t/src/cmd/root.go:20 +0x25",
		"main.main()\n\t/src/main.go:8 +0x17"} {
		logs += f + "\n"
	}
	return logs
}

// A Ruby backtrace of 30 lines: the header of the exception survives.
func TestRubyBacktraceHeaderSurvives(t *testing.T) {
	logs := "booting rails\n/app/config/boot.rb:3:in `require': cannot load such file -- bundler/setup (LoadError)\n"
	for i := 0; i < 30; i++ {
		logs += fmt.Sprintf("\tfrom /usr/local/bundle/gems/railties-7.1.0/lib/rails/commands/server.rb:%d:in `block in run'\n", 10+i)
	}
	w := stoppedWarningOf(t, logs)
	if !strings.Contains(w, "cannot load such file") {
		t.Errorf("the header is lost: %q", w)
	}
}

// The frames of Node without a dot, a colon or a parenthesis after the first word are frames too.
func TestNodeAnonymousFrame(t *testing.T) {
	for _, l := range []string{
		"at <anonymous>",
		"at /app/index.js:3:9",
		"at node:internal/main/run_main_module:23:47",
		"at Array.map (<anonymous>)",
		"at Module._compile (node:internal/modules/cjs/loader:1256:14)",
		"at java.base/jdk.internal.reflect.NativeMethodAccessorImpl.invoke0(Native Method)",
		"at org.apache.Foo.run(Foo.java:10) ~[foo.jar:1.0]",
		`from /app/x.rb:12:in ` + "`m'",
	} {
		if !stackFrameLine.MatchString(l) {
			t.Errorf("%q is a frame", l)
		}
	}
}

// The digest stays within its size: each "Description:" adds a cause line, only the last one counts.
func TestDigestOfManyDescriptionsStaysWithinTheCap(t *testing.T) {
	log := "start\n" + strings.Repeat("Description:\nx\n", 140) + "end\nbye\n"
	log = log[len(log)-stoppedKeptBytes:]
	if d := LogDigest(log); len(d) > digestBytes {
		t.Errorf("digest of %d bytes", len(d))
	}
	// a log of 2 KiB as the kept log holds it, long lines: still within the size
	long := strings.Repeat("e", 300)
	var b strings.Builder
	for i := 0; i < 5; i++ {
		fmt.Fprintf(&b, "Error %d %s\n", i, long)
	}
	if d := LogDigest(strings.Repeat("filler of the head\n", 50) + b.String() + strings.Repeat("x", 500) + "\n" + strings.Repeat("y", 500) + "\n"); len(d) > digestBytes {
		t.Errorf("digest of %d bytes", len(d))
	}
}

// The first three lines of the last KiB of the log are always in the digest, as in the first version,
// whatever words they are written with; only unambiguous frames are not shown.
func TestDigestShowsTheFirstThreeLinesOfTheLastKiB(t *testing.T) {
	log := "one\ntwo odd words here\nthree\nfour\nfive\nsix\nseven\n"
	d := LogDigest(log)
	for _, w := range []string{"one", "two odd words here", "three", "six", "seven"} {
		if !strings.Contains(d, w) {
			t.Errorf("digest %q lacks %q", d, w)
		}
	}
	// a log of more than 1 KiB whose last KiB starts, after the line that the cut falls in, with
	// three lines that name nothing: they are the lines of the first version
	log = "begin\n" + strings.Repeat("x", 1200) + "\nquiet one\nquiet two\nquiet three\nlast but one\nlast\n"
	d = LogDigest(log)
	for _, w := range []string{"quiet one", "quiet two", "quiet three", "last but one", "last"} {
		if !strings.Contains(d, w) {
			t.Errorf("digest %q lacks %q", d, w)
		}
	}
}

// A port that the observation had no time to ask, when no port answered, is named by the warnings.
func TestPortCutShortIsNotSilent(t *testing.T) {
	s := newScene(t)
	s.o.Probe = blockingProber{clock: s.clock}
	s.o.Seconds = 1
	s.d.cfg.ExposedPorts = []string{"8080/tcp"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// the port is in the result and in no warning: the report of gen says it, once
	equal(t, "not asked ports", res.NotAskedPorts, []int{8080})
	for _, w := range res.Warnings {
		if strings.Contains(w, "not asked") {
			t.Errorf("a warning says what the report says: %q", w)
		}
	}
}

// The last KiB of the kept log is the end of the output as it is, frames included: the digest shows
// the first three lines of it, and the frames before it are removed so that the header stays.
func TestStoppedLogKeepsTheLastKiBAsItIs(t *testing.T) {
	var b strings.Builder
	b.WriteString("Starting app\nException in thread \"main\" java.lang.RuntimeException: missing DB_URL\n")
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "at org.springframework.beans.factory.support.AbstractBeanFactory.doGetBean(AbstractBeanFactory.java:%d)\n", 300+i)
	}
	logs := strings.TrimSpace(b.String())
	res := stoppedResultOf(t, logs)
	if len(res.StoppedLog) < stoppedLogBytes || !strings.HasSuffix(res.StoppedLog, logs[len(logs)-stoppedLogBytes:]) {
		t.Errorf("the last KiB of the kept log is not the end of the output: %q", res.StoppedLog)
	}
	if len(res.StoppedLog) < stoppedLogBytes {
		t.Fatalf("kept log of %d bytes: %q", len(res.StoppedLog), res.StoppedLog)
	}
	if !strings.Contains(res.StoppedLog, "missing DB_URL") || len(res.StoppedLog) > 2048 {
		t.Errorf("kept log of %d bytes: %q", len(res.StoppedLog), res.StoppedLog)
	}
	// the line that the cut falls in is whole, so one frame may be before the last KiB
	if strings.Count(res.StoppedLog[:len(res.StoppedLog)-stoppedLogBytes], "AbstractBeanFactory") > 1 {
		t.Errorf("frames before the last KiB are kept: %q", res.StoppedLog)
	}
}
