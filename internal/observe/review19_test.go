package observe

import (
	"context"
	"strings"
	"testing"
)

func review19StoppedWarning(t *testing.T, logs string) string {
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

// A message line that starts with "at " and holds " (" is not a frame: it is removed from the log.
func TestReview19AtMessageWithParenthesisIsKept(t *testing.T) {
	w := review19StoppedWarning(t, "starting broker\nat least 2 CPUs are required (found 1)\nexiting\n")
	if !strings.Contains(w, "at least 2 CPUs") {
		t.Errorf("the cause is lost: %q", w)
	}
}

// Go and runc write "no such file or directory" in lower case; a 4 line log of an entrypoint loses it.
func TestReview19LowercaseNoSuchFileIsKept(t *testing.T) {
	w := review19StoppedWarning(t, "entrypoint: starting app\nopen /etc/app/tls/key.pem: no such file or directory\nentrypoint: app exited with code 1\nentrypoint: cleaning up\n")
	if !strings.Contains(w, "no such file or directory") {
		t.Errorf("the cause is lost: %q", w)
	}
}

// A logged metric whose second word is a word is taken for a usage text.
func TestReview19LoggedMetricIsNotAUsageText(t *testing.T) {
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
func TestReview19GoPanicHeaderSurvives(t *testing.T) {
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
	w := review19StoppedWarning(t, logs)
	if !strings.Contains(w, "nil pointer dereference") {
		t.Errorf("the panic line is lost: %q", w)
	}
}
