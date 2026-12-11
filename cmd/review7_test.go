package cmd

import (
	"context"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// gunicorn reads options from the environment variable GUNICORN_CMD_ARGS (gunicorn/app/base.py,
// get_cmd_args_from_env) as if they were on the command line. With
// GUNICORN_CMD_ARGS="--certfile=/c.pem --keyfile=/k.pem" in the environment of the image the server
// speaks HTTPS; the start mode replaces the command by uvicorn, which does not read that variable,
// so the service is observed again and packaged as plain HTTP without a word. The command line
// handler withholds --certfile; the variable has to withhold too.
func TestReview7GunicornCmdArgsInTheEnvironmentWithholds(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Env: []string{"GUNICORN_CMD_ARGS=--certfile=/c.pem --keyfile=/k.pem"}, Cmd: []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8443", "app:app"}}
	argv := []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8443", "app:app"}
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
	if len(h.observed) != 1 {
		t.Errorf("GUNICORN_CMD_ARGS sets certfile, and the command was replaced: the second observation ran %q", h.observed[len(h.observed)-1].Cmd)
	}
}
