package gen

import "testing"

func TestR2StartFileForms(t *testing.T) {
	for name, argv := range map[string][]string{
		"class path": {"java", "-cp", "/usr/lib/a.jar:/var/lib/mysql/b.jar", "Main"},
		"joined":     {"app", "-c/var/lib/mysql/b.jar"},
	} {
		t.Run(name, func(t *testing.T) {
			in, _, obs := volumeInput(t)
			obs.Argv = argv
			put(t, obs.Sysroot, "var/lib/mysql/b.jar")
			if m := mustGen(t, in).Services[0].Manifest.Mounts; len(m) != 0 {
				t.Errorf("kept: %v", m)
			}
		})
	}
}
