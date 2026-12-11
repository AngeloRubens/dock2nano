package diagnose

import (
	"strings"
	"testing"
)

// A coreclr finding whose meaning is memory gives the advice about memory, not the one of 0x80004005.
func TestReview14CoreCLRMemoryAdvice(t *testing.T) {
	for _, text := range []string{
		"Failed to create CoreCLR, HRESULT: 0x8007000E\n",
		"Error message: Out Of Memory\nFailed to create CoreCLR, HRESULT: 0x80004005\n",
	} {
		got := Analyze(text)
		if len(got) != 1 || got[0].Kind != KindCoreCLR {
			t.Fatalf("%q: %+v", text, got)
		}
		if !strings.Contains(strings.ToLower(got[0].Advice), "memory") {
			t.Errorf("%q: meaning %q, advice %q", text, got[0].Meaning, got[0].Advice)
		}
	}
}

// A request whose URI holds [emerg] is not a failure of the start (the client: guard).
func TestReview14OpenFailedEmergInURI(t *testing.T) {
	l := `2026/12/11 15:32:14 [error] 7#7: *1 open() "/usr/share/nginx/html/[emerg]" failed (2: No such file or directory), client: 10.0.2.2, server: localhost, request: "GET /[emerg] HTTP/1.1"`
	if got := Analyze(l + "\n"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}
