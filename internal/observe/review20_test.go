package observe

import (
	"context"
	"strings"
	"testing"
)

func review20StoppedWarning(t *testing.T, logs string) string {
	t.Helper()
	s := newScene(t)
	s.d.notRunning = true
	s.d.tracedCode = 1
	s.d.logs = logs
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "stopped with status 1") {
			return w
		}
	}
	t.Fatalf("no stopped warning: %q", res.Warnings)
	return ""
}

// A message that starts with "at " and ends with a parenthesis that holds a path is one of the
// first three lines of the last KiB: the first version showed it, the digest must too.
func TestReview20AtMessageWithPathIsKept(t *testing.T) {
	cause := "at least one data directory is required (/var/lib/app is not writable)"
	w := review20StoppedWarning(t, "starting broker\n"+cause+"\nexiting\n")
	if !strings.Contains(w, cause) {
		t.Errorf("short log: the cause is lost: %q", w)
	}
	long := strings.Repeat("filler line of the log of a program\n", 40) + "\n" + cause + "\n" +
		strings.Repeat("more filler of the log of a program\n", 26)
	w = review20StoppedWarning(t, long)
	if !strings.Contains(w, cause) {
		t.Errorf("long log: the cause is lost: %q", w)
	}
}

// A Go binary built with -trimpath (the usual flag of a Docker build of Go) prints the files of
// its frames without a leading slash: they are frames all the same, and the panic line before a
// long stack must stay in the digest.
func TestReview20GoTrimpathPanicHeaderSurvives(t *testing.T) {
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
	w := review20StoppedWarning(t, logs)
	if !strings.Contains(w, "nil pointer dereference") {
		t.Errorf("the panic line is lost (log of %d bytes): %q", len(logs), w)
	}
}
