package output

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// ops takes every file whose name starts with NAME: as a volume of that name (GetVolumes)
func TestVolOpusBackupBesideTheVolume(t *testing.T) {
	r := newVolumeRun(t)
	r.write(false)
	dir := filepath.Join(r.home, ".ops", "volumes")
	os.MkdirAll(dir, 0o755)
	for _, n := range []string{"p_db-abc123:1.raw", "p_db-abc123:1.raw.bak"} {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600)
	}
	if out, err := r.run(); err == nil {
		t.Errorf("the script says that all is well, ops compose up says ambiguous: %s", out)
	}
}

func TestVolOpusForceKeepsAScriptOfTheUser(t *testing.T) {
	r := newVolumeRun(t)
	os.MkdirAll(r.out, 0o755)
	os.WriteFile(r.script, []byte("#!/bin/sh\necho mine\n"), 0o755)
	Write(r.plan, Options{OpsHome: r.home, ComposePath: r.compose, Force: true})
	found := false
	m, _ := filepath.Glob(filepath.Join(r.out, "*"))
	h, _ := filepath.Glob(filepath.Join(r.out, ".*"))
	for _, f := range append(m, h...) {
		b, _ := os.ReadFile(f)
		found = found || strings.Contains(string(b), "echo mine")
	}
	if !found {
		t.Error("create-volumes.sh of the user is gone")
	}
}

func TestVolOpusNothingWasChanged(t *testing.T) {
	r := newVolumeRun(t)
	v := r.plan.Services[0].Volumes[0]
	r.plan.Services[0].Volumes = append(r.plan.Services[0].Volumes, plan.Volume{Name: "p_two-abc123", Target: v.Target, Size: "1m"})
	r.write(false)
	dir := filepath.Join(r.home, ".ops", "volumes")
	os.MkdirAll(dir, 0o755)
	for _, n := range []string{"p_two-abc123:1.raw", "p_two-abc123:2.raw"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o600)
	}
	out, err := r.run()
	if err == nil || (strings.Contains(out, " created from ") && strings.Contains(out, "Nothing was changed")) {
		t.Errorf("a volume was made and the message says nothing was: %v %s", err, out)
	}
}
