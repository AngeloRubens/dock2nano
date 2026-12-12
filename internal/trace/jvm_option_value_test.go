package trace

import (
	"strings"
	"testing"
)

// the jar of the launcher is matched against any argument, so a JVM option whose
// value ends with the name makes an application JVM (with one helper JVM child, as SonarQube has)
// a launcher.
func TestAnOptionValueIsNotTheLauncherJar(t *testing.T) {
	trace := `9     execve("/opt/java/openjdk/bin/java", ["java", "-Dtools.cli=/opt/tools/appserver-cli.jar", "-jar", "/app/app.jar"], 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 10
10    execve("/opt/java/openjdk/bin/java", ["java", "-cp", "/app/helper/*", "org.example.Helper"], 0x7ffd1 /* 5 vars */) = 0
`
	got, found := FinalExec([]byte(trace))
	if !found || got.Pid != "9" {
		t.Errorf("FinalExec chose process %s (%v), want the application JVM, process 9", got.Pid, got.Argv)
	}
}

// The value of -cp is not the main class: a class path that ends with the jar of a launcher, and a
// main class that is not one, is an application.
func TestAClassPathValueIsNotTheLauncherJar(t *testing.T) {
	if jvmLauncherArgv([]string{"java", "-cp", "/opt/tools/appserver-cli.jar", "org.example.Main"}) {
		t.Errorf("a class path value was taken for the launcher jar")
	}
	if jvmLauncherArgv([]string{"java", "-jar", "/app/app.jar", "appserver-cli.jar"}) {
		t.Errorf("an argument of the program was taken for the launcher jar")
	}
	if jvmLauncherArgv([]string{"java", "--enable-native-access", "appserver-cli.jar", "org.example.Main"}) {
		t.Errorf("the value of --enable-native-access was taken for the launcher jar")
	}
	if !jvmLauncherArgv([]string{"java", "-Xmx1g", "-Dx=y", "-jar", "/g/lib/appserver-cli.jar", "start-domain"}) {
		t.Errorf("the jar of the launcher after other options was not found")
	}
	if !jvmLauncherArgv([]string{"java", "-cp", "/a.jar:/b.jar", "com.sun.enterprise.admin.cli.AdminMain", "start-domain"}) {
		t.Errorf("the main class of the launcher was not found")
	}
}

// The process of a shell script that ran a command that only waits (tail) or copies (tee), or a
// shell, is not replaced by it: nothing is found, and the caller keeps the script.
func TestFinalExecBelowDoesNotTakeAWaiterACopierOrAShell(t *testing.T) {
	for _, c := range []struct{ name, exec string }{
		{"waiter", `["tail", "-f", "/dev/null"]`},
		{"copier", `["tee", "/var/log/x"]`},
		{"shell", `["sh", "-c", "echo"]`},
	} {
		path := map[string]string{"waiter": "/usr/bin/tail", "copier": "/usr/bin/tee", "shell": "/bin/sh"}[c.name]
		trace := `11 execve("/app/entry.sh", ["/app/entry.sh"], 0x7ffd1 /* 5 vars */) = 0
11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 12
12 execve("` + path + `", ` + c.exec + `, 0x7ffd1 /* 5 vars */) = 0
`
		if got, found := FinalExecBelow([]byte(trace), "11", map[string]bool{"/app/entry.sh": true}, true); found {
			t.Errorf("%s: FinalExecBelow = %+v, true; want not found", c.name, got)
		}
	}
}

// What the script ran that ended is in NotRun, and the script is in PassedOver once, with nothing the
// process ran before it became the script.
func TestFinalExecBelowSaysWhatTheScriptRan(t *testing.T) {
	trace := `10 execve("/bin/sh", ["sh", "-c", "mkdir -p /x && exec /app/entry.sh"], 0x7ffd1 /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 9
9 execve("/bin/mkdir", ["mkdir", "-p", "/x"], 0x7ffd1 /* 5 vars */) = 0
9 +++ exited with 0 +++
10 execve("/app/entry.sh", ["/app/entry.sh"], 0x7ffd1 /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 12
12 execve("/bin/chown", ["chown", "-R", "app", "/data"], 0x7ffd1 /* 5 vars */) = 0
12 +++ exited with 0 +++
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 13
13 execve("/usr/bin/java", ["java", "-jar", "x.jar"], 0x7ffd1 /* 3 vars */) = 0
`
	got, found := FinalExecBelow([]byte(trace), "10", map[string]bool{"/app/entry.sh": true}, true)
	if !found || got.Pid != "13" {
		t.Fatalf("FinalExecBelow = %+v, %v; want java, process 13", got, found)
	}
	var notRun, passed []string
	for _, l := range got.NotRun {
		notRun = append(notRun, l)
	}
	for _, e := range got.PassedOver {
		passed = append(passed, Label(e.Path, e.Argv))
	}
	if len(notRun) != 1 || !strings.HasPrefix(notRun[0], "chown") {
		t.Errorf("NotRun = %q, want only the chown the script ran", notRun)
	}
	if len(passed) != 1 || passed[0] != "entry.sh" {
		t.Errorf("PassedOver = %q, want only the script", passed)
	}
}

// What the script ran is another script that is already known (its path is in shellScripts): the
// script is kept, the next round looks at that one.
func TestFinalExecBelowDoesNotTakeAnotherKnownScript(t *testing.T) {
	trace := `11 execve("/app/entry.sh", ["/app/entry.sh"], 0x7ffd1 /* 5 vars */) = 0
11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 12
12 execve("/app/inner.sh", ["/app/inner.sh"], 0x7ffd1 /* 5 vars */) = 0
`
	known := map[string]bool{"/app/entry.sh": true, "/app/inner.sh": true}
	if got, found := FinalExecBelow([]byte(trace), "11", known, true); found {
		t.Errorf("FinalExecBelow = %+v, true; want not found", got)
	}
}

// When the choice made before recorded nothing (told is false: no init or launcher in front of the
// script), the shell that became the script and what it ran before are kept.
func TestFinalExecBelowKeepsWhatTheProcessRanBeforeWhenNothingWasToldBefore(t *testing.T) {
	trace := `10 execve("/bin/sh", ["sh", "-c", "mkdir -p /x && exec /app/entry.sh"], 0x7ffd1 /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 9
9 execve("/bin/mkdir", ["mkdir", "-p", "/x"], 0x7ffd1 /* 5 vars */) = 0
9 +++ exited with 0 +++
10 execve("/app/entry.sh", ["/app/entry.sh"], 0x7ffd1 /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 13
13 execve("/usr/bin/java", ["java", "-jar", "x.jar"], 0x7ffd1 /* 3 vars */) = 0
`
	got, found := FinalExecBelow([]byte(trace), "10", map[string]bool{"/app/entry.sh": true}, false)
	if !found || got.Pid != "13" {
		t.Fatalf("FinalExecBelow = %+v, %v; want java, process 13", got, found)
	}
	var passed []string
	for _, e := range got.PassedOver {
		passed = append(passed, Label(e.Path, e.Argv))
	}
	if len(passed) != 2 || passed[0] != "sh -c" || passed[1] != "entry.sh" {
		t.Errorf("PassedOver = %q, want the shell and the script", passed)
	}
	if len(got.NotRun) != 1 || !strings.HasPrefix(got.NotRun[0], "mkdir") {
		t.Errorf("NotRun = %q, want the mkdir", got.NotRun)
	}
}
