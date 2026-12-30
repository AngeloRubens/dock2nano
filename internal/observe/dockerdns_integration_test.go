//go:build integration

package observe_test

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// TestStartOnAUserNetworkWaitsForALatePort starts a server that opens its port later than the
// grace Start gives the other ports once one port listens. On a user network the DNS server of
// docker listens in the container from the start, and it is not a port of the program.
func TestStartOnAUserNetworkWaitsForALatePort(t *testing.T) {
	needDocker(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	network := "d2n-dns-" + randomSuffix(t)
	if out, err := exec.CommandContext(ctx, "docker", "network", "create", network).CombinedOutput(); err != nil {
		t.Fatalf("docker network create: %v: %s", err, out)
	}
	// after the container is removed: cleanups run last first
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "network", "rm", network).CombinedOutput(); err != nil {
			t.Errorf("docker network rm: %v: %s", err, out)
		}
	})

	r, err := observe.Start(ctx, docker.Default(), observe.StartOptions{
		Image:   "busybox:1.36",
		Pull:    true,
		Cmd:     []string{"sh", "-c", "sleep 20; exec httpd -f -p 8080"},
		Network: network,
		Ports:   []int{8080},
		Log:     t.Logf,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		if err := r.Stop(context.Background()); err != nil {
			t.Errorf("Stop: %v", err)
		}
	})

	out, err := exec.CommandContext(ctx, "docker", "exec", r.ID(), "cat", "/proc/net/tcp", "/proc/net/tcp6").CombinedOutput()
	if err != nil {
		t.Fatalf("docker exec: %v: %s", err, out)
	}
	t.Logf("/proc/net/tcp and tcp6:\n%s", out)
	// without the DNS of docker in the table, or without 8080, the test would show nothing
	if !strings.Contains(string(out), " 0B00007F:") {
		t.Errorf("no listener of the DNS of docker on 127.0.0.11 in the container")
	}
	// httpd of busybox listens on ::, which is in tcp6
	if !slices.Contains(trace.ListeningPorts(string(out)), 8080) {
		t.Errorf("Start returned before the program listened on 8080")
	}
	if len(r.Notes) != 0 {
		t.Errorf("notes = %q, want none", r.Notes)
	}
}
