package observe

import (
	"context"
	"strings"
	"testing"
)

// A JVM that stops on an exception: the reason is the header of the exception, and the last two
// lines of the log are frames of the stack. The first three lines named the reason.
func TestReview17StoppedLogKeepsTheExceptionHeader(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.tracedCode = 1
	s.d.logs = "Starting app\n" +
		"Exception in thread \"main\" java.lang.RuntimeException: missing DB_URL\n" +
		"\tat com.example.Config.load(Config.java:10)\n" +
		"\tat com.example.Main.main(Main.java:5)\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "stopped with status 1") && strings.Contains(w, "missing DB_URL") {
			found = true
		}
	}
	if !found {
		t.Errorf("the reason of the stop is not in the warnings: %q", res.Warnings)
	}
}

// A metric behind the tag of a logger is not a usage text.
func TestReview17LoggedMetricIsNotAUsageText(t *testing.T) {
	for _, log := range []string{
		"2026-12-12 10:00:01 WARN [DiskMonitor] Usage: 91% of /data\n",
		"2026-12-12 10:00:01 INFO [jvm] Usage: heap 312 MB of 512 MB\n",
	} {
		if printsUsage(log) {
			t.Errorf("printsUsage(%q) = true", log)
		}
	}
}
