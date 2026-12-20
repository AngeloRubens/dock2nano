package trace

import (
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/catalog"
)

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

// TestShellsOfTheInterpreterMapAreTheGroup keeps two copies of the shells equal: the local map
// interpreters (node, nodejs and the shells) and the group interpreters.shells of the catalog.
// launcherRaw treats every interpreter other than node and nodejs as a shell, so a shell that is in
// the map and not in the group (or the reverse) would be a launcher shell for one function and not
// for another. The map can be derived from the group in a later step.
func TestShellsOfTheInterpreterMapAreTheGroup(t *testing.T) {
	fromMap := map[string]bool{}
	for n := range interpreters {
		if n != "node" && n != "nodejs" {
			fromMap[n] = true
		}
	}
	group := map[string]bool{}
	for _, n := range catalog.Default().MustNames("interpreters.shells") {
		group[n] = true
	}
	for n := range fromMap {
		if !group[n] {
			t.Errorf("%s is a shell of the map interpreters and is not in the group interpreters.shells", n)
		}
	}
	for n := range group {
		if !fromMap[n] {
			t.Errorf("%s is in the group interpreters.shells and is not a shell of the map interpreters", n)
		}
	}
	if !interpreters["node"] || !interpreters["nodejs"] {
		t.Errorf("node and nodejs are interpreters of the map")
	}
}

// TestLauncherThroughEveryShellOfTheMap shows what Launcher does with each shell of the map: a
// command line (-c) that is a launcher is one, and a compound one is not.
func TestLauncherThroughEveryShellOfTheMap(t *testing.T) {
	for n := range interpreters {
		if n == "node" || n == "nodejs" {
			continue
		}
		name, rest, ok := Launcher("/bin/"+n, []string{n, "-c", "exec npm start"})
		if !ok || name != "npm" || len(rest) != 1 || rest[0] != "start" {
			t.Errorf("Launcher(%s -c) = %q %v %v; want npm [start]", n, name, rest, ok)
		}
		if _, _, ok := Launcher("/bin/"+n, []string{n, "-c", "npm start && x"}); ok {
			t.Errorf("Launcher(%s -c compound) is a launcher", n)
		}
	}
}
