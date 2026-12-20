package trace

import "testing"

// TestShellNames pins which programs are taken for a shell: ShellCommand finds the -c command line
// of one, and Label calls it "<name> -c". A name added to or taken out of the set changes a case.
// The cases that are not shells include the other interpreters of launcher.go (node, nodejs), which
// are an interpreter but not a shell, and names that look like a shell.
func TestShellNames(t *testing.T) {
	shells := []string{"sh", "bash", "dash", "ash", "zsh", "ksh", "mksh"}
	for _, sh := range shells {
		for _, prog := range []string{"/bin/" + sh, "/usr/bin/" + sh} {
			got, ok := ShellCommand(prog, []string{sh, "-c", "run x"})
			if !ok || got != "run x" {
				t.Errorf("ShellCommand(%s) = %q, %v; want a shell", prog, got, ok)
			}
			if l := Label(prog, []string{sh, "-c", "run x"}); l != sh+" -c" {
				t.Errorf("Label(%s -c) = %q", prog, l)
			}
			if l := Label(prog, []string{sh, "run.sh"}); l != sh+" (script file)" {
				t.Errorf("Label(%s script) = %q", prog, l)
			}
		}
		// by argv[0] with another path, and as an applet of busybox
		if got, ok := ShellCommand("/opt/x", []string{sh, "-c", "a"}); !ok || got != "a" {
			t.Errorf("ShellCommand by argv[0] %s = %q, %v", sh, got, ok)
		}
		if got, ok := ShellCommand("/bin/busybox", []string{"busybox", sh, "-c", "a"}); !ok || got != "a" {
			t.Errorf("ShellCommand busybox %s = %q, %v", sh, got, ok)
		}
	}
	for _, not := range []string{"busybox", "fish", "csh", "tcsh", "rbash", "bsh", "pdksh", "ssh", "shell", "Bash", "SH", "node", "nodejs", "python", "env", "npm"} {
		if got, ok := ShellCommand("/bin/"+not, []string{not, "-c", "run x"}); ok {
			t.Errorf("ShellCommand(%s) = %q, true; it is not a shell", not, got)
		}
		if l := Label("/bin/"+not, []string{not, "-c", "run x"}); l == not+" -c" {
			t.Errorf("Label(%s -c) = %q; it is not a shell", not, l)
		}
	}
	if _, ok := ShellCommand("/bin/busybox", []string{"busybox", "fish", "-c", "a"}); ok {
		t.Errorf("busybox fish is not a shell")
	}
}
