package observe

import (
	"strings"
	"testing"
)

// The frames of Node that have no dot, colon or parenthesis after the first word are dropped.
func TestReview19NodeAnonymousFrame(t *testing.T) {
	if !stackFrameLine.MatchString("at <anonymous>") {
		t.Error(`"at <anonymous>" is a frame`)
	}
}

// The digest says it stays within stoppedLogBytes; the lines after "Description:" are not bounded.
func TestReview19DigestOfManyDescriptionsStaysWithin1KiB(t *testing.T) {
	log := "start\n" + strings.Repeat("Description:\nx\n", 68) + "end\nbye\n"
	log = log[len(log)-1024:]
	if d := LogDigest(log); len(d) > stoppedLogBytes {
		t.Errorf("digest of %d bytes", len(d))
	}
}
