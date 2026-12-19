package diagnose

import (
	"strings"
	"testing"
)

// wildfly-quickstart-mail of the corpus (compose run 48895760806, console of the guest): GreenMail
// stops after the address of the guest, and the message names the setting of the wait.
func TestGreenMailStartupTimeoutIsNamed(t *testing.T) {
	text := fixture(t, "jvmerror_greenmail_wildfly_mail.txt")
	got := Analyze(text)
	if len(got) != 1 {
		t.Fatalf("%d findings, want 1: %+v", len(got), got)
	}
	f := got[0]
	if f.Kind != KindJVMError || f.Line != 5 || f.Repairable {
		t.Errorf("finding %s line %d repairable %v", f.Kind, f.Line, f.Repairable)
	}
	if !strings.Contains(f.Evidence, "Could not start mail server smtps:0.0.0.0:3465") {
		t.Errorf("evidence %q", f.Evidence)
	}
	if !strings.Contains(f.Advice, "startup timeout") || !strings.Contains(f.Advice, "network was up") || strings.Contains(f.Advice, "Read the lines that follow") {
		t.Errorf("advice %q", f.Advice)
	}
}

// Another IllegalStateException does not get that advice.
func TestOtherIllegalStateExceptionKeepsTheGenericAdvice(t *testing.T) {
	got := Analyze("Exception in thread \"main\" java.lang.IllegalStateException: no bean\n")
	if len(got) != 1 || !strings.Contains(got[0].Advice, "Read the lines that follow") {
		t.Errorf("%+v", got)
	}
}

// A startup timeout on a console that has no address of the guest: the advice may not say that
// the network was up. With an IPv6 line only (the link address) it still may not.
func TestStartupTimeoutWithoutAddressDoesNotClaimTheNetwork(t *testing.T) {
	exc := "Exception in thread \"main\" java.lang.IllegalStateException: Could not start mail server smtp:0.0.0.0:3025, try to set server startup timeout > 2000\n"
	for name, text := range map[string]string{
		"no address":    exc,
		"only ipv6":     "[2.169048] en1: assigned FE80::B055:F1FF:FEF0:B9B8\n" + exc,
		"address after": exc + "[3.341372] en1: assigned 192.168.33.71\n",
	} {
		got := Analyze(text)
		if len(got) != 1 {
			t.Fatalf("%s: %+v", name, got)
		}
		if strings.Contains(got[0].Advice, "network was up") {
			t.Errorf("%s: advice claims an address the console does not show: %q", name, got[0].Advice)
		}
		if !strings.Contains(got[0].Advice, "startup timeout") {
			t.Errorf("%s: advice lost the startup timeout: %q", name, got[0].Advice)
		}
	}
}
