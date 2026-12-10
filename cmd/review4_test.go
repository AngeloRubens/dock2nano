package cmd

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// Review round 4: the entrypoint of haproxy is replaced by its base name only. A script of the user
// that is also called docker-entrypoint.sh, and that writes the configuration before it runs
// haproxy, is replaced as if it were the script of the official image: the docs say the row
// replaces "a script that only starts the program".
func TestReviewHaproxyEntrypointOfTheUserWithTheSameName(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/usr/local/etc/haproxy/haproxy.cfg"}}
	files := map[string]string{
		"usr/local/bin/docker-entrypoint.sh": "#!/bin/sh\nset -e\nenvsubst < /templates/haproxy.cfg.tpl > /usr/local/etc/haproxy/haproxy.cfg\nexec \"$@\"\n",
	}
	h := replacedHarnessWith(t, img, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/usr/local/etc/haproxy/haproxy.cfg"}, 0, "", files)
	h.mustRun(0, "convert")
	if len(h.observed) != 1 {
		t.Errorf("the entrypoint script of the user (it writes the configuration) was replaced: %d observations, the second with the entrypoint %q\n%s", len(h.observed), *h.observed[len(h.observed)-1].Entrypoint, h.stdout.String())
	}
}

// Review round 4: the reader of the files of the image stops at 1 MiB without saying so, and the
// gunicorn configuration file is then read up to that point: "the last assignment counts" gives a
// bind that gunicorn does not use.
func TestReviewGunicornConfLargerThanTheLimit(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}}
	conf := "worker_class = \"uvicorn.workers.UvicornWorker\"\nbind = \"0.0.0.0:8000\"\n" + strings.Repeat("# padding\n", 110000) + "bind = \"0.0.0.0:9000\"\n"
	h := replacedHarnessWith(t, img, "/usr/local/bin/python3.12", []string{"python3.12", "/usr/local/bin/gunicorn", "-c", "gunicorn.conf.py", "app:app"}, 2, "/app", map[string]string{"app/gunicorn.conf.py": conf})
	h.mustRun(0, "convert")
	if len(h.observed) == 2 && strings.Contains(strings.Join(h.observed[1].Cmd, " "), "--port 8000") {
		t.Errorf("a bind cut off by the read limit is used: %q", h.observed[1].Cmd)
	}
}
