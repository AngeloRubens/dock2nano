package observe

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// sceneScriptRunsJava is a scene whose program is the script /app/run.sh (bash, through its shebang)
// that ran java in a process of its own.
func sceneScriptRunsJava(t *testing.T) *scene {
	t.Helper()
	s := newScene(t)
	scriptWithChild(s, "/app/run.sh", "/bin/bash\x00/app/run.sh\x00--x\x00")
	s.d.files["/bin/bash"] = entry{data: "bash", mode: 0755}
	return s
}

// A shell script chosen beside a worker under an outer shell is replaced: what replaces it must be
// the process the script ran (java), never the worker the outer shell started beside it. The
// worker is still said to have run beside the program.
func TestAReplacedScriptIsReplacedByAProcessItRan(t *testing.T) {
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
	equal(t, "program", res.Program, "/usr/bin/java")
	equal(t, "beside", res.Beside, []string{"worker"})
	said := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "the process it ran, /app/worker") {
			t.Errorf("false note: %q", w)
		}
		if strings.Contains(w, "the shell script /app/helper.sh") && strings.Contains(w, "the process it ran, /usr/bin/java, is taken instead") {
			said = true
		}
	}
	if !said {
		t.Errorf("the replacement of the script is not said: %q", res.Warnings)
	}
}

// When nothing runs below the script it is kept, with the note of the shebang, and the worker
// beside it is not taken in its place.
func TestAScriptWithNothingBelowItIsKeptNotReplacedByAWorker(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = `10 execve("/bin/sh", ["sh", "-c", "/app/worker & /app/helper.sh"], 0x7ffd /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 13
13 execve("/app/worker", ["/app/worker"], 0x7ffd /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 11
11 execve("/app/helper.sh", ["/app/helper.sh"], 0x7ffd /* 5 vars */) = 0
`
	s.d.files["/app/helper.sh"] = entry{data: "#!/bin/sh\n", mode: 0755}
	s.d.files["/app/worker"] = entry{data: "worker", mode: 0755}
	s.d.exec["cat /proc/11/cmdline"] = "/bin/sh\x00/app/helper.sh\x00"
	s.d.exec["readlink /proc/11/exe"] = "/bin/sh\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// the script is kept: the program is the interpreter it was started through, and not the worker
	equal(t, "program", res.Program, "/bin/sh")
	equal(t, "argv", res.Argv, []string{"/bin/sh", "/app/helper.sh"})
	said := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "is taken instead") {
			t.Errorf("a replacement that did not happen is said: %q", w)
		}
		if strings.Contains(w, "the program was started through a shebang") {
			said = true
		}
	}
	if !said {
		t.Errorf("the note of the shebang is missing: %q", res.Warnings)
	}
}

// A warning about the program must be about the program that was chosen: what could not be read of
// a script that was then replaced does not apply.
func TestNoStaleProcWarningAfterTheScriptIsReplaced(t *testing.T) {
	s := sceneScriptRunsJava(t)
	delete(s.d.exec, "cat /proc/11/environ")
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/bin/java")
	for _, w := range res.Warnings {
		if strings.Contains(w, "could not read the environment of the program") {
			t.Errorf("stale warning about the replaced script: %q", w)
		}
	}
}

// The environment of the script is not the one of the program that replaced it: when the container
// is gone at the second round, the note says the environment is the image's, and it is.
func TestTheEnvironmentOfAReplacedScriptIsNotKept(t *testing.T) {
	s := sceneScriptRunsJava(t)
	s.d.exec["cat /proc/11/environ"] = "SCRIPT_ONLY=1\x00PATH=/usr/bin\x00"
	s.d.onExec = func(cmd string) {
		if cmd == "cat /proc/11/status" {
			s.d.notRunning = true
		}
	}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/bin/java")
	equal(t, "env", res.Env, []string{"PATH=/usr/bin", "HOME=/root"})
	noted := false
	for _, w := range res.Warnings {
		if strings.Contains(w, NoteStoppedBeforeProc) {
			noted = true
		}
	}
	if !noted {
		t.Errorf("the note that the container was gone is missing: %q", res.Warnings)
	}
}

// A JVM of a known launcher that only starts the server as a second JVM is said in the result.
func TestObserveSaysAJVMWasPassedOver(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = `10 execve("/entry.sh", ["/entry.sh"], 0x7ffd /* 5 vars */) = 0
11 execve("/usr/bin/java", ["java", "-jar", "/opt/glassfish7/glassfish/lib/client/appserver-cli.jar", "start-domain"], 0x7ffd /* 4 vars */) = 0
11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 12
12 execve("/usr/bin/java", ["java", "-cp", "x.jar", "Main"], 0x7ffd /* 3 vars */) = 0
`
	s.d.files["/usr/bin/java"] = entry{data: "java", mode: 0755}
	s.d.exec["cat /proc/12/cmdline"] = "java\x00-cp\x00x.jar\x00Main\x00"
	s.d.exec["cat /proc/12/environ"] = "A=1\x00"
	s.d.exec["readlink /proc/12/cwd"] = "/srv\n"
	s.d.exec["readlink /proc/12/exe"] = "/usr/bin/java\n"
	s.d.exec["cat /proc/12/status"] = statusText(999, 999)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "program", res.Program, "/usr/bin/java")
	equal(t, "pid argv", res.Argv, []string{"java", "-cp", "x.jar", "Main"})
	if !res.PassedJVM || !slices.Equal(res.PassedOver, []string{"java"}) {
		t.Errorf("PassedJVM = %v, PassedOver = %q; want true and [java]", res.PassedJVM, res.PassedOver)
	}
}

func TestShellOfShebang(t *testing.T) {
	tests := []struct {
		proc []string
		want string
	}{
		{[]string{"/bin/sh", "/app/run.sh"}, "/bin/sh"},
		{[]string{"/usr/bin/env", "bash", "/app/run.sh"}, "bash"},
		{[]string{"/usr/bin/env", "-S bash -e", "/app/run.sh"}, "bash"},
		{[]string{"/usr/bin/env", "-S FOO=1 -i dash", "/app/run.sh"}, "dash"},
		{[]string{"/usr/bin/env", "-S python3 -u", "/app/run.py"}, ""},
		{[]string{"/usr/bin/env", "-S", "/app/run.sh"}, ""},
		{[]string{"/usr/bin/env", "-S -u NAME bash -e", "/app/run.sh"}, "bash"},
		{[]string{"/usr/bin/env", "-S -C /srv -P /bin sh", "/app/run.sh"}, "sh"},
		{[]string{"/usr/bin/env", "-S -u sh python3", "/app/run.py"}, ""},
		{[]string{"/usr/bin/env", "-Sbash -e", "/app/run.sh"}, "bash"},
		{[]string{"/usr/bin/env", "--split-string=bash -e", "/app/run.sh"}, "bash"},
		{[]string{"/usr/bin/env", "-S 'bash' -e", "/app/run.sh"}, "bash"},
		{[]string{"/usr/bin/env", "-S \"sh\"", "/app/run.sh"}, "sh"},
		{[]string{"/usr/bin/env", "-Spython3 -u", "/app/run.py"}, ""},
		{[]string{"/bin/busybox", "sh -x", "/app/run.sh"}, ""},
		{[]string{"/bin/busybox", "sh", "/app/run.sh"}, "/bin/busybox sh"},
		{[]string{"/bin/busybox", "python3", "/app/run.py"}, ""},
		{[]string{"/usr/bin/python3", "/app/run.py"}, ""},
	}
	for _, tt := range tests {
		if got := shellOfShebang(tt.proc); got != tt.want {
			t.Errorf("shellOfShebang(%q) = %q, want %q", tt.proc, got, tt.want)
		}
	}
}
