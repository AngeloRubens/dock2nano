package observe

import (
	"context"
	"errors"
	"strings"
	"testing"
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
	want := "[WARN  tini (9)] Tini is not running as PID 1 and isn't registered as a child subreaper. | ... | the node could not start | exit 1"
	equal(t, "digest", LogDigest(log), want)
}

func TestLogDigestOfAShortLogIsAllOfIt(t *testing.T) {
	equal(t, "three lines", LogDigest("\n a \nb\n\nc\n"), "a | b | c")
	equal(t, "one line", LogDigest("only"), "only")
	equal(t, "empty", LogDigest(" \n\t\n"), "")
	if strings.Contains(LogDigest("1\n2\n3\n"), "...") {
		t.Error("a log of three lines is shown whole")
	}
}
