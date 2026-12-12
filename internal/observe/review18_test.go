package observe

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// A JVM stack of realistic depth: the header of the exception is more than 1 KiB before the end of
// the log, so the cut to stoppedLogBytes drops it before LogDigest drops the frames.
func TestReview18ExceptionHeaderSurvivesALongStack(t *testing.T) {
	s := newScene(t)
	s.d.notRunning = true
	s.d.tracedCode = 1
	logs := "Starting app\n" +
		"Exception in thread \"main\" java.lang.RuntimeException: missing DB_URL\n"
	for i := 0; i < 20; i++ {
		logs += fmt.Sprintf("\tat org.springframework.beans.factory.support.AbstractBeanFactory.doGetBean(AbstractBeanFactory.java:%d)\n", 300+i)
	}
	s.d.logs = logs
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "stopped with status 1") {
			if !strings.Contains(w, "missing DB_URL") {
				t.Errorf("the exception header is lost: %q", w)
			}
			return
		}
	}
	t.Errorf("no stopped warning: %q", res.Warnings)
}

// A port refused in an early round and passed over when the time runs out in a later round is not
// a port that was never asked: it was asked and refused (the warning says so).
type r18Prober struct {
	clock *fakeClock
	n     int
}

func (p *r18Prober) Get(ctx context.Context, url, host string) (int, []byte, error) {
	p.n++
	if url == "http://172.17.0.2:8081/" {
		return 200, nil, nil
	}
	if p.n == 4 {
		// the second question for 8080 takes the rest of the time
		p.clock.t = p.clock.t.Add(time.Hour)
	}
	return 0, nil, errors.New("connection refused")
}

func TestReview18RefusedPortIsNotNotAsked(t *testing.T) {
	s := newScene(t)
	s.o.Probe = &r18Prober{clock: s.clock}
	s.o.Seconds = 6
	s.d.cfg.ExposedPorts = []string{"8080/tcp", "8081/tcp", "8443/tcp"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "answered ports", res.AnsweredPorts, []int{8081})
	for _, p := range res.NotAskedPorts {
		for _, w := range res.Warnings {
			if strings.Contains(w, fmt.Sprintf("port %d could not be asked for /: connection refused", p)) {
				t.Errorf("port %d is in NotAskedPorts %v and was refused: %q", p, res.NotAskedPorts, w)
			}
		}
	}
}

// A metric behind a logger tag whose second word is not a number is taken for a usage text.
func TestReview18LoggedMetricWithAWordIsNotAUsageText(t *testing.T) {
	for _, log := range []string{
		"2026-12-12 10:00:01 WARN [x] Usage: disk /data 91%\n",
		"2026-12-12 10:00:01 INFO [quota] Usage: high\n",
		"2026-12-12 10:00:01 INFO [metrics] Usage: memory=312MB\n",
	} {
		if printsUsage(log) {
			t.Errorf("printsUsage(%q) = true", log)
		}
	}
}

// Logs whose cause line has none of the words of causeLine: the digest drops it.
func TestReview18DigestKeepsCausesWithoutTheListedWords(t *testing.T) {
	lines := func(l ...string) string { return strings.Join(l, "\n") + "\n" }
	for _, c := range []struct{ name, log, want string }{
		{
			// postgres initdb on a volume that is not empty: "error:" in lower case
			"postgres-initdb",
			lines("The files belonging to this database system will be owned by user \"postgres\".",
				"This user must also own the server process.",
				"The database cluster will be initialized with locale \"en_US.utf8\".",
				"initdb: error: directory \"/var/lib/postgresql/data\" exists but is not empty",
				"initdb: detail: It contains a lost+found directory, perhaps due to it being a mount point.",
				"initdb: hint: Using a mount point directly as the data directory is not recommended.",
				"Create a subdirectory under the mount point."),
			"exists but is not empty",
		},
		{
			// Spring Boot failure analysis: the description is in the middle of the box
			"spring-boot-failure-analysis",
			lines("2026-12-12 10:00:01.200 ERROR 1 --- [           main] o.s.b.d.LoggingFailureAnalysisReporter   :",
				"***************************",
				"APPLICATION FAILED TO START",
				"***************************",
				"Description:",
				"Failed to configure a DataSource: 'url' attribute is not specified and no embedded datasource could be configured.",
				"Reason: Failed to determine a suitable driver class",
				"Action:",
				"Consider the following:",
				"\tIf you want an embedded database (H2, HSQL or Derby), please put it on the classpath.",
				"\tIf you have database settings to be loaded from a particular profile you may need to activate it (no profiles are currently active)."),
			"Failed to configure a DataSource",
		},
		{
			// regression against the base (first three lines of the tail): the second line named the cause
			"cannot-open-second-line",
			lines("Starting myapp 1.2", "Cannot open /data/db: read-only file system", "Shutting down", "Bye", "Exiting with code 1"),
			"Cannot open /data/db",
		},
		{
			// a message line that starts with "at " is dropped as a stack frame
			"at-least-message",
			lines("Starting broker", "Loading config", "Validating listeners", "at least one listener must be configured"),
			"at least one listener",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			if d := LogDigest(c.log); !strings.Contains(d, c.want) {
				t.Errorf("digest %q does not hold %q", d, c.want)
			}
		})
	}
}
