package diagnose

import (
	"strings"
	"testing"
)

// A running nginx logs a request for a file that does not exist with the same open() wording, at
// level [error] and with the client and the request: that is not a failure of the start.
func TestReview13OpenFailedIgnoresRequestErrors(t *testing.T) {
	text := "[2.090161] en1: assigned 192.168.33.68\n" +
		`2026/12/11 15:32:14 [error] 7#7: *1 open() "/usr/share/nginx/html/favicon.ico" failed (2: No such file or directory), client: 10.0.2.2, server: localhost, request: "GET /favicon.ico HTTP/1.1", host: "10.0.2.15"` + "\n"
	for _, f := range Analyze(text) {
		if f.Kind == "openfailed" {
			t.Errorf("a request for a missing file of a running nginx is a finding: %+v", f)
		}
	}
}

// HRESULT 0x8007000E is E_OUTOFMEMORY: the console does say why, even without the line "Out Of Memory".
func TestReview13CoreCLROutOfMemoryHResult(t *testing.T) {
	for _, f := range Analyze("Failed to create CoreCLR, HRESULT: 0x8007000E\n") {
		if strings.Contains(f.Meaning, "does not say why") || strings.Contains(f.Meaning, "cause is not known") {
			t.Errorf("0x8007000E (E_OUTOFMEMORY) read as an unknown cause: %+v", f)
		}
	}
}
