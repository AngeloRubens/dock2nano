package cmd

import (
	"context"
	"slices"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// gunicorn binds 0.0.0.0:$PORT when PORT is in the environment and no bind is given (gunicorn
// config.py, class Bind: default = ['0.0.0.0:{0}'.format(os.environ.get('PORT'))]). The start mode
// builds uvicorn ... --port 8000 when the command line has no -b, and replaces the command with it:
// the server listens on another port than the one of the image, and the report does not say that
// the port was assumed.
func TestGunicornPortInTheEnvironment(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Env: []string{"PORT=5000"}, Cmd: []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "app:app"}}
	argv := []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "app:app"}
	h := replacedHarness(t, img, "/usr/local/bin/python3.12", argv)
	inner := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		res, err := inner(ctx, o)
		if res != nil {
			res.Env = append(res.Env, img.Env...)
		}
		return res, err
	}
	h.mustRun(0, "convert")
	if len(h.observed) > 1 {
		cmd := h.observed[len(h.observed)-1].Cmd
		if !slices.Contains(cmd, "5000") {
			t.Errorf("gunicorn listens on 0.0.0.0:5000 (PORT), and the command was replaced by %q", cmd)
		}
	}
}
