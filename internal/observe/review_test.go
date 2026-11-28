package observe

import (
	"context"
	"strings"
	"testing"
)

// A shell script chosen beside a worker under an outer shell is replaced: what replaces it must be
// the process the script ran (java), never the worker the outer shell started beside it.
func TestReviewAReplacedScriptIsReplacedByAProcessItRan(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = `10 execve("/bin/sh", ["sh", "-c", "/app/worker & /app/helper.sh"], 0x7ffd /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 13
13 execve("/app/worker", ["/app/worker"], 0x7ffd /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 11
11 execve("/app/helper.sh", ["/app/helper.sh"], 0x7ffd /* 5 vars */) = 0
11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 12
12 execve("/usr/bin/java", ["java", "-jar", "x.jar"], 0x7ffd /* 3 vars */) = 0
12 openat(AT_FDCWD, "/etc/app.conf", O_RDONLY) = 3
13 openat(AT_FDCWD, "/etc/app.conf", O_RDONLY) = 3
`
	s.d.files["/app/helper.sh"] = entry{data: "#!/bin/sh\n", mode: 0755}
	s.d.files["/app/worker"] = entry{data: "worker", mode: 0755}
	s.d.files["/usr/bin/java"] = entry{data: "java", mode: 0755}
	s.d.exec["cat /proc/11/cmdline"] = "/bin/sh\x00/app/helper.sh\x00"
	s.d.exec["readlink /proc/11/exe"] = "/bin/sh\n"
	for pid, cmd := range map[string]string{"12": "java\x00-jar\x00x.jar\x00", "13": "/app/worker\x00"} {
		s.d.exec["cat /proc/"+pid+"/cmdline"] = cmd
		s.d.exec["cat /proc/"+pid+"/environ"] = "A=1\x00"
		s.d.exec["readlink /proc/"+pid+"/cwd"] = "/srv\n"
		s.d.exec["cat /proc/"+pid+"/status"] = statusText(999, 999)
	}
	s.d.exec["readlink /proc/12/exe"] = "/usr/bin/java\n"
	s.d.exec["readlink /proc/13/exe"] = "/app/worker\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Program == "/app/worker" {
		t.Errorf("the script /app/helper.sh was replaced by /app/worker, which it did not run")
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "the process it ran, /app/worker") {
			t.Errorf("false note: %q", w)
		}
	}
}

// A directory above a carried file that is a link to /dev/shm must not make the observation fail.
func TestReviewADirectoryLinkToDevDoesNotFailTheObservation(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/app/shm/x", O_RDONLY) = 8` + "\n"
	s.d.files["/app/shm"] = entry{link: "/dev/shm"}
	s.d.files["/app/shm/x"] = entry{data: "x"}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Errorf("the observation failed: %v", err)
	}
}

// A warning about the program must be about the program that was chosen: what could not be read of
// a script that was then replaced does not apply.
func TestReviewNoStaleProcWarningAfterTheScriptIsReplaced(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/app/run.sh", ["/app/run.sh", "--x"]`, 1)
	s.d.traceTxt += "11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 12\n"
	s.d.traceTxt += `12 execve("/usr/bin/java", ["java", "-jar", "x.jar"], 0x7ffd /* 3 vars */) = 0` + "\n"
	s.d.files["/app/run.sh"] = entry{data: "#!/bin/bash\n", mode: 0755}
	s.d.files["/bin/bash"] = entry{data: "bash", mode: 0755}
	s.d.files["/usr/bin/java"] = entry{data: "java", mode: 0755}
	s.d.exec["cat /proc/11/cmdline"] = "/bin/bash\x00/app/run.sh\x00--x\x00"
	delete(s.d.exec, "cat /proc/11/environ")
	s.d.exec["cat /proc/12/cmdline"] = "java\x00-jar\x00x.jar\x00"
	s.d.exec["cat /proc/12/environ"] = "A=1\x00"
	s.d.exec["readlink /proc/12/cwd"] = "/srv\n"
	s.d.exec["readlink /proc/12/exe"] = "/usr/bin/java\n"
	s.d.exec["cat /proc/12/status"] = statusText(999, 999)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Program != "/usr/bin/java" {
		return
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "could not read the environment of the program") {
			t.Errorf("stale warning about the replaced script: %q", w)
		}
	}
}
