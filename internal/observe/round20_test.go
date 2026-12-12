package observe

import (
	"context"
	"strings"
	"testing"
)

// A message that starts with "at " and ends with a parenthesis that holds a path is one of the
// first three lines of the last KiB: the first version showed it, the digest must too.
func TestAtMessageWithPathIsKept(t *testing.T) {
	cause := "at least one data directory is required (/var/lib/app is not writable)"
	w := stoppedWarningOf(t, "starting broker\n"+cause+"\nexiting\n")
	if !strings.Contains(w, cause) {
		t.Errorf("short log: the cause is lost: %q", w)
	}
	long := strings.Repeat("filler line of the log of a program\n", 40) + "\n" + cause + "\n" +
		strings.Repeat("more filler of the log of a program\n", 26)
	w = stoppedWarningOf(t, long)
	if !strings.Contains(w, cause) {
		t.Errorf("long log: the cause is lost: %q", w)
	}
}

// A Go binary built with -trimpath (the usual flag of a Docker build of Go) prints the files of
// its frames without a leading slash: they are frames all the same, and the panic line before a
// long stack must stay in the digest.
func TestGoTrimpathPanicHeaderSurvives(t *testing.T) {
	logs := "2026/12/12 10:00:00 starting api v1.4.2\n" +
		"panic: runtime error: invalid memory address or nil pointer dereference\n" +
		"[signal SIGSEGV: segmentation violation code=0x1 addr=0x18 pc=0x8c4a1f]\n\n" +
		"goroutine 1 [running]:\n"
	frames := []string{"database/sql.(*DB).conn(0x0, {0xb2c5e8, 0xc000124000}, 0x1)\n\tdatabase/sql/sql.go:1309 +0x5f",
		"database/sql.(*DB).PingContext.func1(0x5?)\n\tdatabase/sql/sql.go:874 +0x2f",
		"database/sql.(*DB).retry(0xc0001a5d40?, 0xc0001a5d38)\n\tdatabase/sql/sql.go:1538 +0x42",
		"database/sql.(*DB).PingContext(0x0, {0xb2c5e8, 0xc000124000})\n\tdatabase/sql/sql.go:873 +0x6e",
		"github.com/example/api/internal/store.(*Store).Ping(...)\n\tgithub.com/example/api/internal/store/store.go:42",
		"github.com/example/api/cmd.serve(0xc0001b6000, {0xc00012e1a0, 0x0, 0x0})\n\tgithub.com/example/api/cmd/serve.go:31 +0x85",
		"github.com/spf13/cobra.(*Command).execute(0xc0001b6000, {0xc00012e180, 0x0, 0x0})\n\tgithub.com/spf13/cobra@v1.8.0/command.go:987 +0xab1",
		"github.com/spf13/cobra.(*Command).ExecuteC(0x1234560)\n\tgithub.com/spf13/cobra@v1.8.0/command.go:1115 +0x3ff",
		"github.com/spf13/cobra.(*Command).Execute(...)\n\tgithub.com/spf13/cobra@v1.8.0/command.go:1039",
		"github.com/example/api/cmd.Execute()\n\tgithub.com/example/api/cmd/root.go:20 +0x25"}
	for i := 0; i < 2; i++ {
		for _, f := range frames {
			logs += f + "\n"
		}
	}
	logs += "main.main()\n\tgithub.com/example/api/main.go:8 +0x17\n"
	w := stoppedWarningOf(t, logs)
	if !strings.Contains(w, "nil pointer dereference") {
		t.Errorf("the panic line is lost (log of %d bytes): %q", len(logs), w)
	}
}

// The header of a goroutine of a recent Go can hold gp, m and mp before the state.
func TestGoroutineHeaderWithGpAndMp(t *testing.T) {
	for _, h := range []string{
		"goroutine 1 [running]:",
		"goroutine 18 [chan receive, 3 minutes]:",
		"goroutine 1 gp=0xc000002380 m=0 mp=0x1e8a0a0 [running]:",
	} {
		if !goroutineHeader.MatchString(h) {
			t.Errorf("%q is a header", h)
		}
	}
	lines := []string{"goroutine 1 gp=0xc000002380 m=0 mp=0x1e8a0a0 [running]:", "main.main()", "\tmain.go:8 +0x17"}
	mask := frameMask(lines)
	if mask[0] || !mask[1] || !mask[2] {
		t.Errorf("mask = %v", mask)
	}
}

// A message is not a frame because a path is in its parenthesis: a frame of Node has a line and a
// column in it.
func TestStackFrameLineNeedsLineAndColumn(t *testing.T) {
	for _, l := range []string{
		"at least one data directory is required (/var/lib/app is not writable)",
		"at startup (file:///etc/app.conf) the section is missing",
		"at the end (node:internal) of the file",
	} {
		if stackFrameLine.MatchString(l) {
			t.Errorf("%q is not a frame", l)
		}
	}
	for _, l := range []string{
		"at Module._compile (node:internal/modules/cjs/loader:1256:14)",
		"at file:///app/x.mjs:3:9",
		"at Object.<anonymous> (file:///app/x.mjs:3:9)",
		"at Array.map (<anonymous>)",
	} {
		if !stackFrameLine.MatchString(l) {
			t.Errorf("%q is a frame", l)
		}
	}
}

// Whatever frameMask takes for a frame, the first three lines of the last KiB of the log (the lines
// of the first version of the digest) are in the digest as they are.
func TestDigestKeepsTheFirstThreeLinesVerbatim(t *testing.T) {
	frames := func(n int) string {
		return strings.Repeat("\tat com.example.Service.run(Service.java:42)\n", n)
	}
	goFrames := func(n int) string {
		return "goroutine 1 [running]:\n" + strings.Repeat("main.f(0x1)\n\t/src/main.go:8 +0x17\n", n)
	}
	logs := map[string]string{
		"message-like":     "starting broker\nat least one data directory is required (/var/lib/app is not writable)\nexiting\n",
		"message-node":     "booting\nat startup (/etc/app.conf:3:1) the section is missing\nat the end (file:///x) nothing\nexiting\n",
		"frames-first":     "boom\n" + frames(40) + "last\n",
		"go-in-head":       "panic: boom\n\n" + goFrames(30) + "exit status 2\n",
		"more-in-head":     strings.Repeat("filler line of a log\n", 80) + "\tat a.B.c(B.java:1)\n\tat a.B.d(B.java:2)\n\t... 5 more\n" + "tail one\ntail two\n",
		"message-long":     strings.Repeat("filler line of a log\n", 80) + "x\nat least 2 CPUs are required (found 1)\nfrom the start (/opt/app)\nexit\nbye\n",
		"ruby-in-head":     "boot\n/app/boot.rb:3:in `require': cannot load such file (LoadError)\n" + strings.Repeat("\tfrom /gems/x.rb:1:in `m'\n", 40),
		"short":            "one\ntwo\n",
		"only-frames":      frames(5),
		"trimpath-go-head": "panic: x\n\n" + "goroutine 1 gp=0xc000002380 m=0 mp=0x1e8a0a0 [running]:\n" + strings.Repeat("main.f(0x1)\n\tmain.go:8 +0x17\n", 40),
	}
	for name, log := range logs {
		// the lines of the first version: the first three lines of the last KiB
		tail := strings.TrimSpace(log)
		if len(tail) > stoppedLogBytes {
			tail = tail[len(tail)-stoppedLogBytes:]
			if i := strings.Index(tail, "\n"); i >= 0 && i < len(tail)-1 {
				tail = tail[i+1:]
			}
		}
		var want []string
		for _, l := range strings.Split(tail, "\n") {
			if l = strings.TrimSpace(l); l != "" && len(want) < 3 {
				want = append(want, l)
			}
		}
		d := LogDigest(log)
		for _, l := range want {
			if !strings.Contains(d, l) {
				t.Errorf("%s: the line %q of the head is not in the digest %q", name, l, d)
			}
		}
		if len(d) > digestBytes {
			t.Errorf("%s: digest of %d bytes", name, len(d))
		}
	}
}

// A port that was seen listening and is not in EXPOSE is named, without advice to raise the time.
func TestPortNotInExposeCutShortHasNoAdvice(t *testing.T) {
	s := newScene(t)
	s.o.Probe = blockingProber{clock: s.clock}
	s.o.Seconds = 1
	// 0x1F90 is 8080: listening, the image names no port
	s.d.exec["cat /proc/net/tcp"] = tcpHeader + "   0: 00000000:1F90 00000000:0000 0A 00000000:00000000\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "port 8080 was not asked for /") {
			if strings.Contains(w, "--seconds") {
				t.Errorf("advice for a port that is not in EXPOSE: %q", w)
			}
			return
		}
	}
	t.Errorf("port 8080 is in no warning: %q", res.Warnings)
}
