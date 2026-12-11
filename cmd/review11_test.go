package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// celery reads its worker options from CELERY_WORKER_* (auto_envvar_prefix="CELERY" in
// celery/bin/celery.py): CELERY_WORKER_BEAT=1 is -B, an embedded beat that celery starts as a
// child process even with --pool solo. The row must not rewrite the command in silence.
func TestReview11CeleryBeatFromTheEnvironmentIsNamed(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "worker"}, Env: []string{"CELERY_WORKER_BEAT=1"}}
	argv := []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker"}
	h := replacedHarnessWith(t, img, "/usr/local/bin/python3.12", argv, 3, "", nil)
	inner := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		r, err := inner(ctx, o)
		if r != nil {
			r.Env = append(r.Env, "CELERY_WORKER_BEAT=1")
		}
		return r, err
	}
	h.mustRun(0, "convert")
	out := h.stdout.String()
	if len(h.observed) != 1 && !strings.Contains(out, "CELERY_WORKER_BEAT") {
		t.Errorf("the start mode rewrote celery with CELERY_WORKER_BEAT=1 in the environment and the report does not name it (observations %d):\n%s", len(h.observed), out)
	}
}

// celery multi starts detached workers (they fork to detach); the row was measured for celery
// worker only, so another subcommand must not be rewritten.
func TestReview11CeleryMultiIsNotRewritten(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "multi", "start", "w1", "-A", "tasks"}}
	argv := []string{"python3.12", "/usr/local/bin/celery", "multi", "start", "w1", "-A", "tasks"}
	h := replacedHarnessWith(t, img, "/usr/local/bin/python3.12", argv, 2, "", nil)
	h.mustRun(0, "convert")
	if len(h.observed) != 1 {
		t.Errorf("celery multi was rewritten and observed again (%d observations), command %q:\n%s", len(h.observed), h.observed[len(h.observed)-1].Cmd, h.stdout.String())
	}
}
