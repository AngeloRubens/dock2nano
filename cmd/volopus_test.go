package cmd

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// volopusName converts a project with the variable k=v set and gives the name of its ops volume.
func volopusName(t *testing.T, head, k, v string) string {
	t.Helper()
	h := newHarness(t)
	h.dir = filepath.Join(h.dir, "docker") // the same folder name for every project
	h.write("compose.yaml", head+"services:\n  db:\n    image: db:1\n    volumes:\n      - dbdata:/var/lib/mysql\nvolumes:\n  dbdata:\n")
	h.env[k] = v
	h.haveAll("db:1")
	h.write("sys/var/lib/mysql/ibdata1", "data")
	sys := filepath.Join(h.dir, "sys")
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		return &observe.Result{Sysroot: sys, Program: "/usr/bin/app", Argv: []string{"/usr/bin/app"}, Made: []string{"/var/lib/mysql/ibdata1"}}, nil
	}
	h.mustRun(0, "convert", "--volumes")
	for n := range h.wrote[0].Services[0].Manifest.Mounts {
		return n
	}
	return ""
}

func TestVolOpusNameWithAVariable(t *testing.T) {
	a := volopusName(t, "name: ${PROJ}\n", "PROJ", "shop")
	b := volopusName(t, "name: ${PROJ}\n", "PROJ", "bank")
	if a != "" && a == b {
		t.Errorf("projects shop and bank share the ops volume %s", a)
	}
}

func TestVolOpusComposeProjectName(t *testing.T) {
	a := volopusName(t, "", "COMPOSE_PROJECT_NAME", "shop")
	b := volopusName(t, "", "COMPOSE_PROJECT_NAME", "bank")
	if a != "" && a == b {
		t.Errorf("projects shop and bank share the ops volume %s", a)
	}
}
