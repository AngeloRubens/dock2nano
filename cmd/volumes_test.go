package cmd

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
)

func TestVolumesFlag(t *testing.T) {
	for _, flag := range []bool{true, false} {
		h := newHarness(t)
		h.write("compose.yaml", "name: demo\nservices:\n  db:\n    image: db:1\n    volumes:\n      - dbdata:/var/lib/mysql\n      - ${OTHER}:/var/lib/other\nvolumes:\n  dbdata:\n  other:\n")
		h.env["OTHER"] = "other"
		h.haveAll("db:1")
		sys := filepath.Join(h.dir, "sys")
		h.write("sys/var/lib/mysql/ibdata1", "data")
		h.write("sys/var/lib/other/f", "data")
		h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
			return &observe.Result{Sysroot: sys, Program: "/usr/bin/app", Argv: []string{"/usr/bin/app"}, Made: []string{"/var/lib/mysql/ibdata1", "/var/lib/other/f"}}, nil
		}
		args := []string{"convert"}
		if flag {
			args = append(args, "--volumes")
		}
		h.mustRun(0, args...)
		out := h.stdout.String()
		script := filepath.Join(h.dir, "create-volumes.sh")
		line := "sh " + script + "    (before ops compose up"
		if !flag {
			if strings.Contains(out, line) || h.genIn[0].KeepVolumes || h.wrote[0].Services[0].Volumes != nil {
				t.Errorf("without --volumes:\n%s", out)
			}
			continue
		}
		if i, j := strings.Index(out, line), strings.Index(out, "ops compose up -f"); i < 0 || i > j {
			t.Errorf("the script is not before ops compose up:\n%s", out)
		}
		if want := map[string]map[int]bool{"db": {1: true}}; !reflect.DeepEqual(h.genIn[0].VariableSources, want) {
			t.Errorf("VariableSources = %v", h.genIn[0].VariableSources)
		}
		if m := h.wrote[0].Services[0].Manifest.Mounts; len(m) != 1 {
			t.Errorf("Mounts = %v\n%s", m, out)
		}
		if !strings.Contains(out, "its source in the compose file holds a variable") {
			t.Errorf("the volume with a variable is not reported:\n%s", out)
		}
		if _, err := os.Stat(script); err == nil {
			t.Error("the fake writer made a file")
		}
	}
}

// volumeName converts a project of the folder "docker", whose compose file starts with head,
// with env set and, when dotenv is not empty, a .env beside the file. It gives the name of the
// ops volume ("" when none is kept) and the output.
func volumeName(t *testing.T, head, dotenv string, env map[string]string) (string, string) {
	t.Helper()
	h := newHarness(t)
	h.dir = filepath.Join(h.dir, "docker") // the same folder name for every project
	h.write("compose.yaml", head+"services:\n  db:\n    image: db:1\n    volumes:\n      - dbdata:/var/lib/mysql\nvolumes:\n  dbdata:\n")
	if dotenv != "" {
		h.write(".env", dotenv)
	}
	for k, v := range env {
		h.env[k] = v
	}
	h.haveAll("db:1")
	h.write("sys/var/lib/mysql/ibdata1", "data")
	sys := filepath.Join(h.dir, "sys")
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		if want := []string{"/var/lib/mysql"}; !reflect.DeepEqual(o.CarryRenamed, want) {
			t.Errorf("CarryRenamed = %v, want %v", o.CarryRenamed, want)
		}
		return &observe.Result{Sysroot: sys, Program: "/usr/bin/app", Argv: []string{"/usr/bin/app"}, Made: []string{"/var/lib/mysql/ibdata1"}}, nil
	}
	h.mustRun(0, "convert", "--volumes")
	out := h.stdout.String() + h.stderr.String()
	for n := range h.wrote[0].Services[0].Manifest.Mounts {
		return n, out
	}
	return "", out
}

func TestVolumeNameFollowsTheProjectNameOfCompose(t *testing.T) {
	for label, c := range map[string]struct {
		head, dotenv string
		env          map[string]string
		project      string
	}{
		"folder":            {project: "docker"},
		"name":              {head: "name: shop\n", project: "shop"},
		"name variable":     {head: "name: ${PROJ}\n", env: map[string]string{"PROJ": "bank"}, project: "bank"},
		"name default":      {head: "name: ${PROJ:-mail}\n", project: "mail"},
		"name from .env":    {head: "name: ${PROJ}\n", dotenv: "PROJ=wiki\n", project: "wiki"},
		"environment":       {head: "name: shop\n", env: map[string]string{"COMPOSE_PROJECT_NAME": "bank"}, project: "bank"},
		".env":              {head: "name: shop\n", dotenv: "COMPOSE_PROJECT_NAME=wiki\n", project: "wiki"},
		"environment first": {dotenv: "COMPOSE_PROJECT_NAME=wiki\n", env: map[string]string{"COMPOSE_PROJECT_NAME": "bank"}, project: "bank"},
	} {
		t.Run(label, func(t *testing.T) {
			name, out := volumeName(t, c.head, c.dotenv, c.env)
			if !strings.HasPrefix(name, c.project+"_dbdata-") {
				t.Errorf("name = %q, want the project %s", name, c.project)
			}
			if !strings.Contains(out, "the project name is "+c.project+" (from ") {
				t.Errorf("the name used is not printed:\n%s", out)
			}
		})
	}
}

func TestVolumeNotKeptWithoutAProjectName(t *testing.T) {
	for label, c := range map[string]struct {
		head, dotenv string
		env          map[string]string
	}{
		"name unset":    {head: "name: ${NOPE_PROJ}\n"},
		".env unset":    {dotenv: "COMPOSE_PROJECT_NAME=${NOPE_PROJ}\n"},
		".env broken":   {dotenv: "this is not an entry\n"},
		"env files":     {env: map[string]string{"COMPOSE_ENV_FILES": "prod.env"}},
		"name mistaken": {head: "name: ${}\n"},
	} {
		t.Run(label, func(t *testing.T) {
			name, out := volumeName(t, c.head, c.dotenv, c.env)
			if name != "" || !strings.Contains(out, "cannot be determined") {
				t.Errorf("name = %q\n%s", name, out)
			}
		})
	}
}
