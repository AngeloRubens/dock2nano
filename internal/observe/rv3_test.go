package observe

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// Review round 3. A script that is replaced and whose process ran something before it became the
// script ("sh -c 'mkdir -p /x && exec /app/entry.sh'", or /__cacert_entrypoint.sh that executes
// standalone.sh in the wildfly image), with no init or launcher in front of it: the first choice
// records nothing (it records only when a launcher was passed over), and the second keeps only the
// script. When the report names the script as passed over, it must also name the outer shell that
// became the script (the note says "outermost first") and the mkdir that shell ran.
func TestRv3AReplacedScriptWithNoLauncherInFrontKeepsWhatItsProcessRanBefore(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = `2 execve("/bin/sh", ["sh", "-c", "mkdir -p /x && exec /app/entry.sh"], 0x7ffd /* 5 vars */) = 0
2 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 3
3 execve("/bin/mkdir", ["mkdir", "-p", "/x"], 0x7ffd /* 5 vars */) = 0
3 +++ exited with 0 +++
2 execve("/app/entry.sh", ["/app/entry.sh"], 0x7ffd /* 5 vars */) = 0
2 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 4
4 execve("/usr/bin/java", ["java", "-jar", "x.jar"], 0x7ffd /* 3 vars */) = 0
`
	s.d.files["/bin/mkdir"] = entry{data: "mkdir", mode: 0755}
	s.d.files["/app/entry.sh"] = entry{data: "#!/bin/sh\n", mode: 0755}
	s.d.files["/usr/bin/java"] = entry{data: "java", mode: 0755}
	s.d.exec["cat /proc/2/cmdline"] = "/bin/sh\x00/app/entry.sh\x00"
	s.d.exec["readlink /proc/2/exe"] = "/bin/sh\n"
	s.d.exec["cat /proc/4/cmdline"] = "java\x00-jar\x00x.jar\x00"
	s.d.exec["cat /proc/4/environ"] = "A=1\x00"
	s.d.exec["readlink /proc/4/cwd"] = "/srv\n"
	s.d.exec["readlink /proc/4/exe"] = "/usr/bin/java\n"
	s.d.exec["cat /proc/4/status"] = statusText(999, 999)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.PassedOver, "entry.sh") {
		// the script was kept (the base): nothing is said to be passed over, which is consistent
		return
	}
	if !slices.Contains(res.PassedOver, "sh -c") {
		t.Errorf("program %s: PassedOver %q names the script but not the outer shell that became it", res.Program, res.PassedOver)
	}
	said := false
	for _, l := range res.NotRun {
		if strings.HasPrefix(l, "mkdir") {
			said = true
		}
	}
	if !said {
		t.Errorf("program %s: the mkdir the process of the script ran is not said: NotRun %q", res.Program, res.NotRun)
	}
}
