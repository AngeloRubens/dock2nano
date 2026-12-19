package trace

import "testing"

// The application JVM of SonarQube starts Elasticsearch as a child JVM first, and the web and
// compute engine JVMs only once Elasticsearch is up. An observation that ends while Elasticsearch
// is the only running child must keep the application JVM as the program: Elasticsearch alone is
// not the service.
func TestAJVMWithOneJVMChildThatIsNotTheServerIsKept(t *testing.T) {
	trace := `9     execve("/opt/java/openjdk/bin/java", ["java", "-jar", "/opt/sonarqube/lib/sonar-application.jar"], 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 10
10    execve("/opt/java/openjdk/bin/java", ["/opt/java/openjdk/bin/java", "-Xms512m", "-cp", "/opt/sonarqube/elasticsearch/lib/*", "org.elasticsearch.bootstrap.Elasticsearch"], 0x7ffd1 /* 5 vars */) = 0
`
	got, found := FinalExec([]byte(trace))
	if !found || got.Pid != "9" {
		t.Errorf("FinalExec chose process %s (%v), want the application JVM, process 9", got.Pid, got.Argv)
	}
}

// The class of the command line client of GlassFish is a known launcher too, named as a main class
// and not as a jar.
func TestAJVMStartedThroughTheAdminMainClassIsPassedOver(t *testing.T) {
	trace := `9     execve("/opt/java/openjdk/bin/java", ["java", "-cp", "/opt/glassfish7/glassfish/modules/admin-cli.jar", "com.sun.enterprise.admin.cli.AdminMain", "start-domain"], 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 10
10    execve("/opt/java/openjdk/bin/java", ` + jvmMain + `, 0x7ffd1 /* 5 vars */) = 0
`
	got, found := FinalExec([]byte(trace))
	if !found || got.Pid != "10" || !got.JVMLauncher {
		t.Errorf("FinalExec = %+v, %v; want process 10 with JVMLauncher", got, found)
	}
}

// The name of the jar is the whole file name: another jar that ends with it is not the launcher.
func TestAJVMWithAnotherJarNameIsNotPassedOver(t *testing.T) {
	trace := `9     execve("/opt/java/openjdk/bin/java", ["java", "-jar", "/app/my-appserver-cli.jar"], 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 10
10    execve("/opt/java/openjdk/bin/java", ` + jvmMain + `, 0x7ffd1 /* 5 vars */) = 0
`
	got, found := FinalExec([]byte(trace))
	if !found || got.Pid != "9" || got.JVMLauncher {
		t.Errorf("FinalExec = %+v, %v; want process 9 without JVMLauncher", got, found)
	}
}

// The second choice for a script is made below the script. Under "sh -c worker & helper.sh" the
// script helper.sh is chosen first (forked later, same distance as the worker), and what replaces
// it is what it ran, java, never the worker.
const scriptBesideAWorker = `10 execve("/bin/sh", ["sh", "-c", "/app/worker & /app/helper.sh"], 0x7ffd /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 13
13 execve("/app/worker", ["/app/worker"], 0x7ffd /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 11
11 execve("/app/helper.sh", ["/app/helper.sh"], 0x7ffd /* 5 vars */) = 0
11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 12
12 execve("/usr/bin/java", ["java", "-jar", "x.jar"], 0x7ffd /* 3 vars */) = 0
`

func TestFinalExecChoosesTheScriptBesideAWorkerFirst(t *testing.T) {
	got, found := FinalExec([]byte(scriptBesideAWorker))
	if !found || got.Pid != "11" {
		t.Errorf("FinalExec = %+v, %v; want the script, process 11", got, found)
	}
}

func TestFinalExecBelowTakesWhatTheScriptRan(t *testing.T) {
	got, found := FinalExecBelow([]byte(scriptBesideAWorker), "11", map[string]bool{"/app/helper.sh": true}, true)
	if !found || got.Pid != "12" || got.Path != "/usr/bin/java" {
		t.Errorf("FinalExecBelow = %+v, %v; want java, process 12", got, found)
	}
}

// With nothing below the script the script stays: found is false, and the worker beside it is not
// taken in its place.
func TestFinalExecBelowFindsNothingWhenNothingRunsBelowTheScript(t *testing.T) {
	trace := `10 execve("/bin/sh", ["sh", "-c", "/app/worker & /app/helper.sh"], 0x7ffd /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 13
13 execve("/app/worker", ["/app/worker"], 0x7ffd /* 5 vars */) = 0
10 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 11
11 execve("/app/helper.sh", ["/app/helper.sh"], 0x7ffd /* 5 vars */) = 0
`
	if got, found := FinalExecBelow([]byte(trace), "11", map[string]bool{"/app/helper.sh": true}, true); found {
		t.Errorf("FinalExecBelow = %+v, true; want not found", got)
	}
}

func TestFinalExecBelowFindsNothingForAProcessThatIsNotRunning(t *testing.T) {
	trace := scriptBesideAWorker + "11 +++ exited with 0 +++\n"
	if got, found := FinalExecBelow([]byte(trace), "11", map[string]bool{"/app/helper.sh": true}, true); found {
		t.Errorf("FinalExecBelow = %+v, true; want not found", got)
	}
	if got, found := FinalExecBelow([]byte(scriptBesideAWorker), "99", map[string]bool{"/app/helper.sh": true}, true); found {
		t.Errorf("FinalExecBelow of an unknown pid = %+v, true; want not found", got)
	}
}
