package cmd

import (
	"strings"
	"testing"
)

// A FROM continued on the next line: the copy with the twin cannot be made and the Dockerfile is
// built as it is. The report must then not say that the image was replaced.
func TestReviewTwinNotSaidAsReplacedWhenTheCopyFails(t *testing.T) {
	h := newHarness(t)
	h.dock.manifests = map[string]bool{"python:3.12": true}
	text := "FROM \\\n  python:3.12-alpine\nCMD [\"python\"]\n"
	built, _ := buildSwap(t, h, text)
	if built != text {
		t.Fatalf("precondition: the copy was built:\n%s", built)
	}
	if !strings.Contains(h.stderr.String(), "could not be made") {
		t.Fatalf("precondition: no copy failure in stderr:\n%s", h.stderr)
	}
	for _, out := range []string{h.stderr.String(), h.stdout.String()} {
		if strings.Contains(out, "replaced by python:3.12 (glibc)") {
			t.Errorf("the output says the image was replaced, but the Alpine Dockerfile was built:\n%s", out)
		}
	}
}
