package trace

import (
	"fmt"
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
		"myreader",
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
