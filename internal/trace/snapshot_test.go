package trace

import (
	"fmt"
	"strings"
	"testing"
)

// R92 and R93: the commands that are never the program (waiters, copiers, shells), by name. For each
// name the strace text is a shell that runs a server and, beside it, that command; the golden file holds
// what FinalExec picked and what it gave as Beside. The last row is a name that is on no list.
func TestSnapshotNeverTheProgram(t *testing.T) {
	names := []string{
		"sleep", "tail", "watch",
		"tee", "cat", "logger", "rotatelogs", "cronolog", "svlogd", "multilog",
		"grep", "egrep", "sed", "awk", "gawk", "mawk", "cut", "tr", "ts", "jq", "gzip", "sort", "uniq",
		"sh", "bash", "dash", "ash", "zsh", "ksh", "mksh",
		"xargs", "head", "wc", "nohup", "myreader",
	}
	for _, name := range names {
		text := fmt.Sprintf(`1     execve("/bin/sh", ["sh", "-c", "java -jar app.jar 2>&1 | %[1]s x"], 0x7ffd1 /* 1 vars */) = 0
1     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 7
7     execve("/opt/java/bin/java", ["java", "-jar", "app.jar"], 0x7ffd1 /* 1 vars */) = 0
1     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 8
8     execve("/usr/bin/%[1]s", ["%[1]s", "x"], 0x7ffd1 /* 1 vars */) = 0
`, name)
		e, ok := FinalExec([]byte(text))
		checkGolden(t, "never-the-program-after-"+name, goldenJSON(struct {
			Exec Exec
			Ok   bool
		}{e, ok}))
		// the command first, the server after it
		text = fmt.Sprintf(`1     execve("/bin/sh", ["sh", "-c", "%[1]s x & java -jar app.jar"], 0x7ffd1 /* 1 vars */) = 0
1     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 7
7     execve("/usr/bin/%[1]s", ["%[1]s", "x"], 0x7ffd1 /* 1 vars */) = 0
1     clone(child_stack=NULL, flags=CLONE_VM|SIGCHLD) = 8
8     execve("/opt/java/bin/java", ["java", "-jar", "app.jar"], 0x7ffd1 /* 1 vars */) = 0
`, name)
		e, ok = FinalExec([]byte(text))
		checkGolden(t, "never-the-program-before-"+name, goldenJSON(struct {
			Exec Exec
			Ok   bool
		}{e, ok}))
	}
}

// The lines "superseded by execve in pid N" of strace: the program handed from a thread to its process,
// in the choice of the program, in the paths that the program touched and in the directory at the exec.
func TestSnapshotSupersededByExecve(t *testing.T) {
	execs := map[string]string{
		"thread-execs": `7     execve("/bin/sh", ["sh"], 0x7ffd /* 5 vars */) = 0
7     clone(child_stack=0x7f00, flags=CLONE_VM|CLONE_FS|CLONE_THREAD, tls=0x7f1) = 8
[pid     8] execve("/srv/go", ["go"], 0x7ffd /* 5 vars */ <pid changed to 7 ...>
[pid     7] +++ superseded by execve in pid 8 +++
[pid     7] <... execve resumed>) = 0
`,
		"later-tool-exited": `20  execve("/bin/sh", ["sh", "-c", "x"], 0x1 /* 1 var */) = 0
20  clone(child_stack=NULL, flags=SIGCHLD) = 21
[pid  21] execve("/usr/bin/server", ["server"], 0x1 /* 1 var */) = 0
20  clone(child_stack=NULL, flags=SIGCHLD) = 22
[pid  22] execve("/bin/true", ["true"], 0x1 /* 1 var */) = 0
[pid  22] +++ exited with 0 +++
20  +++ exited with 0 +++
`,
		"leader-execs-after-thread-exec": `7     execve("/bin/sh", ["sh"], 0x7ffd /* 5 vars */) = 0
7     clone(child_stack=0x7f00, flags=CLONE_VM|CLONE_FS|CLONE_THREAD, tls=0x7f1) = 8
[pid     8] execve("/srv/go", ["go"], 0x7ffd /* 5 vars */ <pid changed to 7 ...>
[pid     7] +++ superseded by execve in pid 8 +++
[pid     7] <... execve resumed>) = 0
7     execve("/srv/other", ["other"], 0x7ffd /* 5 vars */) = 0
`,
		// the leader runs the other program before the line that says it was superseded: the
		// superseded line must not give the process back the program of the thread
		"leader-execs-before-superseded-line": `7     execve("/bin/sh", ["sh"], 0x7ffd /* 5 vars */) = 0
7     clone(child_stack=0x7f00, flags=CLONE_VM|CLONE_FS|CLONE_THREAD, tls=0x7f1) = 8
[pid     8] execve("/srv/go", ["go"], 0x7ffd /* 5 vars */ <pid changed to 7 ...>
[pid     7] execve("/srv/other", ["other"], 0x7ffd /* 5 vars */) = 0
[pid     7] +++ superseded by execve in pid 8 +++
[pid     7] <... execve resumed>) = 0
`,
	}
	for _, name := range []string{"thread-execs", "later-tool-exited", "leader-execs-after-thread-exec", "leader-execs-before-superseded-line"} {
		e, ok := FinalExec([]byte(execs[name]))
		checkGolden(t, "superseded-final-exec-"+name, goldenJSON(struct {
			Exec Exec
			Ok   bool
		}{e, ok}))
	}
	paths := map[string]string{
		"chdir-before": `7     chdir("/srv") = 0
7     clone(child_stack=0x7f00, flags=CLONE_VM|CLONE_FS|CLONE_THREAD, tls=0x7f1) = 8
[pid     8] execve("/srv/go", ["go"], 0x7ffd /* 5 vars */ <pid changed to 7 ...>
[pid     7] +++ superseded by execve in pid 8 +++
[pid     7] <... execve resumed>) = -1 ENOENT (No such file or directory)
[pid     7] openat(AT_FDCWD, "a.conf", O_RDONLY) = 3
`,
		"thread-chdir": `7     clone(child_stack=0x7f00, flags=CLONE_VM|CLONE_THREAD, tls=0x7f1) = 8
[pid     8] chdir("/other") = 0
[pid     7] +++ superseded by execve in pid 8 +++
[pid     7] openat(AT_FDCWD, "b.conf", O_RDONLY) = 3
`,
	}
	for _, name := range []string{"chdir-before", "thread-chdir"} {
		touched, executed := TouchedPaths([]byte(paths[name]), "/", 0)
		created := CreatedPaths([]byte(paths[name]), "/", 0)
		checkGolden(t, "superseded-paths-"+name, goldenJSON(struct {
			Touched, Executed, Created []string
		}{touched, executed, created}))
	}
	cwd := `7     chdir("/srv") = 0
7     clone(child_stack=0x7f00, flags=CLONE_VM|CLONE_FS|CLONE_THREAD, tls=0x7f1) = 8
8     chdir("/other") = 0
8     execve("/srv/go", ["go"], 0x7ffd /* 5 vars */ <pid changed to 7 ...>
7     +++ superseded by execve in pid 8 +++
7     <... execve resumed>) = 0
`
	line := 0
	for i, l := range strings.Split(cwd, "\n") {
		if strings.Contains(l, `execve("/srv/go"`) {
			line = i
			break
		}
	}
	checkGolden(t, "superseded-cwd-at-exec", CwdAtExec([]byte(cwd), "/", line)+"\n")
}
