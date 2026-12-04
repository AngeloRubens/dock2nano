package observe

import (
	"context"
	"strings"
	"testing"
)

// a script whose only running child is a command that only waits (the image
// starts a daemon and then waits with tail -f) must not be replaced by the wait.
func TestAScriptIsNotReplacedByAWait(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = `11 execve("/app/entry.sh", ["/app/entry.sh"], 0x7ffd /* 5 vars */) = 0
11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 12
12 execve("/usr/sbin/nginx", ["nginx"], 0x7ffd /* 5 vars */) = 0
12 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 13
12 +++ exited with 0 +++
11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 14
14 execve("/usr/bin/tail", ["tail", "-f", "/dev/null"], 0x7ffd /* 5 vars */) = 0
`
	s.d.files["/app/entry.sh"] = entry{data: "#!/bin/sh\n", mode: 0755}
	s.d.files["/usr/sbin/nginx"] = entry{data: "nginx", mode: 0755}
	s.d.files["/usr/bin/tail"] = entry{data: "tail", mode: 0755}
	s.d.exec["cat /proc/11/cmdline"] = "/bin/sh\x00/app/entry.sh\x00"
	s.d.exec["readlink /proc/11/exe"] = "/bin/sh\n"
	s.d.exec["cat /proc/14/cmdline"] = "tail\x00-f\x00/dev/null\x00"
	s.d.exec["readlink /proc/14/exe"] = "/usr/bin/tail\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasSuffix(res.Program, "/tail") {
		t.Errorf("the script was replaced by the wait: program %s, argv %q, waiter note %q, warnings %q", res.Program, res.Argv, res.BeforeWaiter, res.Warnings)
	}
}

// the fields of the first choice are merged into the replacement. A command the
// process of the script ran before it became the script (mkdir of "sh -c 'mkdir -p /x && exec
// /app/entry.sh'") is counted by both choices when a launcher (here a JVM launcher) is passed over
// below the script: it must be said once, and the shell once.
func TestAReplacedScriptDoesNotCountTwice(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = `1 execve("/sbin/tini", ["tini", "--", "sh", "-c", "mkdir -p /x && exec /app/entry.sh"], 0x7ffd /* 5 vars */) = 0
1 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 2
2 execve("/bin/sh", ["sh", "-c", "mkdir -p /x && exec /app/entry.sh"], 0x7ffd /* 5 vars */) = 0
2 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 3
3 execve("/bin/mkdir", ["mkdir", "-p", "/x"], 0x7ffd /* 5 vars */) = 0
3 +++ exited with 0 +++
2 execve("/app/entry.sh", ["/app/entry.sh"], 0x7ffd /* 5 vars */) = 0
2 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 4
4 execve("/usr/bin/java", ["java", "-jar", "/glassfish/lib/client/appserver-cli.jar", "start-domain", "--verbose"], 0x7ffd /* 5 vars */) = 0
4 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 5
5 execve("/usr/bin/java", ["java", "-cp", "/glassfish/modules/glassfish.jar", "com.sun.enterprise.glassfish.bootstrap.ASMain"], 0x7ffd /* 5 vars */) = 0
`
	s.d.files["/sbin/tini"] = entry{data: "tini", mode: 0755}
	s.d.files["/bin/mkdir"] = entry{data: "mkdir", mode: 0755}
	s.d.files["/app/entry.sh"] = entry{data: "#!/bin/sh\n", mode: 0755}
	s.d.files["/usr/bin/java"] = entry{data: "java", mode: 0755}
	s.d.exec["cat /proc/2/cmdline"] = "/bin/sh\x00/app/entry.sh\x00"
	s.d.exec["readlink /proc/2/exe"] = "/bin/sh\n"
	s.d.exec["cat /proc/5/cmdline"] = "java\x00-cp\x00/glassfish/modules/glassfish.jar\x00com.sun.enterprise.glassfish.bootstrap.ASMain\x00"
	s.d.exec["readlink /proc/5/exe"] = "/usr/bin/java\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	count := func(list []string) map[string]int {
		c := map[string]int{}
		for _, l := range list {
			c[l]++
		}
		return c
	}
	for l, n := range count(res.NotRun) {
		if n > 1 {
			t.Errorf("NotRun counts %q %d times: %q", l, n, res.NotRun)
		}
	}
	if n := count(res.PassedOver)["sh -c"]; n > 1 {
		t.Errorf("PassedOver names the one sh process %d times: %q", n, res.PassedOver)
	}
}

// a script that is replaced ran commands of its own that ended (mkdir, chown) before
// it started the program. The package runs neither the script nor them: they must be said.
func TestTheCommandsOfAReplacedScriptAreSaid(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = `11 execve("/app/entry.sh", ["/app/entry.sh"], 0x7ffd /* 5 vars */) = 0
11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 12
12 execve("/bin/mkdir", ["mkdir", "-p", "/data/db"], 0x7ffd /* 5 vars */) = 0
12 +++ exited with 0 +++
11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 13
13 execve("/usr/bin/java", ["java", "-jar", "x.jar"], 0x7ffd /* 3 vars */) = 0
`
	s.d.files["/app/entry.sh"] = entry{data: "#!/bin/sh\n", mode: 0755}
	s.d.files["/bin/mkdir"] = entry{data: "mkdir", mode: 0755}
	s.d.files["/usr/bin/java"] = entry{data: "java", mode: 0755}
	s.d.exec["cat /proc/11/cmdline"] = "/bin/sh\x00/app/entry.sh\x00"
	s.d.exec["readlink /proc/11/exe"] = "/bin/sh\n"
	s.d.exec["cat /proc/13/cmdline"] = "java\x00-jar\x00x.jar\x00"
	s.d.exec["readlink /proc/13/exe"] = "/usr/bin/java\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	said := false
	for _, l := range res.NotRun {
		if strings.HasPrefix(l, "mkdir") {
			said = true
		}
	}
	if !said {
		t.Errorf("program %s; the mkdir the replaced script ran is not said: NotRun %q, warnings %q", res.Program, res.NotRun, res.Warnings)
	}
}

// the same for a command that only copies (tee) and for a shell that did not go on: the script is
// kept, with the note of the shebang, and not replaced.
func TestAScriptIsNotReplacedByACopierOrAShell(t *testing.T) {
	for _, c := range []struct{ name, path, argv string }{
		{"copier", "/usr/bin/tee", `["tee", "/var/log/x"]`},
		{"shell", "/bin/sh", `["sh", "-c", "echo"]`},
	} {
		s := newScene(t)
		s.d.traceTxt = `11 execve("/app/entry.sh", ["/app/entry.sh"], 0x7ffd /* 5 vars */) = 0
11 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD, child_tidptr=0x7f00) = 14
14 execve("` + c.path + `", ` + c.argv + `, 0x7ffd /* 5 vars */) = 0
`
		s.d.files["/app/entry.sh"] = entry{data: "#!/bin/sh\n", mode: 0755}
		s.d.files[c.path] = entry{data: "x", mode: 0755}
		s.d.exec["cat /proc/11/cmdline"] = "/bin/sh\x00/app/entry.sh\x00"
		s.d.exec["readlink /proc/11/exe"] = "/bin/sh\n"
		res, err := s.observe(t, context.Background())
		if err != nil {
			t.Fatal(err)
		}
		equal(t, c.name+" program", res.Program, "/bin/sh")
		for _, w := range res.Warnings {
			if strings.Contains(w, "is taken instead") {
				t.Errorf("%s: a replacement that did not happen is said: %q", c.name, w)
			}
		}
	}
}
