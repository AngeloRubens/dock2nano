package cmd

import (
	"strings"
	"testing"
)

// "invalid reference format" is the error of any FROM that is not a valid name, not only of a
// Maven placeholder: an empty ARG before a "/" and an upper case name give it too.
func TestReview13BadReferenceIsNotAlwaysMaven(t *testing.T) {
	for _, stderr := range []string{
		`ERROR: failed to build: failed to solve: failed to parse stage name "/base:1": invalid reference format`,
		`ERROR: failed to build: failed to solve: failed to parse stage name "MyImage:1": invalid reference format: repository name (library/MyImage) must be lowercase`,
	} {
		if h := buildHint(stderr); strings.Contains(h, "Maven") {
			t.Errorf("hint %q for %q", h, stderr)
		}
	}
}
