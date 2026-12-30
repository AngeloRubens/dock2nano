package cmd

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
)

type r2Case struct {
	files map[string]string
	env   map[string]string
	flags []string
}

const r2Base = "services:\n  db:\n    image: db:1\n    volumes:\n      - dbdata:/var/lib/mysql\nvolumes:\n  dbdata:\n"

func r2Run(t *testing.T, folder string, c r2Case) (string, string, string) {
	t.Helper()
	h := newHarness(t)
	h.dir = filepath.Join(h.dir, folder)
	for n, s := range c.files {
		h.write(n, s)
	}
	for k, v := range c.env {
		h.env[k] = v
	}
	h.haveAll("db:1")
	h.write("sys/var/lib/mysql/ibdata1", "data")
	sys := filepath.Join(h.dir, "sys")
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		return &observe.Result{Sysroot: sys, Program: "/usr/bin/app", Argv: []string{"/usr/bin/app"}, Made: []string{"/var/lib/mysql/ibdata1"}}, nil
	}
	h.mustRun(0, append([]string{"convert"}, c.flags...)...)
	out := h.stdout.String() + h.stderr.String()
	for n := range h.wrote[0].Services[0].Manifest.Mounts {
		return n, h.wrote[0].Services[0].PackageName, out
	}
	return "", h.wrote[0].Services[0].PackageName, out
}

func TestR2TwoProjects(t *testing.T) {
	v := []string{"--volumes"}
	two := func(a, b map[string]string) {
		t.Helper()
		x, _, _ := r2Run(t, "docker", r2Case{files: a, flags: v})
		y, _, _ := r2Run(t, "docker", r2Case{files: b, flags: v})
		if x != "" && x == y {
			t.Errorf("two projects of docker compose share the ops volume %s", x)
		}
	}
	t.Run("override name", func(t *testing.T) {
		two(map[string]string{"compose.yaml": r2Base, "compose.override.yaml": "name: shop\n"},
			map[string]string{"compose.yaml": r2Base, "compose.override.yaml": "name: bank\n"})
	})
	t.Run("COMPOSE_FILE", func(t *testing.T) {
		two(map[string]string{"compose.yaml": r2Base, ".env": "COMPOSE_FILE=compose.yaml:x.yaml\n", "x.yaml": "name: shop\n"},
			map[string]string{"compose.yaml": r2Base, ".env": "COMPOSE_FILE=compose.yaml:x.yaml\n", "x.yaml": "name: bank\n"})
	})
}

func TestR2OverrideSharesTheVolume(t *testing.T) {
	n, _, out := r2Run(t, "docker", r2Case{flags: []string{"--volumes"}, files: map[string]string{
		"compose.yaml":          r2Base,
		"compose.override.yaml": "services:\n  web:\n    image: web:1\n    volumes: [dbdata:/x]\n",
	}})
	if n != "" || !strings.Contains(out, "override") {
		t.Errorf("kept as %q, override not mentioned", n)
	}
}

func TestR2SameProject(t *testing.T) {
	v := []string{"--volumes"}
	get := func(name string) string {
		n, _, _ := r2Run(t, "docker", r2Case{files: map[string]string{"compose.yaml": "name: " + name + "\n" + r2Base}, flags: v})
		return n
	}
	for a, b := range map[string]string{"Demo": "demo", "my.app": "myapp"} {
		if x, y := get(a), get(b); x != y {
			t.Errorf("%s and %s are one project in docker compose, volumes %s and %s", a, b, x, y)
		}
	}
}

func TestR2DisableEnvFile(t *testing.T) {
	n, _, _ := r2Run(t, "docker", r2Case{files: map[string]string{"compose.yaml": r2Base, ".env": "COMPOSE_PROJECT_NAME=wiki\n"}, env: map[string]string{"COMPOSE_DISABLE_ENV_FILE": "1"}, flags: []string{"--volumes"}})
	if strings.HasPrefix(n, "wiki") {
		t.Errorf("name %s", n)
	}
}

func TestR2EmptyVariableAndEnvFiles(t *testing.T) {
	n, _, _ := r2Run(t, "docker", r2Case{files: map[string]string{"compose.yaml": "name: ${P:-mail}\n" + r2Base}, env: map[string]string{"COMPOSE_PROJECT_NAME": "", "COMPOSE_ENV_FILES": "prod.env"}, flags: []string{"--volumes"}})
	if n != "" {
		t.Errorf("name %s", n)
	}
}

// must pass: without the flag the variables of the project name change nothing
func TestR2WithoutTheFlag(t *testing.T) {
	_, plain, a := r2Run(t, "docker", r2Case{files: map[string]string{"compose.yaml": r2Base}})
	_, set, b := r2Run(t, "docker", r2Case{files: map[string]string{"compose.yaml": r2Base, ".env": "COMPOSE_PROJECT_NAME=wiki\n"}, env: map[string]string{"COMPOSE_PROJECT_NAME": "bank", "COMPOSE_ENV_FILES": "x"}})
	if plain != set || strings.Contains(a+b, "project name") {
		t.Errorf("%s, %s\n%s\n%s", plain, set, a, b)
	}
}
