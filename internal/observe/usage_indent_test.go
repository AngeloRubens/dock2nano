package observe

import (
	"context"
	"testing"
)

// An indented "Usage:" is not the usage text of a program, also when it is on
// the first line of the output (the output used to be trimmed before the match).
func TestObserveIndentedUsageOnFirstLineIsNotUsage(t *testing.T) {
	for _, log := range []string{"   Usage: app [command]\n", "\n  Usage: app [command]\n", "\t  Usage: x\n"} {
		if printsUsage(log) {
			t.Errorf("printsUsage(%q) = true", log)
		}
	}
	if !printsUsage("Usage: app [command]\n") {
		t.Error("an unindented Usage: on the first line is a usage text")
	}
	s := newScene(t)
	s.d.notRunning = true
	s.d.logs = "   Usage: app [command]\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stoppedWarnings(res.Warnings, "printed its usage") != 0 {
		t.Errorf("an indented Usage: was recognised: %q", res.Warnings)
	}
}
