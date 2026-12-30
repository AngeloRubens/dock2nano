package output

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// fakeOps makes the file of a volume as "ops volume create" does, and records its arguments.
const fakeOps = `#!/bin/sh
printf '%s\n' "$*" >>"$OPS_HOME/calls"
[ -z "$FAKE_FAIL" ] || exit 1
[ -z "$FAKE_NOTHING" ] || exit 0
: >"$OPS_HOME/.ops/volumes/$3:0000-1111.raw"
`

type volumeRun struct {
	t                 *testing.T
	home, out, script string
	compose, sysroot  string
	plan              *plan.Plan
}

// newVolumeRun writes a plan of one service with one volume, under paths that a shell must not
// read as anything but paths.
func newVolumeRun(t *testing.T) *volumeRun {
	t.Helper()
	root := t.TempDir()
	r := &volumeRun{t: t, home: filepath.Join(root, "it's $(touch pwned) home"), out: filepath.Join(root, "out")}
	r.sysroot = filepath.Join(root, "sys")
	target := "/var/lib/a b';touch pwned;'`touch pwned`"
	data := filepath.Join(r.sysroot, target)
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.compose = filepath.Join(r.out, "compose.yaml")
	r.script = filepath.Join(r.out, plan.VolumeScriptName)
	r.plan = &plan.Plan{Arch: "amd64", KeepVolumes: true, Services: []plan.Service{{
		Name: "db", PackageName: "p_db", Sysroot: r.sysroot,
		Manifest: plan.Manifest{Program: "/bin/db", Mounts: map[string]string{"p_db-abc123": target}},
		Volumes:  []plan.Volume{{Name: "p_db-abc123", Target: target, Size: "1025m"}},
	}}}
	return r
}

func (r *volumeRun) write(force bool) []string {
	r.t.Helper()
	w, err := Write(r.plan, Options{OpsHome: r.home, ComposePath: r.compose, Force: force})
	if err != nil {
		r.t.Fatal(err)
	}
	return w
}

func (r *volumeRun) run(env ...string) (string, error) {
	r.t.Helper()
	if runtime.GOOS == "windows" {
		r.t.Skip("needs sh")
	}
	bin := r.t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ops"), []byte(fakeOps), 0o755); err != nil {
		r.t.Fatal(err)
	}
	cmd := exec.Command("sh", r.script)
	cmd.Dir = r.out
	// an OPS_HOME of the shell is not the one of the conversion: the script sets its own
	cmd.Env = append([]string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "OPS_HOME=/nonexistent"}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *volumeRun) calls() []string {
	b, _ := os.ReadFile(filepath.Join(r.home, "calls"))
	return strings.FieldsFunc(string(b), func(c rune) bool { return c == '\n' })
}

func (r *volumeRun) noInjection() {
	r.t.Helper()
	filepath.Walk(filepath.Dir(r.out), func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Name() == "pwned" {
			r.t.Errorf("a command of a name was run: %s", p)
		}
		return nil
	})
}

func (r *volumeRun) volumes() []string {
	m, _ := filepath.Glob(filepath.Join(r.home, ".ops", "volumes", "*"))
	return m
}

func TestVolumeScriptCreatesOnceAndKeeps(t *testing.T) {
	r := newVolumeRun(t)
	w := r.write(false)
	if len(w) == 0 || w[len(w)-1] != r.script {
		t.Fatalf("written = %v", w)
	}
	fi, err := os.Stat(r.script)
	if err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("script: %v %v", fi, err)
	}
	manifest, err := os.ReadFile(filepath.Join(r.home, ".ops", "local_packages", "amd64", "p_db", "package.manifest"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateManifestJSON(manifest); err != nil {
		t.Error(err)
	}
	if !strings.Contains(string(manifest), `"Mounts"`) {
		t.Errorf("manifest without Mounts: %s", manifest)
	}
	out, err := r.run()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	want := "volume create p_db-abc123 -d " + r.home + "/.ops/local_packages/amd64/p_db/sysroot" + r.plan.Services[0].Volumes[0].Target + " -s 1025m"
	if c := r.calls(); len(c) != 1 || c[0] != want {
		t.Fatalf("calls = %q, want %q", c, want)
	}
	vols := r.volumes()
	if len(vols) != 1 {
		t.Fatalf("volumes = %v", vols)
	}
	if err := os.WriteFile(vols[0], []byte("rows"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = r.run()
	if err != nil || !strings.Contains(out, "exists: it is kept") {
		t.Fatalf("second run: %v: %s", err, out)
	}
	if b, _ := os.ReadFile(vols[0]); string(b) != "rows" || len(r.calls()) != 1 || len(r.volumes()) != 1 {
		t.Errorf("the volume was touched: %q, calls %q, %v", b, r.calls(), r.volumes())
	}
	r.noInjection()
}

func TestVolumeScriptFailsLoudly(t *testing.T) {
	for name, c := range map[string]struct {
		env   string
		setup func(r *volumeRun)
		want  string
	}{
		"ops fails":         {env: "FAKE_FAIL=1", want: "ops volume create p_db-abc123 failed"},
		"ops makes nothing": {env: "FAKE_NOTHING=1", want: "has 0 volumes of that name"},
		"two volumes": {setup: func(r *volumeRun) {
			dir := filepath.Join(r.home, ".ops", "volumes")
			os.MkdirAll(dir, 0o755)
			for _, n := range []string{"p_db-abc123:1.raw", "p_db-abc123:2.raw"} {
				os.WriteFile(filepath.Join(dir, n), nil, 0o600)
			}
		}, want: "2 volumes are called"},
		"no seed": {setup: func(r *volumeRun) {
			os.RemoveAll(filepath.Join(r.home, ".ops", "local_packages"))
		}, want: "is not there"},
		"locked": {setup: func(r *volumeRun) {
			os.MkdirAll(filepath.Join(r.home, ".ops", "volumes", ".lock-p_db-abc123"), 0o755)
		}, want: "another run"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newVolumeRun(t)
			r.write(false)
			if c.setup != nil {
				c.setup(r)
			}
			env := []string{}
			if c.env != "" {
				env = append(env, c.env)
			}
			out, err := r.run(env...)
			if err == nil || !strings.Contains(out, c.want) {
				t.Fatalf("error %v, output %q, want %q", err, out, c.want)
			}
			if name != "locked" {
				if _, err := os.Stat(filepath.Join(r.home, ".ops", "volumes", ".lock-p_db-abc123")); err == nil {
					t.Error("the lock is left")
				}
			}
		})
	}
}

func TestVolumeScriptOfAnEarlierRun(t *testing.T) {
	r := newVolumeRun(t)
	r.write(false)
	// without force an existing script stops the run
	if _, err := Write(r.plan, Options{OpsHome: r.home + "2", ComposePath: filepath.Join(r.out, "other.yaml")}); err == nil || !strings.Contains(err.Error(), plan.VolumeScriptName) {
		t.Fatalf("error = %v", err)
	}
	again := newVolumeRun(t)
	r.plan.Services[0].Sysroot = again.sysroot
	r.plan.Services[0].Volumes, r.plan.Services[0].Manifest.Mounts = nil, nil
	w := r.write(true)
	if _, err := os.Stat(r.script); err == nil {
		t.Errorf("the script of the earlier run is left; %v", w)
	}
}

func TestVolumeScriptRefusesABadVolume(t *testing.T) {
	for name, v := range map[string]plan.Volume{
		"name":   {Name: "a b", Target: "/d", Size: "1m"},
		"size":   {Name: "a", Target: "/d", Size: "1m;x"},
		"target": {Name: "a", Target: "/d/../..", Size: "1m"},
	} {
		r := newVolumeRun(t)
		r.plan.Services[0].Volumes = []plan.Volume{v}
		if _, err := Write(r.plan, Options{OpsHome: r.home, ComposePath: r.compose}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
