package docker

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const plainFailure = `#1 [internal] load build definition from Dockerfile
#1 DONE 0.0s

#13 [builder 4/4] RUN ./gradlew nativeCompile --no-daemon
#13 0.087 xargs is not available
#13 ERROR: process "/bin/sh -c ./gradlew nativeCompile --no-daemon" did not complete successfully: exit code: 1
------
 > [builder 4/4] RUN ./gradlew nativeCompile --no-daemon:
0.087 xargs is not available
------
ERROR: failed to build: failed to solve: process "/bin/sh -c ./gradlew nativeCompile --no-daemon" did not complete successfully: exit code: 1
`

const quietFailure = `Dockerfile.native:6
--------------------
   6 | >>> RUN ./gradlew nativeCompile --no-daemon
--------------------
ERROR: failed to build: failed to solve: process "/bin/sh -c ./gradlew nativeCompile --no-daemon" did not complete successfully: exit code: 1`

func TestFailedStepOutput(t *testing.T) {
	if got, want := failedStepOutput(plainFailure), "  xargs is not available"; got != want {
		t.Fatalf("failedStepOutput = %q, want %q", got, want)
	}
	// no failing step in the text: nothing
	for _, text := range []string{"", "#1 DONE 0.0s\n", "ERROR: pull access denied"} {
		if got := failedStepOutput(text); got != "" {
			t.Errorf("failedStepOutput(%q) = %q, want empty", text, got)
		}
	}
	// only the lines of the failing step are kept, and the last ones
	var b strings.Builder
	b.WriteString("#4 0.1 other step\n")
	for i := 0; i < 20; i++ {
		b.WriteString("#7 1.5 line " + string(rune('a'+i)) + "\n")
	}
	b.WriteString("#7 ERROR: process \"x\" did not complete successfully: exit code: 2\n")
	got := strings.Split(failedStepOutput(b.String()), "\n")
	if len(got) != failedStepLines || got[len(got)-1] != "  line t" || got[0] != "  line i" {
		t.Errorf("kept %d lines, first %q, last %q", len(got), got[0], got[len(got)-1])
	}
	// empty lines are dropped
	if got, want := failedStepOutput("#7 1.0 \n#7 1.1 a\n#7 1.2   \n#7 ERROR: process \"x\" did not complete successfully: exit code: 2\n"), "  a"; got != want {
		t.Errorf("empty lines: got %q, want %q", got, want)
	}
	// a long line is cut, a control character is removed
	long := "#7 1.5 " + strings.Repeat("é", 400) + "\n#7 1.6 \x1b[31mred\n#7 ERROR: process \"x\" did not complete successfully: exit code: 2\n"
	lines := strings.Split(failedStepOutput(long), "\n")
	if len(lines) != 2 || len(lines[0]) > 302 || strings.ContainsRune(lines[1], 0x1b) {
		t.Errorf("long line or control character kept: %q", lines)
	}
}

func TestBuildQuietFailureShowsTheOutputOfTheFailingStep(t *testing.T) {
	c, f := newFake(
		reply{stderr: quietFailure, err: &ExitError{Code: 1, Stderr: quietFailure}},
		reply{stderr: plainFailure, err: &ExitError{Code: 1, Stderr: plainFailure}},
	)
	err := c.Build(context.Background(), BuildOptions{Context: ".", Tag: "x", Quiet: true})
	if err == nil {
		t.Fatal("no error")
	}
	if len(f.calls) != 2 {
		t.Fatalf("calls = %q, want the quiet build and one build with the progress", f.calls)
	}
	second := strings.Join(f.calls[1], " ")
	if !strings.Contains(second, "--progress=plain") || strings.Contains(second, "--quiet") {
		t.Errorf("second call = %q", second)
	}
	var ee *ExitError
	if !errors.As(err, &ee) || ee.FailedStep != "  xargs is not available" {
		t.Fatalf("FailedStep = %+v", ee)
	}
	if !strings.Contains(err.Error(), "output of the failing step") || !strings.Contains(err.Error(), "xargs is not available") {
		t.Errorf("err = %v", err)
	}
}

func TestBuildQuietFailureOfAnotherKindIsNotRunAgain(t *testing.T) {
	c, f := newFake(reply{err: &ExitError{Code: 1, Stderr: "ERROR: pull access denied for x"}})
	err := c.Build(context.Background(), BuildOptions{Context: ".", Quiet: true})
	if err == nil || len(f.calls) != 1 {
		t.Fatalf("err = %v, calls = %q", err, f.calls)
	}
	// a build that is not quiet shows its own output: it is not run again
	c, f = newFake(reply{err: &ExitError{Code: 1, Stderr: quietFailure}})
	if err := c.Build(context.Background(), BuildOptions{Context: "."}); err == nil || len(f.calls) != 1 {
		t.Fatalf("err = %v, calls = %q", err, f.calls)
	}
}

func TestBuildFailingStepOutputHidesBuildArgumentValues(t *testing.T) {
	plain := strings.Replace(plainFailure, "xargs is not available", "token is hunter2hunter2", 2)
	f := &envFake{fake: fake{replies: []reply{
		{err: &ExitError{Code: 1, Stderr: quietFailure}},
		{stderr: plain, err: &ExitError{Code: 1, Stderr: plain}},
	}}}
	err := New(f).Build(context.Background(), BuildOptions{Context: ".", Quiet: true, Args: map[string]string{"TOKEN": "hunter2hunter2"}})
	if err == nil || strings.Contains(err.Error(), "hunter2hunter2") || !strings.Contains(err.Error(), "token is ***") {
		t.Fatalf("err = %v", err)
	}
}
