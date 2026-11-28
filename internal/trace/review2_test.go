package trace

import "testing"

// review round 2: the jar of the launcher is matched against any argument, so a JVM option whose
// value ends with the name makes an application JVM (with one helper JVM child, as SonarQube has)
// a launcher.
func TestReview2AnOptionValueIsNotTheLauncherJar(t *testing.T) {
	trace := `9     execve("/opt/java/openjdk/bin/java", ["java", "-Dtools.cli=/opt/tools/appserver-cli.jar", "-jar", "/app/app.jar"], 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 10
10    execve("/opt/java/openjdk/bin/java", ["java", "-cp", "/app/helper/*", "org.example.Helper"], 0x7ffd1 /* 5 vars */) = 0
`
	got, found := FinalExec([]byte(trace))
	if !found || got.Pid != "9" {
		t.Errorf("FinalExec chose process %s (%v), want the application JVM, process 9", got.Pid, got.Argv)
	}
}
