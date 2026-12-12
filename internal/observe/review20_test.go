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
