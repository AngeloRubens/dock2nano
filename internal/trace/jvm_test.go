package trace

import (
	"reflect"
	"testing"
)

const (
	jvmAdmin = `["/opt/java/openjdk/bin/java", "-jar", "/opt/glassfish7/glassfish/lib/client/appserver-cli.jar", "start-domain", "--verbose"]`
	jvmMain  = `["/opt/java/openjdk/bin/java", "-cp", "/opt/glassfish7/glassfish/modules/glassfish.jar", "com.sun.enterprise.glassfish.bootstrap.GlassFishMain", "-upgrade", "false"]`
)

// The subtests "two running JVM children", "a Python parent with one Python child" and "a Node
// parent with one Node child" guard the behaviour of the base (a process that is not a launcher
// stays the program); no change of this branch is tested by them, so they have no mutation.
func TestFinalExecPassesOverAJVMThatOnlyStartsTheProgram(t *testing.T) {
	parent := Exec{Pid: "9", Path: "/opt/java/openjdk/bin/java", Argv: []string{"/opt/java/openjdk/bin/java", "-jar", "/opt/glassfish7/glassfish/lib/client/appserver-cli.jar", "start-domain", "--verbose"}, Line: 0}
	child := Exec{Pid: "10", Path: "/opt/java/openjdk/bin/java", Argv: []string{"/opt/java/openjdk/bin/java", "-cp", "/opt/glassfish7/glassfish/modules/glassfish.jar", "com.sun.enterprise.glassfish.bootstrap.GlassFishMain", "-upgrade", "false"}, Line: 2}
	tests := []struct {
		name  string
		trace string
		want  Exec
	}{
		{"a JVM with one running JVM child", `9     execve("/opt/java/openjdk/bin/java", ` + jvmAdmin + `, 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 10
10    execve("/opt/java/openjdk/bin/java", ` + jvmMain + `, 0x7ffd1 /* 5 vars */) = 0
`, Exec{Pid: child.Pid, Path: child.Path, Argv: child.Argv, Line: child.Line, PassedOver: []Exec{parent}, JVMLauncher: true}},
		{"two running JVM children are not passed over", `9     execve("/opt/java/openjdk/bin/java", ` + jvmAdmin + `, 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 10
10    execve("/opt/java/openjdk/bin/java", ` + jvmMain + `, 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 11
11    execve("/opt/java/openjdk/bin/java", ` + jvmMain + `, 0x7ffd1 /* 5 vars */) = 0
`, Exec{Pid: parent.Pid, Path: parent.Path, Argv: parent.Argv, Line: parent.Line}},
		{"a child with another name is not passed over", `9     execve("/opt/java/openjdk/bin/java", ` + jvmAdmin + `, 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 10
10    execve("/usr/bin/worker", ["worker"], 0x7ffd1 /* 5 vars */) = 0
`, Exec{Pid: parent.Pid, Path: parent.Path, Argv: parent.Argv, Line: parent.Line}},
		{"a Python parent with one Python child is not passed over", `9     execve("/usr/local/bin/python3", ["python3", "app.py"], 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 10
10    execve("/usr/local/bin/python3", ["python3", "-c", "from multiprocessing.spawn import spawn_main"], 0x7ffd1 /* 5 vars */) = 0
`, Exec{Pid: "9", Path: "/usr/local/bin/python3", Argv: []string{"python3", "app.py"}, Line: 0}},
		{"a Node parent with one Node child is not passed over", `9     execve("/usr/local/bin/node", ["node", "server.js"], 0x7ffd1 /* 5 vars */) = 0
9     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 10
10    execve("/usr/local/bin/node", ["node", "worker.js"], 0x7ffd1 /* 5 vars */) = 0
`, Exec{Pid: "9", Path: "/usr/local/bin/node", Argv: []string{"node", "server.js"}, Line: 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := FinalExec([]byte(tt.trace))
			if !found || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("FinalExec = %+v, %v; want %+v", got, found, tt.want)
			}
		})
	}
}

// the trace of GlassFish as strace wrote it: the child is made by a thread of the first JVM
// (clone3 cut in two, with the resumed line naming the thread), and executes jspawnhelper before
// the second JVM
func TestFinalExecPassesOverAJVMStartedThroughAThreadAndJspawnhelper(t *testing.T) {
	trace := `9     execve("/opt/java/openjdk/bin/java", ` + jvmAdmin + `, 0x7ffd1 /* 5 vars */) = 0
9     clone3({flags=CLONE_VM|CLONE_FS|CLONE_FILES|CLONE_SIGHAND|CLONE_THREAD|CLONE_SYSVSEM|CLONE_SETTLS|CLONE_PARENT_SETTID|CLONE_CHILD_CLEARTID, child_tid=0x7f863fcfbce8, parent_tid=0x7f863fcfb990, exit_signal=0, stack=0x7f863fbfc000, stack_size=0xfef80, tls=0x7f863fcfb6c0} => {parent_tid=[20]}, 88) = 20
20    clone3({flags=CLONE_VM|CLONE_VFORK|CLONE_CLEAR_SIGHAND, exit_signal=SIGCHLD, stack=0x7f03f8771000, stack_size=0x9000}, 88 <unfinished ...>
49    execve("/opt/java/openjdk/lib/jspawnhelper", ["/opt/java/openjdk/lib/jspawnhelper", "21.0.13.1+2-LTS", "70:71:73"], 0x7fff99200068 /* 13 vars */ <unfinished ...>
20    <... clone3 resumed>)             = 49
49    <... execve resumed>)             = 0
49    execve("/opt/java/openjdk/bin/java", ` + jvmMain + `, 0x7fff9920006 /* 13 vars */) = 0
`
	got, found := FinalExec([]byte(trace))
	if !found || got.Pid != "49" || got.Line != 6 || !got.JVMLauncher {
		t.Fatalf("FinalExec = %+v, %v; want pid 49 at line 6 with JVMLauncher", got, found)
	}
	var passed []string
	for _, e := range got.PassedOver {
		passed = append(passed, e.Pid+" "+e.Path)
	}
	want := []string{"9 /opt/java/openjdk/bin/java", "49 /opt/java/openjdk/lib/jspawnhelper"}
	if !reflect.DeepEqual(passed, want) {
		t.Errorf("PassedOver = %q, want %q", passed, want)
	}
}
