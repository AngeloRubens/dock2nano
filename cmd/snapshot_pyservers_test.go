package cmd

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// Snapshots of the start mode of django, uvicorn and gunicorn: the checks of the environment and of
// the working directory that are made before gunicorn is replaced by uvicorn, and what the
// configuration file of gunicorn changes. Step 7 of interfaccia-specializzazioni.md moves this code
// to the cards; these files must not change.

type pyserverScenario struct {
	name string
	// argv is the command of the image and the observed command line
	argv  []string
	env   []string
	cwd   string
	files map[string]string
	args  []string
}

func pyserverSnapshots(t *testing.T, prefix string, tests []pyserverScenario) {
	t.Helper()
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			img := &docker.ImageConfig{Architecture: "amd64", Env: tt.env, Cmd: tt.argv}
			h := replacedHarnessWith(t, img, "/usr/local/bin/python3.12", tt.argv, 2, tt.cwd, tt.files)
			inner := h.app.Observe
			h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
				res, err := inner(ctx, o)
				if res != nil {
					res.Env = append(res.Env, tt.env...)
				}
				return res, err
			}
			h.snapshot(t, fmt.Sprintf("%s-%02d-%s", prefix, i, slug(tt.name)), 0, append([]string{"convert"}, tt.args...), h.hubSections)
		})
	}
}

// uvGunicorn is gunicorn with the worker class of uvicorn, followed by more arguments.
func uvGunicorn(more ...string) []string {
	return slices.Concat([]string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker"}, more)
}

func TestSnapshotPyserverGunicornEnvironment(t *testing.T) {
	bound := uvGunicorn("-b", "0.0.0.0:80", "app:app")
	unbound := uvGunicorn("app:app")
	pyserverSnapshots(t, "pyserver-gunicorn-env", []pyserverScenario{
		{name: "GUNICORN_CMD_ARGS", argv: bound, env: []string{"GUNICORN_CMD_ARGS=--certfile=/secret/c.pem"}},
		{name: "GUNICORN_CMD_ARGS empty", argv: bound, env: []string{"GUNICORN_CMD_ARGS="}},
		{name: "UVICORN variable", argv: bound, env: []string{"UVICORN_SSL_CERTFILE=/secret/c.pem"}},
		{name: "UVICORN variable empty then another", argv: bound, env: []string{"UVICORN_ROOT_PATH=", "UVICORN_LOG_LEVEL=debug"}},
		{name: "GUNICORN_CMD_ARGS before UVICORN", argv: bound, env: []string{"UVICORN_ROOT_PATH=/x", "GUNICORN_CMD_ARGS=--x"}},
		{name: "PORT without a bind", argv: unbound, env: []string{"PORT=5000"}},
		{name: "PORT given twice", argv: unbound, env: []string{"PORT=5000", "PORT=6000"}},
		{name: "PORT empty", argv: unbound, env: []string{"PORT="}},
		{name: "PORT that is not a number", argv: unbound, env: []string{"PORT=abc"}},
		{name: "PORT zero", argv: unbound, env: []string{"PORT=0"}},
		{name: "PORT too large", argv: unbound, env: []string{"PORT=65536"}},
		{name: "PORT with a leading zero", argv: unbound, env: []string{"PORT=08"}},
		{name: "PORT with a bind", argv: bound, env: []string{"PORT=abc"}},
		{name: "no bind and no PORT", argv: unbound},
		{name: "WEB_CONCURRENCY", argv: bound, env: []string{"WEB_CONCURRENCY=4"}},
		{name: "WEB_CONCURRENCY empty", argv: bound, env: []string{"WEB_CONCURRENCY="}},
		{name: "WEB_CONCURRENCY and PORT", argv: unbound, env: []string{"WEB_CONCURRENCY=4", "PORT=5000"}},
		{name: "WEB_CONCURRENCY and a PORT that withholds", argv: unbound, env: []string{"WEB_CONCURRENCY=4", "PORT=abc"}},
		{name: "a withheld option wins over the environment", argv: uvGunicorn("-e", "A=hunter2", "app:app"), env: []string{"GUNICORN_CMD_ARGS=--x", "WEB_CONCURRENCY=4"}},
		{name: "a worker class that is not uvicorn with the environment", argv: []string{"gunicorn", "app:app"}, env: []string{"GUNICORN_CMD_ARGS=--x", "PORT=abc"}},
		{name: "an application factory with the environment", argv: uvGunicorn("app:create()"), env: []string{"GUNICORN_CMD_ARGS=--x", "PORT=abc"}},
		{name: "the command of the user with PORT", argv: unbound, env: []string{"PORT=5000"}, args: []string{"--command", "web=gunicorn app:app"}},
	})
}

func TestSnapshotPyserverGunicornChdirAndConfiguration(t *testing.T) {
	conf := func(text string) map[string]string {
		return map[string]string{"app/gunicorn.conf.py": text}
	}
	uvConf := "worker_class = \"uvicorn.workers.UvicornWorker\"\n"
	plain := []string{"gunicorn", "app:app"}
	withC := func(c string) []string { return []string{"gunicorn", "-c", c, "app:app"} }
	pyserverSnapshots(t, "pyserver-gunicorn-conf", []pyserverScenario{
		{name: "chdir that is the working directory", argv: uvGunicorn("-b", ":80", "--chdir", "/app", "app:app"), cwd: "/app"},
		{name: "relative chdir that is the working directory", argv: uvGunicorn("-b", ":80", "--chdir=.", "app:app"), cwd: "/app"},
		{name: "chdir that is another directory", argv: uvGunicorn("-b", ":80", "--chdir", "/srv", "app:app"), cwd: "/app"},
		{name: "chdir with no working directory", argv: uvGunicorn("-b", ":80", "--chdir", "/app", "app:app")},
		{name: "UVICORN before chdir", argv: uvGunicorn("--chdir", "/srv", "app:app"), cwd: "/app", env: []string{"UVICORN_ROOT_PATH=/x"}},
		{name: "chdir before PORT", argv: uvGunicorn("--chdir", "/srv", "app:app"), cwd: "/app", env: []string{"PORT=abc"}},
		{name: "default configuration file with everything", argv: []string{"gunicorn"}, cwd: "/app", files: conf(uvConf + "wsgi_app = \"main:app\"\nbind = \"127.0.0.1:9000\"\nchdir = \"/app\"\n"), env: []string{"PORT=5000"}},
		{name: "chdir of the configuration file", argv: plain, cwd: "/app", files: conf(uvConf + "chdir = \"/srv\"\n")},
		{name: "a bind of the configuration file that is a unix socket", argv: plain, cwd: "/app", files: conf(uvConf + "bind = \"unix:/run/g.sock\"\n")},
		{name: "several binds of the configuration file", argv: plain, cwd: "/app", files: conf(uvConf + "bind = [\"0.0.0.0:80\", \"0.0.0.0:81\"]\n")},
		{name: "a setting of the configuration file that is not known", argv: plain, cwd: "/app", files: conf(uvConf + "raw_env = [\"A=hunter2\"]\n")},
		{name: "a configuration file given by -c that is missing", argv: withC("missing.py"), cwd: "/app"},
		{name: "a configuration file given by -c that is missing with the worker of uvicorn", argv: uvGunicorn("-c", "missing.py", "app:app"), cwd: "/app"},
		{name: "a default configuration file that is a directory", argv: uvGunicorn("app:app"), cwd: "/app", files: map[string]string{"app/gunicorn.conf.py/x": "y\n"}},
		{name: "a configuration module", argv: uvGunicorn("-c", "python:conf", "app:app"), cwd: "/app"},
		{name: "a configuration path with file", argv: withC("file:gunicorn.conf.py"), cwd: "/app", files: conf(uvConf)},
		{name: "a configuration path with a dollar", argv: uvGunicorn("-c", "$HOME/c.py", "app:app"), cwd: "/app"},
		{name: "no working directory reads the root", argv: plain, files: map[string]string{"gunicorn.conf.py": uvConf}},
	})
}

// the checks of the environment are those of gunicorn: django and uvicorn are replaced with the same
// variables set
func TestSnapshotPyserverOtherServersWithTheSameEnvironment(t *testing.T) {
	env := []string{"GUNICORN_CMD_ARGS=--x", "UVICORN_ROOT_PATH=/x", "PORT=abc", "WEB_CONCURRENCY=4"}
	pyserverSnapshots(t, "pyserver-other", []pyserverScenario{
		{name: "django", argv: []string{"python3", "manage.py", "runserver"}, env: env},
		{name: "uvicorn", argv: []string{"uvicorn", "app:app", "--workers", "4"}, env: env},
		{name: "uvicorn with an option that is not known", argv: []string{"uvicorn", "app:app", "--workers", "4", "--header", "X-Token:hunter2"}},
	})
}
