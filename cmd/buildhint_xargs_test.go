package cmd

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// The failing step of the native Dockerfile of the Micronaut project (run 46522535416, docker-build.log of
// build-mn-modules-native): the generated gradlew needs xargs and the GraalVM image has none.
const gradlewNoXargsOut = `ERROR: failed to build: failed to solve: process "/bin/sh -c ./gradlew nativeCompile --no-daemon" did not complete successfully: exit code: 1
output of the failing step (the build was run again, without --quiet, to get it):
  xargs is not available`

func TestBuildHintXargsIsNotAvailable(t *testing.T) {
	h := buildHint(gradlewNoXargsOut)
	for _, w := range []string{"has no xargs", "gradlew", "findutils", "microdnf install -y findutils"} {
		if !strings.Contains(h, w) {
			t.Errorf("hint %q lacks %q", h, w)
		}
	}
	if strings.Contains(h, "an ARG without a default") {
		t.Errorf("the general hint was given: %q", h)
	}
}

func TestBuildErrorWithTheOutputOfTheFailingStepGetsTheXargsHint(t *testing.T) {
	ee := &docker.ExitError{Code: 1}
	ee.Stderr = `ERROR: failed to build: failed to solve: process "/bin/sh -c ./gradlew nativeCompile --no-daemon" did not complete successfully: exit code: 1`
	ee.FailedStep = "  xargs is not available"
	got := withBuildHint(ee).Error()
	if !strings.Contains(got, "xargs is not available") || !strings.Contains(got, "hint: a RUN step of the Dockerfile fails because the image of that stage has no xargs") {
		t.Errorf("error = %q", got)
	}
}

func TestBuildHintWithTheOutputOfTheStepDoesNotSayItIsNotShown(t *testing.T) {
	text := "ERROR: failed to build: failed to solve: process \"/bin/sh -c make\" did not complete successfully: exit code: 2\noutput of the failing step (the build was run again, without --quiet, to get it):\n  make: *** No rule to make target"
	h := buildHint(text)
	if !strings.Contains(h, "the output of the step is above") || strings.Contains(h, "not shown here") {
		t.Errorf("hint %q", h)
	}
}
