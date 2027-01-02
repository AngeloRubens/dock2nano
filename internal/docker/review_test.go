package docker

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

// A definitive answer must not be retried, even when the image reference holds digits that look
// like an HTTP status (a registry on port 5000, the most common local registry).
func TestUnauthorizedOnPort5000IsNotRetried(t *testing.T) {
	img := "localhost:5000/team/app:2"
	unauth := reply{err: &ExitError{Bin: "docker", Args: []string{"manifest", "inspect", img}, Code: 1, Stderr: "unauthorized: authentication required"}}
	c, f := newFake(unauth, unauth, unauth)
	var slept []time.Duration
	c.sleep = func(ctx context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	_, err := c.ManifestExists(context.Background(), img)
	if err == nil {
		t.Fatal("want an error")
	}
	if len(f.calls) != 1 || len(slept) != 0 {
		t.Errorf("unauthorized was retried: %d calls, waits %v, error %v", len(f.calls), slept, err)
	}
}

// The same for an image name that contains "eof".
func TestUnauthorizedForANameWithEOFIsNotRetried(t *testing.T) {
	img := "ghcr.io/geoffrey/app:2"
	unauth := reply{err: &ExitError{Bin: "docker", Args: []string{"manifest", "inspect", img}, Code: 1, Stderr: "denied: requested access to the resource is denied"}}
	c, f := newFake(unauth, unauth, unauth)
	c.sleep = func(ctx context.Context, d time.Duration) error { return nil }
	_, _ = c.ManifestExists(context.Background(), img)
	if len(f.calls) != 1 {
		t.Errorf("denied was retried: %d calls", len(f.calls))
	}
}

// The classification reads the stderr of the command and the error types, not the command line.
func TestTransientLookupReadsStderrNotTheCommandLine(t *testing.T) {
	cmdline := func(img, stderr string) error {
		return &ExitError{Bin: "docker", Args: []string{"manifest", "inspect", img}, Code: 1, Stderr: stderr}
	}
	for _, tc := range []struct {
		name   string
		err    error
		stderr string
		want   bool
		image  string
	}{
		{"port 5000 name, unknown error", cmdline("localhost:5000/a:1", "something odd"), "", false, ""},
		{"port 5000 name, 503 status", cmdline("localhost:5000/a:1", "received unexpected HTTP status: 503 Service Unavailable"), "", true, ""},
		{"status code form", cmdline("a:1", "unexpected status code 502 Bad Gateway"), "", true, ""},
		{"HTTP version form", cmdline("a:1", "HTTP/1.1 504 Gateway Timeout"), "", true, ""},
		{"a bare number is not a status", cmdline("a:1", "listen on 5001 failed"), "", false, ""},
		{"name with eof", cmdline("ghcr.io/geoffrey/app:2", "something odd"), "", false, ""},
		{"real eof", cmdline("a:1", "Get https://x: EOF"), "", true, ""},
		{"429", cmdline("a:1", "toomanyrequests: rate limit"), "", true, ""},
		{"tls handshake timeout", cmdline("a:1", "net/http: TLS handshake timeout"), "", true, ""},
		{"connection refused in stderr bytes", errors.New("exit 1"), "dial tcp: connection refused", true, ""},
		{"unauthorized wins over a timeout word", cmdline("a:1", "unauthorized: timeout of token"), "", false, ""},
		{"deadline error type", context.DeadlineExceeded, "", true, ""},
		{"unexpected EOF type", io.ErrUnexpectedEOF, "", true, ""},
		{"image http:503 echoed", cmdline("reg/http:503", "something odd about reg/http:503"), "", false, "reg/http:503"},
		{"image x/eof:1 echoed", cmdline("x/eof:1", "manifest for x/eof:1 something odd"), "", false, "x/eof:1"},
		{"image echoed with a real 503", cmdline("reg/http:503", "reg/http:503: received unexpected HTTP status: 503 Service Unavailable"), "", true, "reg/http:503"},
		{"no such host is not retried", cmdline("a:1", "dial tcp: lookup reg.example: no such host"), "", false, "a:1"},
		{"denied", cmdline("a:1", "denied: requested access to the resource is denied"), "", false, ""},
	} {
		if got := transientLookup(tc.err, tc.stderr, tc.image); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
