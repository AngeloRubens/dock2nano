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
