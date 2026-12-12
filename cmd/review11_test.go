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
func TestCeleryBeatFromTheEnvironmentIsNamed(t *testing.T) {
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
	if len(h.observed) != 1 || !strings.Contains(out, "CELERY_WORKER_BEAT") {
		t.Errorf("celery with CELERY_WORKER_BEAT=1 in the environment must be withheld and the report must name the variable (observations %d):\n%s", len(h.observed), out)
	}
}

// celery multi starts detached workers (they fork to detach); the row was measured for celery
// worker only, so another subcommand must not be rewritten.
func TestCeleryMultiIsNotRewritten(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "multi", "start", "w1", "-A", "tasks"}}
	argv := []string{"python3.12", "/usr/local/bin/celery", "multi", "start", "w1", "-A", "tasks"}
	h := replacedHarnessWith(t, img, "/usr/local/bin/python3.12", argv, 2, "", nil)
	h.mustRun(0, "convert")
	if len(h.observed) != 1 {
		t.Errorf("celery multi was rewritten and observed again (%d observations), command %q:\n%s", len(h.observed), h.observed[len(h.observed)-1].Cmd, h.stdout.String())
	}
}

// the value of the variable is never told
func TestCeleryEnvironmentVariablesOfTheRowAreNamedWithoutTheirValue(t *testing.T) {
	for _, tt := range []struct {
		env     string
		named   bool
		changes bool
	}{
		{"CELERY_WORKER_AUTOSCALE=8,2", true, false},
		{"CELERY_WORKER_BEAT=1", true, false},
		{"CELERY_WORKER_POOL=prefork", false, true},
		{"CELERY_WORKER_CONCURRENCY=4", false, true},
		{"CELERY_WORKER_BEAT=", false, true},
	} {
		img := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "worker"}}
		argv := []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker"}
		h := replacedHarnessWith(t, img, "/usr/local/bin/python3.12", argv, 3, "", nil)
		inner := h.app.Observe
		env := tt.env
		h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
			r, err := inner(ctx, o)
			if r != nil {
				r.Env = append(r.Env, env)
			}
			return r, err
		}
		h.mustRun(0, "convert")
		out := h.stdout.String()
		name, _, _ := strings.Cut(tt.env, "=")
		_, value, _ := strings.Cut(tt.env, "=")
		if tt.named && (len(h.observed) != 1 || !strings.Contains(out, name) || strings.Contains(out, tt.env) || (len(value) > 1 && strings.Contains(out, value)) || strings.Contains(out, "(not known: the environment") || strings.Contains(out, "an option of the command line may hold")) {
			t.Errorf("%s: must be withheld by name, observations %d:\n%s", tt.env, len(h.observed), out)
		}
		if !tt.named && len(h.observed) != 2 {
			t.Errorf("%s: the row must be applied, observations %d:\n%s", tt.env, len(h.observed), out)
		}
	}
}

// puma -C: the file is carried and not read, and the hooks of the workers do not run with -w 0
func TestPumaConfigurationFileIsSaidNotToBeRead(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"puma", "-C", "puma.rb", "config.ru"}}
	argv := []string{"ruby", "/usr/local/bundle/bin/puma", "-C", "puma.rb", "config.ru"}
	h := replacedHarnessWith(t, img, "/usr/local/bin/ruby", argv, 2, "", nil)
	h.mustRun(0, "convert")
	out := h.stdout.String()
	for _, want := range []string{"(-C) was carried and not read", "on_worker_boot and before_worker_boot do not run"} {
		if !strings.Contains(out, want) {
			t.Errorf("the report does not say %q:\n%s", want, out)
		}
	}
	// without the file there is nothing to say about it
	img = &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"puma", "-w", "2", "config.ru"}}
	argv = []string{"ruby", "/usr/local/bundle/bin/puma", "-w", "2", "config.ru"}
	h = replacedHarnessWith(t, img, "/usr/local/bin/ruby", argv, 2, "", nil)
	h.mustRun(0, "convert")
	if strings.Contains(h.stdout.String(), "was carried and not read") {
		t.Errorf("puma without -C talks about the file:\n%s", h.stdout.String())
	}
}

// the first positional word that is not the subcommand of the row is never told: it may be a secret
func TestSubcommandWordIsNotTold(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "tok-S3CRET-4711"}}
	argv := []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "tok-S3CRET-4711"}
	h := replacedHarnessWith(t, img, "/usr/local/bin/python3.12", argv, 2, "", nil)
	h.mustRun(0, "convert")
	out := h.stdout.String()
	if strings.Contains(out, "tok-S3CRET-4711") {
		t.Errorf("the positional word is told in the report:\n%s", out)
	}
	if !strings.Contains(out, "a subcommand other than worker") || strings.Contains(out, "(not known: a subcommand") {
		t.Errorf("the report does not say a subcommand other than worker, without nested brackets:\n%s", out)
	}
}
