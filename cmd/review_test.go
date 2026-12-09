package cmd

import (
	"context"
	"os"
	"strings"
	"testing"
)

// A FROM whose copy cannot be made (here a FROM continued with a backtick under an escape
// directive for the backtick, which the rewrite does not follow): the Dockerfile is built as it is
// and the output must not say that the image was replaced.
func TestTwinNotSaidAsReplacedWhenTheCopyFails(t *testing.T) {
	h := newHarness(t)
	h.dock.manifests = map[string]bool{"python:3.12": true}
	text := "# escape=`\nFROM `\n  python:3.12-alpine\nCMD [\"python\"]\n"
	built, _ := buildSwap(t, h, text)
	if built != text {
		t.Fatalf("precondition: the copy was built:\n%s", built)
	}
	if !strings.Contains(h.stderr.String(), "could not be made") || !strings.Contains(h.stderr.String(), "built as it is") {
		t.Fatalf("precondition: no copy failure in stderr:\n%s", h.stderr)
	}
	for _, out := range []string{h.stderr.String(), h.stdout.String()} {
		if strings.Contains(out, "replaced by python:3.12 (glibc)") {
			t.Errorf("the output says the image was replaced, but the Alpine Dockerfile was built:\n%s", out)
		}
	}
}

// A FROM continued with a backslash is followed: the copy is made and the line is said.
func TestTwinContinuedFromIsSwapped(t *testing.T) {
	h := newHarness(t)
	h.dock.manifests = map[string]bool{"python:3.12": true}
	text := "FROM \\\n  python:3.12-alpine\nCMD [\"python\"]\n"
	built, _ := buildSwap(t, h, text)
	if built != "FROM \\\n  python:3.12\nCMD [\"python\"]\n" {
		t.Fatalf("built:\n%s", built)
	}
	if !strings.Contains(h.stderr.String(), "replaced by python:3.12 (glibc)") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}

// A local image of the twin is taken before the registry is asked, and the note says so.
func TestTwinNoteSaysTheLocalImageWasUsed(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  cache:\n    image: redis:7-alpine\n")
	h.dock.have["redis:7"] = true
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "found on this machine was used, the registry was not asked") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}

// A floating tag is looked up as latest, and the note says so.
func TestTwinNoteSaysAFloatingTag(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx:alpine\n")
	h.dock.manifests = map[string]bool{"nginx:latest": true}
	h.mustRun(0, "convert", "--pull")
	if !strings.Contains(h.stderr.String(), "nginx:alpine has a floating tag, so the twin is the floating nginx:latest") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}

// A cancelled run says interrupted and does not report a registry failure.
func TestTwinLookupInterruptedIsNotARegistryFailure(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  cache:\n    image: redis:7-alpine\n")
	h.dock.manifestErr = context.Canceled
	if code := h.run("convert", "--pull"); code == 0 {
		t.Errorf("a cancelled lookup ended with success:\n%s", h.stderr)
	}
	out := h.stderr.String() + h.stdout.String()
	if !strings.Contains(out, "interrupted") || strings.Contains(out, "could not be looked up") {
		t.Errorf("output:\n%s", out)
	}
}

// A compose image pinned by a digest has no twin, and it is said.
func TestTwinPinnedImageSaysItHasNoTwin(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  app:\n    image: python:3.12-alpine@sha256:"+strings.Repeat("a", 64)+"\n")
	h.mustRun(0, "convert", "--pull")
	if !strings.Contains(h.stderr.String(), "pinned by a digest") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
}

var _ = os.Stdout
