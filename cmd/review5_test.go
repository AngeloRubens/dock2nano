package cmd

import (
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// userEntrypoint is a script of the user called docker-entrypoint.sh that writes the configuration
// before it runs haproxy: it must not be replaced.
const userEntrypoint = "#!/bin/sh\nset -e\nenvsubst < /templates/haproxy.cfg.tpl > /usr/local/etc/haproxy/haproxy.cfg\nexec \"$@\"\n"

// ENTRYPOINT ["./docker-entrypoint.sh"] with WORKDIR /app runs /app/docker-entrypoint.sh, the script
// of the user. An image FROM haproxy also has the official script in /usr/local/bin, which is the
// one entrypointCandidates asks for (PATH directories joined with the base name), so the script of
// the user is never read and is replaced as if it were the official one.
func TestReview5RelativeEntrypointWithDirectory(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", WorkingDir: "/app", Entrypoint: []string{"./docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/usr/local/etc/haproxy/haproxy.cfg"}}
	files := map[string]string{}
	files["usr/local/bin/docker-entrypoint.sh"] = officialHaproxyEntrypoint
	files["app/docker-entrypoint.sh"] = userEntrypoint
	h := replacedHarnessWith(t, img, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/usr/local/etc/haproxy/haproxy.cfg"}, 0, "", files)
	h.mustRun(0, "convert")
	if len(h.observed) != 1 {
		t.Errorf("the entrypoint ./docker-entrypoint.sh (WORKDIR /app, a script of the user) was replaced after the official /usr/local/bin/docker-entrypoint.sh was read: %d observations\n%s", len(h.observed), h.stdout.String())
	}
}

// ENTRYPOINT ["docker-entrypoint.sh"] is looked up by docker in the PATH of the image. With
// PATH=/usr/bin:... the script of the user in /usr/bin runs, but the fixed order of entrypointDirs
// reads /usr/local/bin first.
func TestReview5EntrypointLookedUpInThePathOfTheImage(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Env: []string{"PATH=/usr/bin:/usr/local/bin:/bin"}, Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/usr/local/etc/haproxy/haproxy.cfg"}}
	files := map[string]string{}
	files["usr/local/bin/docker-entrypoint.sh"] = officialHaproxyEntrypoint
	files["usr/bin/docker-entrypoint.sh"] = userEntrypoint
	h := replacedHarnessWith(t, img, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/usr/local/etc/haproxy/haproxy.cfg"}, 0, "", files)
	h.mustRun(0, "convert")
	if len(h.observed) != 1 {
		t.Errorf("the entrypoint found first in the PATH of the image (/usr/bin, a script of the user) was replaced after /usr/local/bin was read: %d observations\n%s", len(h.observed), h.stdout.String())
	}
}
