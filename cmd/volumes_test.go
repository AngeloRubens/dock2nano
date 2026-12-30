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
