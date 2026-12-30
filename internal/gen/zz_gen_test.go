package gen

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/hub"
)

func probeRoot(t *testing.T, files ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, f := range files {
		p := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// a JDK 17 program with an application jar named lib/rt.jar is not a JDK 8
func TestProbeAppLibRtJar(t *testing.T) {
	in := passedOverInput(t)
	in.Services["web"].Observed.Sysroot = probeRoot(t, "opt/java/openjdk/lib/modules", "opt/java/openjdk/lib/server/libjvm.so", "app/lib/rt.jar")
	if got, has := mustGen(t, in).Services[0].Manifest.ManifestPassthrough["uname"]; has {
		t.Errorf("FALSEPOSITIVE uname = %v", got)
	}
}

// docs/limits.md: "A package of the hub used whole is not looked at."
func TestProbeHubWhole(t *testing.T) {
	db := svc("db")
	in := newInput(&fake{}, db)
	obs := hubWholeObs()
	obs.Sysroot = probeRoot(t, "jre/lib/rt.jar")
	items := ApplyHubWhole(hubWholeUse(hub.Exact, "16.2", "16.2"), obs)
	in.Services["db"] = ServiceInput{Observed: obs, HubWhole: true, HubItems: items}
	if got, has := mustGen(t, in).Services[0].Manifest.ManifestPassthrough["uname"]; has {
		t.Errorf("HUBWHOLE uname = %v", got)
	}
}

// the other keys stay, and the service after it gets nothing
func TestProbeMergeOfKeys(t *testing.T) {
	db, web := svc("db"), svc("web")
	web.DependsOn = []compose.Dependency{{Service: "db"}}
	in := newInput(&fake{}, db, web)
	in.Services["web"].Observed.Sysroot = probeRoot(t, "opt/java/openjdk/lib/rt.jar")
	in.Services["web"].Observed.UID, in.Services["web"].Observed.GID = 5, 6
	p := mustGen(t, in)
	for _, s := range p.Services {
		t.Logf("%s %v", s.Name, s.Manifest.ManifestPassthrough)
	}
	m := p.Services[1].Manifest.ManifestPassthrough
	if m["uname"] == nil || m["uid"] != "5" || m["gid"] != "6" || m["exec_wait_for_ip4_secs"] != "30" || m["cwd"] != "/" {
		t.Errorf("KEYS %v", m)
	}
	if _, has := p.Services[0].Manifest.ManifestPassthrough["uname"]; has {
		t.Error("KEYS db has uname")
	}
}
