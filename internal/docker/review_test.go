package docker

import (
	"context"
	"testing"
	"time"
)

// A definitive answer must not be retried, even when the image reference holds digits that look
// like an HTTP status (a registry on port 5000, the most common local registry).
func TestReviewUnauthorizedOnPort5000IsNotRetried(t *testing.T) {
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
func TestReviewUnauthorizedForANameWithEOFIsNotRetried(t *testing.T) {
	img := "ghcr.io/geoffrey/app:2"
	unauth := reply{err: &ExitError{Bin: "docker", Args: []string{"manifest", "inspect", img}, Code: 1, Stderr: "denied: requested access to the resource is denied"}}
	c, f := newFake(unauth, unauth, unauth)
	c.sleep = func(ctx context.Context, d time.Duration) error { return nil }
	_, _ = c.ManifestExists(context.Background(), img)
	if len(f.calls) != 1 {
		t.Errorf("denied was retried: %d calls", len(f.calls))
	}
}
