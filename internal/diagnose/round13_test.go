package diagnose

import (
	"strings"
	"testing"
)

// A running nginx logs a request for a file that does not exist with the same open() wording, at
// level [error] and with the client and the request: that is not a failure of the start.
func TestOpenFailedIgnoresRequestErrors(t *testing.T) {
	text := "[2.090161] en1: assigned 192.168.33.68\n" +
		`2026/12/11 15:32:14 [error] 7#7: *1 open() "/usr/share/nginx/html/favicon.ico" failed (2: No such file or directory), client: 10.0.2.2, server: localhost, request: "GET /favicon.ico HTTP/1.1", host: "10.0.2.15"` + "\n"
	for _, f := range Analyze(text) {
		if f.Kind == "openfailed" {
			t.Errorf("a request for a missing file of a running nginx is a finding: %+v", f)
		}
	}
}

// HRESULT 0x8007000E is E_OUTOFMEMORY: the console does say why, even without the line "Out Of Memory".
func TestCoreCLROutOfMemoryHResult(t *testing.T) {
	for _, f := range Analyze("Failed to create CoreCLR, HRESULT: 0x8007000E\n") {
		if strings.Contains(f.Meaning, "does not say why") || strings.Contains(f.Meaning, "cause is not known") {
			t.Errorf("0x8007000E (E_OUTOFMEMORY) read as an unknown cause: %+v", f)
		}
	}
}

// dotnetmemory and coreclr are two readings of one failure: when dotnetmemory fires, coreclr does
// not, however far the CoreCLR line is from the line of the memory message.
func TestCoreCLRSkippedWhenDotnetMemoryFired(t *testing.T) {
	for _, gap := range []int{0, 5} {
		text := "Failed to load System.Private.CoreLib.dll (error code 0x8007000E)\nPath: /x\nError message: x\nline\nError message: Out Of Memory\n" +
			strings.Repeat("filler\n", gap) + "Failed to create CoreCLR, HRESULT: 0x80004005\n"
		got := Analyze(text)
		if len(got) != 1 || got[0].Kind != KindDotnetMem {
			t.Errorf("gap %d: %+v", gap, got)
		}
	}
}

// The line of the user lookup does not show why it failed: the missing passwd entry is a reading.
func TestUserMissingMeaningIsAReading(t *testing.T) {
	for _, f := range Analyze("AH00543: httpd: bad user name default\n") {
		if f.Kind == "usermissing" && !strings.Contains(f.Meaning, "reading") {
			t.Errorf("%q", f.Meaning)
		}
	}
	if len(Analyze("AH00543: httpd: bad user name default\n")) == 0 {
		t.Error("no finding")
	}
}

// The JVM exception is not a message of nanos and it is not said to be an error of the image.
func TestJVMErrorMeaningDoesNotBlameTheImage(t *testing.T) {
	got := Analyze("Exception in thread \"main\" java.lang.IllegalStateException: x\n")
	if len(got) != 1 || strings.Contains(got[0].Meaning, "of its image") || !strings.Contains(got[0].Meaning, "lines that follow") {
		t.Errorf("%+v", got)
	}
}
