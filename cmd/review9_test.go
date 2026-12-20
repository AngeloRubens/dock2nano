package cmd

import (
	"slices"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// gunicorn 23.0.0 binds 127.0.0.1:8000 when no bind is given and PORT is not in the environment
// (config.py, class Bind: default = ['127.0.0.1:8000']; checked under CPython with the Config of
// gunicorn 23.0.0). The report says the command binds "0.0.0.0:8000 (the default of gunicorn)":
// the default is another address, which no other container can reach, and the command makes the
// server reachable from every interface without saying that it changed the address.
func TestGunicornDefaultBindIsLoopback(t *testing.T) {
	_, out := gunicornRun(t, nil, "app:app")
	if strings.Contains(out, "0.0.0.0:8000 (the default of gunicorn)") || !strings.Contains(out, "127.0.0.1:8000") {
		t.Errorf("the report does not say that the default bind of gunicorn is 127.0.0.1:8000:\n%s", out)
	}
}

// docker looks the entrypoint up with the PATH of the service (environment: of the compose file).
// A script of the user that has the name of the official one, in a directory that comes first in
// that PATH, is the one docker runs: the row must not replace it because the official script is
// found later in the PATH of the image. The whole conversion is run: both the files observe is
// asked to read (prepare) and the script that is judged (startModeStep) follow the service.
func TestEntrypointLookupUsesTheServicePathInTheWholeConversion(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}}
	files := map[string]string{
		"custom/bin/docker-entrypoint.sh":    "#!/bin/sh\nset -e\nchown haproxy /data\nexec \"$@\"\n",
		"usr/local/bin/docker-entrypoint.sh": officialHaproxyEntrypoint,
	}
	h := replacedHarnessWith(t, img, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "", files)
	h.write("compose.yaml", "services:\n  web:\n    image: app:1\n    environment:\n      PATH: /custom/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\n")
	h.mustRun(0, "convert")
	out := h.stdout.String()
	if len(h.observed) != 1 {
		t.Errorf("the entrypoint script of the user (first in the PATH of the service) was replaced: %d observations\n%s", len(h.observed), out)
	}
	if !strings.Contains(out, "/custom/bin/docker-entrypoint.sh of the image does more than start the program") {
		t.Errorf("the report does not name the script of the user:\n%s", out)
	}
}

// gunicorn --chdir DIR changes the working directory of the process to DIR (Application.chdir:
// os.chdir, then sys.path); uvicorn --app-dir DIR only puts DIR in sys.path. When the start mode
// is applied, the report says "--chdir, carried as --app-dir" and not that the working directory
// stays the one of the image: relative paths of the application (static files, templates) are
// read from another directory. The note of the suggestion (gen singleProcessNote) says it; the
// applied start mode does not.
func TestGunicornChdirAppliedSaysTheWorkingDirectory(t *testing.T) {
	cmd, out := gunicornRun(t, nil, "-b", "0.0.0.0:8000", "--chdir", "/srv/app", "app:app")
	if slices.Contains(cmd, "--app-dir") && !strings.Contains(out, "does not change the working directory") {
		t.Errorf("the command %q runs in another working directory than gunicorn --chdir, and the report does not say so:\n%s", cmd, out)
	}
}
