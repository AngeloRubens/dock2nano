package observe

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// answerOnly answers the questions for the urls it lists and refuses the others.
type answerOnly struct{ ok map[string]bool }

func (p answerOnly) Get(ctx context.Context, url, host string) (int, []byte, error) {
	if p.ok[url] {
		return 200, nil, nil
	}
	return 0, nil, errors.New("connection refused")
}

// devfile-springboot of the corpus (run 48882784184): EXPOSE 8080, 8081 and 8443, the console says
// "Tomcat started on port(s): 8081", and only 8081 answered while the image was observed.
func TestObserveSaysWhichPortsAnswered(t *testing.T) {
	s := newScene(t)
	s.o.Probe = answerOnly{ok: map[string]bool{"http://172.17.0.2:8081/": true}}
	s.d.cfg.ExposedPorts = []string{"8080/tcp", "8081/tcp", "8443/tcp"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "exposed ports", res.ExposedPorts, []int{8080, 8081, 8443})
	equal(t, "answered ports", res.AnsweredPorts, []int{8081})
}

// A port that the program listens on and the image does not name is asked too, and is one of the
// answered ports.
func TestObserveAnsweredPortsHoldAListeningPortThatIsNotExposed(t *testing.T) {
	s := newScene(t)
	s.d.cfg.ExposedPorts = []string{"80/tcp"}
	// 0x1F90 is 8080
	s.d.exec["cat /proc/net/tcp"] = tcpHeader + "   0: 00000000:1F90 00000000:0000 0A 00000000:00000000\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "answered ports", res.AnsweredPorts, []int{80, 8080})
}

func TestObserveNoPortAnsweredLeavesNoAnsweredPorts(t *testing.T) {
	s := newScene(t)
	s.o.Probe = failProber{}
	s.o.Seconds = 6
	s.d.cfg.ExposedPorts = []string{"8080/tcp"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.AnsweredPorts) != 0 {
		t.Errorf("answered ports = %v", res.AnsweredPorts)
	}
}

// pinot of the corpus (run 48882804732): the usage text goes through the logger of the program, so
// the line does not start with "Usage:" but with a date, a level and two tags.
func TestObserveUsageBehindTheTagsOfALogger(t *testing.T) {
	logs := "NOTE: Picked up JDK_JAVA_OPTIONS: --add-modules=jdk.incubator.vector\n" +
		"WARNING: Using incubator modules: jdk.incubator.vector\n" +
		"2026/12/11 22:47:02.506 INFO [PinotAdministrator] [main] Usage: pinot-admin.sh <subCommand>\n" +
		"2026/12/11 22:47:02.508 INFO [PinotAdministrator] [main] Valid subCommands are:\n"
	if !printsUsage(logs) {
		t.Errorf("printsUsage(%q) = false", logs)
	}
	s := newScene(t)
	s.d.notRunning = true
	s.d.logs = logs
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stoppedWarnings(res.Warnings, "The program printed its usage and stopped") != 1 {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

// A small "usage:" after a tag is a line about memory, not a usage text; "Usage:" with no word
// after it is not one either.
func TestObserveLoggedUsageNeedsACapitalAndAWord(t *testing.T) {
	for _, log := range []string{
		"2026/12/11 22:47:02.506 INFO [Main] [main] usage: heap 312 MB of 512 MB\n",
		"2026/12/11 22:47:02.506 INFO [Main] [main] Usage:\n",
		"2026/12/11 22:47:02.506 INFO [Main] [main] Memory Usage: 12 percent\n",
		// a small "usage:" is not a usage text even when the words after it look like a command
		"2026/12/11 22:47:02.506 INFO [Main] [main] usage: disk is fine\n",
	} {
		if printsUsage(log) {
			t.Errorf("printsUsage(%q) = true", log)
		}
	}
}

// couchdb-335 of the corpus (run 48882794119): the first three lines of the end of the log are the
// warning of the init process; the reason the program stopped is after them.
func TestLogDigestKeepsTheEndOfALongLog(t *testing.T) {
	log := "[WARN  tini (9)] Tini is not running as PID 1 and isn't registered as a child subreaper.\n" +
		"Zombie processes will not be re-parented to Tini, so zombie reaping won't work.\n" +
		"To fix the problem, use the -s option or set the environment variable TINI_SUBREAPER to register Tini as a child subreaper, or run Tini as PID 1.\n" +
		"\n" +
		"  the node could not start  \n" +
		"exit 1\n"
	want := "[WARN  tini (9)] Tini is not running as PID 1 and isn't registered as a child subreaper. | Zombie processes will not be re-parented to Tini, so zombie reaping won't work. | To fix the problem, use the -s option or set the environment variable TINI_SUBREAPER to register Tini as a child subreaper, or run Tini as PID 1. | the node could not start | exit 1"
	equal(t, "digest", LogDigest(log), want)
}

func TestLogDigestOfAShortLogIsAllOfIt(t *testing.T) {
	equal(t, "three lines", LogDigest("\n a \nb\n\nc\n"), "a | b | c")
	equal(t, "one line", LogDigest("only"), "only")
	equal(t, "empty", LogDigest(" \n\t\n"), "")
	if strings.Contains(LogDigest("1\n2\n3\n"), "not shown") {
		t.Error("a log of three lines is shown whole")
	}
}

// A JVM that stops on an exception: the reason is the header of the exception, and the last two
// lines of the log are frames of the stack. The first three lines named the reason.
func TestStoppedLogKeepsTheExceptionHeader(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.tracedCode = 1
	s.d.logs = "Starting app\n" +
		"Exception in thread \"main\" java.lang.RuntimeException: missing DB_URL\n" +
		"\tat com.example.Config.load(Config.java:10)\n" +
		"\tat com.example.Main.main(Main.java:5)\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "stopped with status 1") && strings.Contains(w, "missing DB_URL") {
			found = true
		}
	}
	if !found {
		t.Errorf("the reason of the stop is not in the warnings: %q", res.Warnings)
	}
}

// A metric behind the tag of a logger is not a usage text; the usage of pinot is.
func TestLoggedMetricIsNotAUsageText(t *testing.T) {
	for _, log := range []string{
		"2026-12-12 10:00:01 WARN [DiskMonitor] Usage: 91% of /data\n",
		"2026-12-12 10:00:01 INFO [jvm] Usage: heap 312 MB of 512 MB\n",
	} {
		if printsUsage(log) {
			t.Errorf("printsUsage(%q) = true", log)
		}
	}
	for _, log := range []string{
		// pinot, run 48882804732, console of the guest
		"2026/12/11 22:47:02.506 INFO [PinotAdministrator] [main] Usage: pinot-admin.sh <subCommand>\n",
		"2026-12-12 10:00:01 INFO [cli] Usage: java -jar app.jar [options]\n",
	} {
		if !printsUsage(log) {
			t.Errorf("printsUsage(%q) = false", log)
		}
	}
}

// The digest of logs of the corpus. The lines marked "verbatim" are in the artifacts of the run
// named (the digest of the row, or the console of the guest, or the entrypoint of the image at the
// pinned sha); the lines marked "filler" stand for lines that no artifact holds (the log of the
// container is not kept), and only fix the count that "(N lines not shown)" says.
func TestLogDigestOfCorpusLogs(t *testing.T) {
	lines := func(l ...string) string { return strings.Join(l, "\n") + "\n" }
	for _, c := range []struct{ name, log, want string }{
		{
			// couchdb-335, run 48882794119 and measurement run 48954394367: the three lines of the tini
			// warning (verbatim, report.txt:4 of run 48882794119), then the box of the entrypoint of apache/couchdb-docker at
			// a61e7b8f (verbatim); the reason is in the middle of the box.
			"couchdb-335",
			lines("[WARN  tini (9)] Tini is not running as PID 1 and isn't registered as a child subreaper.",
				"Zombie processes will not be re-parented to Tini, so zombie reaping won't work.",
				"To fix the problem, use the -s option or set the environment variable TINI_SUBREAPER to register Tini as a child subreaper, or run Tini as PID 1.",
				"*************************************************************",
				"ERROR: CouchDB 3.0+ will no longer run in \"Admin Party\"",
				"       mode. You *MUST* specify an admin user and",
				"       password, either via your own .ini file mapped",
				"       into the container at /opt/couchdb/etc/local.ini",
				"       or inside /opt/couchdb/etc/local.d, or with",
				"       \"-e COUCHDB_USER=admin -e COUCHDB_PASSWORD=password\"",
				"       to set it via \"docker run\".",
				"*************************************************************"),
			"[WARN  tini (9)] Tini is not running as PID 1 and isn't registered as a child subreaper. | " +
				"Zombie processes will not be re-parented to Tini, so zombie reaping won't work. | " +
				"To fix the problem, use the -s option or set the environment variable TINI_SUBREAPER to register Tini as a child subreaper, or run Tini as PID 1. | " +
				"(1 line not shown) | ERROR: CouchDB 3.0+ will no longer run in \"Admin Party\" | (5 lines not shown) | " +
				"to set it via \"docker run\". | *************************************************************",
		},
		{
			// quay-web, measurement run 48954394367: first line, "Validating Configuration" and the
			// fatal line are verbatim; the rest of the banner is filler
			"quay-web",
			lines("__   __", "\\ \\ / /", " \\ V /", "  | |", "Validating Configuration",
				"time=\"2026-12-12T09:11:43Z\" level=fatal msg=\"open /quay-registry/conf/stack/config.yaml: no such file or directory\""),
			"__   __ | \\ \\ / / | \\ V / | (1 line not shown) | Validating Configuration | " +
				"time=\"2026-12-12T09:11:43Z\" level=fatal msg=\"open /quay-registry/conf/stack/config.yaml: no such file or directory\"",
		},
		{
			// nginx-unprivileged-debian, measurement run 48954394367: first line and the last two are
			// verbatim, the notes between them are filler
			"nginx-unprivileged-debian",
			lines("/docker-entrypoint.sh: /docker-entrypoint.d/ is not empty, will attempt to perform configuration",
				"/docker-entrypoint.sh: Looking for shell scripts in /docker-entrypoint.d/",
				"/docker-entrypoint.sh: Launching /docker-entrypoint.d/10-listen-on-ipv6-by-default.sh",
				"nginx: [alert] could not open error log file: open() \"/var/log/nginx/error.log\" failed (13: Permission denied)",
				"2026/12/12 09:07:02 [emerg] 9#9: open() \"/var/log/nginx/error.log\" failed (13: Permission denied)"),
			"/docker-entrypoint.sh: /docker-entrypoint.d/ is not empty, will attempt to perform configuration | " +
				"/docker-entrypoint.sh: Looking for shell scripts in /docker-entrypoint.d/ | " +
				"/docker-entrypoint.sh: Launching /docker-entrypoint.d/10-listen-on-ipv6-by-default.sh | " +
				"nginx: [alert] could not open error log file: open() \"/var/log/nginx/error.log\" failed (13: Permission denied) | " +
				"2026/12/12 09:07:02 [emerg] 9#9: open() \"/var/log/nginx/error.log\" failed (13: Permission denied)",
		},
		{
			// haproxy-alpine, run 48882818067, report.txt: the whole log, verbatim
			"haproxy-alpine",
			lines("[NOTICE]   (9) : haproxy version is 3.0.32-58451b5",
				"[ALERT]    (9) : config : Cannot open configuration file/directory /usr/local/etc/haproxy/haproxy.cfg : No such file or directory"),
			"[NOTICE]   (9) : haproxy version is 3.0.32-58451b5 | " +
				"[ALERT]    (9) : config : Cannot open configuration file/directory /usr/local/etc/haproxy/haproxy.cfg : No such file or directory",
		},
		{
			// pinot, measurement run 48954394367: first line and the last two are verbatim, the
			// list of subcommands between them is filler
			"pinot",
			lines("2026/12/12 09:24:59.798 INFO [PinotAdministrator] [main] \tOperateClusterConfig\t<Operate Pinot Cluster Config.>",
				"2026/12/12 09:24:59.799 INFO [PinotAdministrator] [main] \tStartZookeeper",
				"2026/12/12 09:24:59.799 INFO [PinotAdministrator] [main] \tVersion",
				"NOTE: Picked up JDK_JAVA_OPTIONS: --add-modules=jdk.incubator.vector",
				"WARNING: Using incubator modules: jdk.incubator.vector"),
			"2026/12/12 09:24:59.798 INFO [PinotAdministrator] [main] \tOperateClusterConfig\t<Operate Pinot Cluster Config.> | " +
				"2026/12/12 09:24:59.799 INFO [PinotAdministrator] [main] \tStartZookeeper | " +
				"2026/12/12 09:24:59.799 INFO [PinotAdministrator] [main] \tVersion | " +
				"NOTE: Picked up JDK_JAVA_OPTIONS: --add-modules=jdk.incubator.vector | WARNING: Using incubator modules: jdk.incubator.vector",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			equal(t, "digest", LogDigest(c.log), c.want)
		})
	}
}

// A stack: the frames are not shown, and the header of the exception and the cause stay.
func TestLogDigestDropsFramesAndKeepsTheCauses(t *testing.T) {
	log := "starting\n" +
		"Exception in thread \"main\" java.lang.IllegalStateException: no config\n" +
		"\tat a.B.c(B.java:1)\n" +
		"\tat a.B.d(B.java:2)\n" +
		"Caused by: java.io.IOException: /etc/app.conf\n" +
		"\tat a.E.f(E.java:3)\n" +
		"\t... 12 more\n" +
		"shutting down\n" +
		"bye\n"
	// the third line is a frame: it is one of the first three lines of the log, which are shown as they are
	equal(t, "digest", LogDigest(log), "starting | Exception in thread \"main\" java.lang.IllegalStateException: no config | "+
		"at a.B.c(B.java:1) | (1 line not shown) | Caused by: java.io.IOException: /etc/app.conf | (2 lines not shown) | shutting down | bye")
	// no cause line, frames after the first three lines: they are not shown
	equal(t, "frames at the end", LogDigest("a\nb\nc\n\tat x.Y(Y.java:1)\n\tat x.Z(Z.java:2)\n"), "a | b | c | (2 lines not shown)")
	// a frame among the first three lines is shown
	equal(t, "frame in the head", LogDigest("a\nb\n\tat x.Y(Y.java:1)\n"), "a | b | at x.Y(Y.java:1)")
}

// More causes than two: the first and the last stay. The digest of a log that fills the whole
// kept tail (1 KiB of the log) stays short and valid UTF-8.
func TestLogDigestKeepsTheFirstAndLastOfManyCauses(t *testing.T) {
	log := "s\nCaused by: one\nCaused by: two\nCaused by: three\nx\ny\n"
	equal(t, "digest", LogDigest(log), "s | Caused by: one | Caused by: two | Caused by: three | x | y")
	long := strings.Repeat("\xc3\xa9", 400) + "\n" + strings.Repeat("Error \xc3\xa9\n", 100)
	if d := LogDigest(long); len(d) > 4*len(strings.Repeat("\xc3\xa9", 400)) || !utf8.ValidString(d) {
		t.Errorf("digest of %d bytes, valid = %v", len(d), utf8.ValidString(d))
	}
}

// A port that was not asked because the time of the observation was up is not a port that did not
// answer: it is in NotAskedPorts and no warning says that it could not be asked.
type slowProber struct{ clock *fakeClock }

func (p slowProber) Get(ctx context.Context, url, host string) (int, []byte, error) {
	p.clock.t = p.clock.t.Add(time.Hour)
	return 200, nil, nil
}

func TestObservePortsNotAskedBeforeTheDeadlineAreNotSilent(t *testing.T) {
	s := newScene(t)
	s.o.Probe = slowProber{clock: s.clock}
	s.o.Seconds = 6
	s.d.cfg.ExposedPorts = []string{"8080/tcp", "8081/tcp", "8443/tcp"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "answered ports", res.AnsweredPorts, []int{8080})
	equal(t, "not asked ports", res.NotAskedPorts, []int{8081, 8443})
	for _, w := range res.Warnings {
		if strings.Contains(w, "could not be asked") {
			t.Errorf("a port that was not asked is said to have failed: %q", w)
		}
	}
}
