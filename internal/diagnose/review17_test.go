package diagnose

import (
	"strings"
	"testing"
)

// A startup timeout on a console that has no address of the guest: the advice may not say that
// the network was up.
func TestReview17StartupTimeoutWithoutAddressDoesNotClaimTheNetwork(t *testing.T) {
	got := Analyze("Exception in thread \"main\" java.lang.IllegalStateException: Could not start mail server smtp:0.0.0.0:3025, try to set server startup timeout > 2000\n")
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	if strings.Contains(got[0].Advice, "network was up") {
		t.Errorf("advice claims an address the console does not show: %q", got[0].Advice)
	}
}
