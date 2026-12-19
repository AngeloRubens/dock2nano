package observe

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// A shell form CMD runs npm start, and npm runs the shell script /app/run.sh, which runs java.
// The first choice passes over the shell and the launcher npm and takes the script; the second
// round, below the script, passes over the script and takes java. The final list names what both
// rounds passed over, the first round's entries first, each once.
func TestReplacedScriptBehindALauncherKeepsWhatTheFirstRoundPassedOver(t *testing.T) {
	s := newScene(t)
	tr := strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/bin/sh", ["sh", "-c", "npm start"]`, 1)
	s.d.traceTxt = tr +
		`11 execve("/usr/local/bin/node", ["node", "/usr/local/bin/npm", "start"], 0x7ffd /* 4 vars */) = 0` + "\n" +
		"11 clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 13\n" +
		`13 execve("/app/run.sh", ["/app/run.sh"], 0x7ffd /* 4 vars */) = 0` + "\n" +
		"13 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 14\n" +
		`14 execve("/usr/bin/java", ["java", "-jar", "x.jar"], 0x7ffd /* 3 vars */) = 0` + "\n"
	s.d.files["/app/run.sh"] = entry{data: "#!/bin/sh\n", mode: 0755}
	s.d.files["/usr/bin/java"] = entry{data: "java", mode: 0755}
	s.d.exec["cat /proc/13/cmdline"] = "/bin/sh\x00/app/run.sh\x00"
	s.d.exec["readlink /proc/13/exe"] = "/bin/sh\n"
	s.d.exec["cat /proc/14/cmdline"] = "java\x00-jar\x00x.jar\x00"
	s.d.exec["cat /proc/14/environ"] = "A=1\x00"
	s.d.exec["readlink /proc/14/cwd"] = "/srv\n"
	s.d.exec["readlink /proc/14/exe"] = "/usr/bin/java\n"
	s.d.exec["cat /proc/14/status"] = statusText(999, 999)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/bin/java")
	first := []string{"sh -c", `npm (script "start")`}
	if len(res.PassedOver) < 3 || !slices.Equal(res.PassedOver[:2], first) || !slices.Contains(res.PassedOver, "run.sh") {
		t.Errorf("PassedOver %q: want %q first, then run.sh", res.PassedOver, first)
	}
	seen := map[string]bool{}
	for _, l := range res.PassedOver {
		if seen[l] {
			t.Errorf("PassedOver names %q twice: %q", l, res.PassedOver)
		}
		seen[l] = true
	}
}
