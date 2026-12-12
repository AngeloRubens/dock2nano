package docker

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
)

func timeoutReply() reply {
	return reply{err: &ExitError{Code: 1, Stderr: `Get "https://auth.docker.io/token": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`}}
}

func TestManifestExistsRetry(t *testing.T) {
	unauth := reply{err: &ExitError{Code: 1, Stderr: "unauthorized: authentication required"}}
	for _, tc := range []struct {
		name      string
		replies   []reply
		wantOK    bool
		wantErr   bool
		wantCalls int
		wantSleep []time.Duration
		wantTries int // Attempts of the LookupError
	}{
		{name: "first try", replies: []reply{{stdout: "{}"}}, wantOK: true, wantCalls: 1},
		{name: "two timeouts then success", replies: []reply{timeoutReply(), timeoutReply(), {stdout: "{}"}},
			wantOK: true, wantCalls: 3, wantSleep: []time.Duration{2 * time.Second, 5 * time.Second}},
		{name: "timeout then not found", replies: []reply{timeoutReply(), {err: &ExitError{Code: 1, Stderr: "no such manifest: x"}}},
			wantCalls: 2, wantSleep: []time.Duration{2 * time.Second}},
		{name: "always timeout", replies: []reply{timeoutReply(), timeoutReply(), timeoutReply(), timeoutReply()},
			wantErr: true, wantCalls: 3, wantSleep: []time.Duration{2 * time.Second, 5 * time.Second}, wantTries: 3},
		{name: "manifest unknown is not retried", replies: []reply{{err: &ExitError{Code: 1, Stderr: "manifest unknown"}}, {stdout: "{}"}},
			wantCalls: 1},
		{name: "unauthorized is not retried", replies: []reply{unauth, {stdout: "{}"}},
			wantErr: true, wantCalls: 1, wantTries: 1},
		{name: "unknown error is not retried", replies: []reply{{err: errors.New("exec: \"docker\": executable file not found in $PATH")}, {stdout: "{}"}},
			wantErr: true, wantCalls: 1, wantTries: 1},
		{name: "502 is retried", replies: []reply{{err: &ExitError{Code: 1, Stderr: "received unexpected HTTP status: 502 Bad Gateway"}}, {stdout: "{}"}},
			wantOK: true, wantCalls: 2, wantSleep: []time.Duration{2 * time.Second}},
		{name: "connection reset is retried", replies: []reply{{err: &ExitError{Code: 1, Stderr: "read tcp: connection reset by peer"}}, {stdout: "{}"}},
			wantOK: true, wantCalls: 2, wantSleep: []time.Duration{2 * time.Second}},
		{name: "429 is retried", replies: []reply{{err: &ExitError{Code: 1, Stderr: "toomanyrequests: You have reached your pull rate limit"}}, {stdout: "{}"}},
			wantOK: true, wantCalls: 2, wantSleep: []time.Duration{2 * time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, f := newFake(tc.replies...)
			var slept []time.Duration
			c.sleep = func(ctx context.Context, d time.Duration) error { slept = append(slept, d); return nil }
			ok, err := c.ManifestExists(context.Background(), "php:8.3-cli")
			if ok != tc.wantOK || (err != nil) != tc.wantErr {
				t.Fatalf("ok = %v, err = %v", ok, err)
			}
			if len(f.calls) != tc.wantCalls {
				t.Errorf("%d docker calls, want %d: %v", len(f.calls), tc.wantCalls, f.calls)
			}
			if !reflect.DeepEqual(slept, tc.wantSleep) {
				t.Errorf("waits %v, want %v", slept, tc.wantSleep)
			}
			if tc.wantErr {
				var le *LookupError
				if !errors.As(err, &le) || le.Attempts != tc.wantTries {
					t.Errorf("error %v: want a LookupError with %d attempts", err, tc.wantTries)
				}
				if !strings.Contains(err.Error(), "docker manifest inspect") {
					t.Errorf("error %q lacks the operation", err)
				}
			}
		})
	}
}

func TestManifestExistsStopsWhenContextEnds(t *testing.T) {
	c, f := newFake(timeoutReply(), timeoutReply(), timeoutReply())
	ctx, cancel := context.WithCancel(context.Background())
	c.sleep = func(ctx context.Context, d time.Duration) error { cancel(); return ctx.Err() }
	_, err := c.ManifestExists(ctx, "php:8.3-cli")
	var le *LookupError
	if !errors.As(err, &le) || le.Attempts != 1 || len(f.calls) != 1 {
		t.Fatalf("err = %v, calls = %v", err, f.calls)
	}
}

// blockFake blocks until the context of the call ends and says why.
type blockFake struct{ calls int }

func (f *blockFake) Run(ctx context.Context, stdin io.Reader, args ...string) ([]byte, []byte, error) {
	f.calls++
	<-ctx.Done()
	return nil, nil, ctx.Err()
}

func TestManifestExistsAttemptIsBounded(t *testing.T) {
	f := &blockFake{}
	c := New(f)
	c.attemptTimeout = 10 * time.Millisecond
	c.sleep = func(ctx context.Context, d time.Duration) error { return nil }
	_, err := c.ManifestExists(context.Background(), "php:8.3-cli")
	var le *LookupError
	if !errors.As(err, &le) || le.Attempts != 3 || f.calls != 3 || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, calls = %d", err, f.calls)
	}
}
