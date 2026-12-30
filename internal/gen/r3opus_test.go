package gen

import "testing"

func TestR3OpusWildcardClassPath(t *testing.T) {
	in, _, obs := volumeInput(t)
	obs.Argv = []string{"java", "-cp", "/var/lib/mysql/*", "Main"}
	put(t, obs.Sysroot, "var/lib/mysql/b.jar")
	if m := mustGen(t, in).Services[0].Manifest.Mounts; len(m) != 0 {
		t.Errorf("kept: %v", m)
	}
}
