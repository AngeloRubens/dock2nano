package cmd

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// httpdHarness observes an httpd image: started with httpd -DFOREGROUND it forks (3 children), and
// started with -DONE_PROCESS in its command it does not.
func httpdHarness(t *testing.T, image *docker.ImageConfig) *hubHarness {
	t.Helper()
	h := newHubHarness(t, "httpd:2.4", nginxObserved(0))
	h.dock.images["httpd:2.4"] = image
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		h.observed = append(h.observed, o)
		sysroot := t.TempDir()
		argv := []string{"httpd", "-DFOREGROUND"}
		children := 3
		if len(o.Cmd) > 0 && o.Cmd[0] == "httpd" {
			argv = slices.Clone(o.Cmd)
			if slices.Contains(argv, "-DONE_PROCESS") {
				children = 0
			}
		}
		return &observe.Result{Sysroot: sysroot, Program: "/usr/local/apache2/bin/httpd", Argv: argv, Children: children, UID: -1, GID: -1}, nil
	}
	return h
}

var httpdImage = func() *docker.ImageConfig {
	return &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"httpd-foreground"}}
}

func TestStartModeObservesHttpdAgainWithTheArgumentOfTheTable(t *testing.T) {
	h := httpdHarness(t, httpdImage())
	h.mustRun(0, "convert")
	if len(h.observed) != 2 {
		t.Fatalf("observations: %d, want 2", len(h.observed))
	}
	if !slices.Equal(h.observed[0].Cmd, []string{"httpd-foreground"}) {
		t.Errorf("the first observation ran %q", h.observed[0].Cmd)
	}
	if want := []string{"httpd", "-DONE_PROCESS", "-DFOREGROUND"}; !slices.Equal(h.observed[1].Cmd, want) {
		t.Errorf("the second observation ran %q, want %q", h.observed[1].Cmd, want)
	}
	// the package runs what the second observation saw
	if m := h.plan.Services[0].Manifest; !slices.Contains(m.Args, "-DONE_PROCESS") || !slices.Contains(m.Args, "-DFOREGROUND") {
		t.Errorf("manifest args %q", m.Args)
	}
	out := h.stdout.String()
	for _, want := range []string{"start mode", "-DONE_PROCESS", "48316697525", "48319330608", "48347603892", "one image only", "--command", "--no-hub"} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "to run it in one process, try") {
		t.Errorf("the suggestion is still printed:\n%s", out)
	}
}

func TestStartModeCommandOfTheUserWins(t *testing.T) {
	h := httpdHarness(t, httpdImage())
	h.mustRun(0, "convert", "--command", "web=httpd -DFOREGROUND")
	if len(h.observed) != 1 {
		t.Fatalf("observations: %d, want 1", len(h.observed))
	}
	if !slices.Equal(h.observed[0].Cmd, []string{"httpd", "-DFOREGROUND"}) {
		t.Errorf("the observation ran %q", h.observed[0].Cmd)
	}
	out := h.stdout.String()
	if !strings.Contains(out, "it was not applied: the service has a command") {
		t.Errorf("the report does not say the table was not applied:\n%s", out)
	}
}

func TestStartModeIsOffWithNoHub(t *testing.T) {
	h := httpdHarness(t, httpdImage())
	h.mustRun(0, "convert", "--no-hub")
	if len(h.observed) != 1 || !slices.Equal(h.observed[0].Cmd, []string{"httpd-foreground"}) {
		t.Fatalf("observations: %+v", h.observed)
	}
	if strings.Contains(h.stdout.String(), "start mode") {
		t.Errorf("the report has the start mode with --no-hub:\n%s", h.stdout)
	}
}

func TestStartModeNeedsNoEntrypointAndTheExactArguments(t *testing.T) {
	img := httpdImage()
	img.Entrypoint = []string{"/entrypoint.sh"}
	h := httpdHarness(t, img)
	h.mustRun(0, "convert")
	if len(h.observed) != 1 {
		t.Errorf("observations: %d, want 1 (an entrypoint is not measured)", len(h.observed))
	}
	if !strings.Contains(h.stdout.String(), "has an entrypoint") {
		t.Errorf("the report:\n%s", h.stdout)
	}
	// httpd observed with other arguments: the table does not apply
	h = httpdHarness(t, httpdImage())
	inner := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		r, err := inner(ctx, o)
		if r != nil {
			r.Argv = []string{"httpd", "-DFOREGROUND", "-c", "x"}
		}
		return r, err
	}
	h.mustRun(0, "convert")
	if len(h.observed) != 1 || strings.Contains(h.stdout.String(), "start mode") {
		t.Errorf("observations %d:\n%s", len(h.observed), h.stdout)
	}
}
