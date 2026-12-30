package output

import (
	"fmt"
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

// ops takes every file whose name starts with NAME: as a volume of that name (GetVolumes)
func TestVolumeScriptCountsEveryFileOfTheName(t *testing.T) {
	r := newVolumeRun(t)
	r.write(false)
	dir := filepath.Join(r.home, ".ops", "volumes")
	os.MkdirAll(dir, 0o755)
	for _, n := range []string{"p_db-abc123:1.raw", "p_db-abc123:1.raw.bak"} {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600)
	}
	out, err := r.run()
	if err == nil || !strings.Contains(out, "out of that directory") {
		t.Errorf("error %v: %s", err, out)
	}
}

func TestVolumeScriptOfTheUserIsNotReplaced(t *testing.T) {
	for _, force := range []bool{true, false} {
		r := newVolumeRun(t)
		os.MkdirAll(r.out, 0o755)
		os.WriteFile(r.script, []byte("#!/bin/sh\necho mine\n"), 0o755)
		_, err := Write(r.plan, Options{OpsHome: r.home, ComposePath: r.compose, Force: force})
		if err == nil || !strings.Contains(err.Error(), "is not the volume script of this tool") {
			t.Errorf("force %v: error = %v", force, err)
		}
		if b, _ := os.ReadFile(r.script); !strings.Contains(string(b), "echo mine") {
			t.Errorf("force %v: the script of the user is gone", force)
		}
	}
}

func TestVolumeScriptChecksAllBeforeItCreates(t *testing.T) {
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
	if err == nil || !strings.Contains(out, "Nothing was changed") {
		t.Fatalf("error %v: %s", err, out)
	}
	if c := r.calls(); len(c) != 0 {
		t.Errorf("a volume was made before the check: %q", c)
	}
}

func TestVolumeScriptHasNoBrokenPipe(t *testing.T) {
	r := newVolumeRun(t)
	r.write(false)
	data := filepath.Join(r.home, ".ops", "local_packages", "amd64", "p_db", "sysroot") + r.plan.Services[0].Volumes[0].Target
	for i := 0; i < 3000; i++ {
		if err := os.WriteFile(filepath.Join(data, fmt.Sprintf("%0200d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// a shell that ignores SIGPIPE, as some CI runners do, makes find report the closed pipe
	text, err := os.ReadFile(r.script)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitN(string(text), "\n", 3)
	os.WriteFile(r.script, []byte(lines[0]+"\n"+lines[1]+"\ntrap '' PIPE\n"+lines[2]), 0o755)
	out, err := r.run()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if strings.Contains(out, "find:") {
		t.Errorf("noise of find: %.300s", out)
	}
}

func TestVolumeScriptWithoutPermission(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	r := newVolumeRun(t)
	r.write(false)
	dir := filepath.Join(r.home, ".ops", "volumes")
	os.MkdirAll(dir, 0o755)
	os.Chmod(dir, 0o555)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	out, err := r.run()
	if err == nil || !strings.Contains(out, "check that you can write in") || strings.Contains(out, "another run") {
		t.Errorf("error %v: %s", err, out)
	}
}

// ops takes a link whose target is not there as a volume of that name too
func TestVolumeScriptCountsADanglingLink(t *testing.T) {
	r := newVolumeRun(t)
	r.write(false)
	dir := filepath.Join(r.home, ".ops", "volumes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/not/mounted/db.raw", filepath.Join(dir, "p_db-abc123:1.raw")); err != nil {
		t.Skip(err)
	}
	out, _ := r.run()
	if c := r.calls(); len(c) != 0 {
		t.Errorf("a second volume was made beside the link: %q\n%s", c, out)
	}
}
