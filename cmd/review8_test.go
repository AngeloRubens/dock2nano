package cmd

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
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

// gunicornRun runs the harness for a gunicorn image with the environment env (the observed
// program has it too), and gives the command of the second observation (nil when it was not
// replaced) and what was printed.
func gunicornRun(t *testing.T, env []string, args ...string) ([]string, string) {
	t.Helper()
	return gunicornRunIn(t, "", env, args...)
}

// gunicornRunIn is gunicornRun with the working directory that observe reports.
func gunicornRunIn(t *testing.T, cwd string, env []string, args ...string) ([]string, string) {
	t.Helper()
	argv := append([]string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker"}, args...)
	img := &docker.ImageConfig{Architecture: "amd64", Env: env, Cmd: argv}
	h := replacedHarnessWith(t, img, "/usr/local/bin/python3.12", argv, 2, cwd, nil)
	inner := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		res, err := inner(ctx, o)
		if res != nil {
			res.Env = append(res.Env, env...)
		}
		return res, err
	}
	h.mustRun(0, "convert")
	var cmd []string
	if len(h.observed) > 1 {
		cmd = h.observed[len(h.observed)-1].Cmd
	}
	return cmd, h.stdout.String()
}

// the bind that was not found in the command line is said to be assumed, with the port that
// gunicorn takes from PORT; a PORT that is not a port number withholds
func TestGunicornAssumedBindIsReported(t *testing.T) {
	cmd, out := gunicornRun(t, []string{"PORT=5000"}, "app:app")
	if !slices.Contains(cmd, "5000") || !strings.Contains(out, "the bind was assumed 0.0.0.0:5000") {
		t.Errorf("PORT=5000: %q\n%s", cmd, out)
	}
	cmd, out = gunicornRun(t, nil, "app:app")
	if !slices.Contains(cmd, "8000") || !strings.Contains(out, "gunicorn's default is 127.0.0.1:8000, loopback only") || !strings.Contains(out, "binds 0.0.0.0:8000 so that other services can reach it") {
		t.Errorf("no PORT: %q\n%s", cmd, out)
	}
	for _, port := range []string{"abc", "0", "70000", "05000", "", " 5000", "\uff15\uff10\uff10\uff10"} {
		cmd, out = gunicornRun(t, []string{"PORT=" + port}, "app:app")
		if cmd != nil || !strings.Contains(out, "PORT (empty or not a port number") {
			t.Errorf("PORT=%s: %q\n%s", port, cmd, out)
		}
	}
	// a name that is given twice has its first value, as in Python
	cmd, _ = gunicornRun(t, []string{"PORT=abc", "PORT=5000"}, "app:app")
	if cmd != nil {
		t.Errorf("PORT twice, the first is not a port: %q", cmd)
	}
	cmd, _ = gunicornRun(t, []string{"PORT=5000", "PORT="}, "app:app")
	if !slices.Contains(cmd, "5000") {
		t.Errorf("PORT twice, the first is valid: %q", cmd)
	}
	// a bind on the command line wins over PORT
	cmd, _ = gunicornRun(t, []string{"PORT=5000"}, "-b", "0.0.0.0:9000", "app:app")
	if !slices.Contains(cmd, "9000") || slices.Contains(cmd, "5000") {
		t.Errorf("-b and PORT: %q", cmd)
	}
}

// WEB_CONCURRENCY is said to be left out; any UVICORN_ variable withholds, with its name and not its value
func TestGunicornEnvironmentThatTheReplacementReadsOrDrops(t *testing.T) {
	cmd, out := gunicornRun(t, []string{"WEB_CONCURRENCY=4"}, "-b", ":80", "app:app")
	if cmd == nil || !strings.Contains(out, "WEB_CONCURRENCY in the environment") {
		t.Errorf("WEB_CONCURRENCY: %q\n%s", cmd, out)
	}
	cmd, out = gunicornRun(t, []string{"UVICORN_SSL_CERTFILE=/secret/c.pem"}, "-b", ":80", "app:app")
	if cmd != nil || !strings.Contains(out, "UVICORN_SSL_CERTFILE") || strings.Contains(out, "/secret/c.pem") {
		t.Errorf("UVICORN_SSL_CERTFILE: %q\n%s", cmd, out)
	}
}

// the readers follow one convention: nil is a missing file, an empty slice that is not nil is a
// file that is there and was not read
func TestFileReadersFollowTheConvention(t *testing.T) {
	read := imageReader(map[string]observe.ImageFile{
		"/a": {Why: "it is not a regular file"},
		"/b": {Data: []byte("x")},
	})
	if d, ok := read("/a"); ok || d == nil {
		t.Errorf("unreadable: data nil %v, ok %v", d == nil, ok)
	}
	if d, ok := read("/missing"); ok || d != nil {
		t.Errorf("missing: %q, %v", d, ok)
	}
	if d, ok := read("/b"); !ok || string(d) != "x" {
		t.Errorf("read: %q, %v", d, ok)
	}
	if d, ok := sysrootReader(filepath.Join(t.TempDir(), "no-such-sysroot"))("/app/x"); ok || d == nil {
		t.Errorf("a sysroot that cannot be opened: data nil %v, ok %v", d == nil, ok)
	}
}

// docker looks the entrypoint up with the working_dir and the PATH of the service
func TestEntrypointCandidatesUseTheServiceWorkingDirAndPath(t *testing.T) {
	img := &docker.ImageConfig{WorkingDir: "/app", Env: []string{"PATH=/usr/bin", "A=1"}, Entrypoint: []string{"docker-entrypoint.sh"}}
	eff := effectiveImage(img, "/srv", []string{"PATH=:/opt/bin", "B=2"})
	got := entrypointCandidates(eff)
	if !slices.Equal(got, []string{"/srv/docker-entrypoint.sh", "/opt/bin/docker-entrypoint.sh"}) {
		t.Errorf("candidates %q", got)
	}
	if img.WorkingDir != "/app" || !slices.Equal(img.Env, []string{"PATH=/usr/bin", "A=1"}) {
		t.Errorf("the image was changed: %+v", img)
	}
	if got := entrypointCandidates(effectiveImage(img, "", nil)); !slices.Equal(got, []string{"/usr/bin/docker-entrypoint.sh"}) {
		t.Errorf("no change: %q", got)
	}
}

// gunicorn --chdir changes the working directory, uvicorn --app-dir does not: the command is
// applied only when the directory is the one observe saw, and is withheld, with the directory
// named, when it is another one; a relative --chdir is read from the observed directory
func TestGunicornChdirMustBeTheWorkingDirectory(t *testing.T) {
	cmd, out := gunicornRunIn(t, "/app", nil, "-b", ":80", "--chdir", "/app", "app:app")
	if !slices.Contains(cmd, "--app-dir") {
		t.Errorf("--chdir equal to the working directory: %q\n%s", cmd, out)
	}
	cmd, _ = gunicornRunIn(t, "/app", nil, "-b", ":80", "--chdir", "/app/", "app:app")
	if cmd == nil {
		t.Errorf("--chdir /app/ with the working directory /app: %q", cmd)
	}
	cmd, _ = gunicornRunIn(t, "/app", nil, "-b", ":80", "--chdir", ".", "app:app")
	if cmd == nil {
		t.Errorf("--chdir . with the working directory /app: %q", cmd)
	}
	for _, c := range []struct{ cwd, dir string }{{"/app", "/srv/app"}, {"/app", "src"}, {"", "/app"}} {
		cmd, out = gunicornRunIn(t, c.cwd, nil, "-b", ":80", "--chdir", c.dir, "app:app")
		if cmd != nil || !strings.Contains(out, "gunicorn changes the working directory to it") || !strings.Contains(out, c.dir) {
			t.Errorf("--chdir %s in %q: %q\n%s", c.dir, c.cwd, cmd, out)
		}
	}
}
