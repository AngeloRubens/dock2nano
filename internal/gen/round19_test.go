package gen

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// The first version showed the first three lines; a cause in lower case on the second line is one of them.
func TestStoppedLogLowercaseCause(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.StoppedEarly, o.ExitCode = true, 1
	o.StoppedLog = "entrypoint: starting app\nopen /etc/app/tls/key.pem: no such file or directory\nentrypoint: app exited with code 1\nentrypoint: cleaning up"
	o.StoppedHeadBytes = observe.HeadBytes(o.StoppedLog)
	p := mustGen(t, in)
	it := itemsOf(p, "web", plan.Unsupported, "observation")[0]
	if !strings.Contains(it.Message, "no such file or directory") {
		t.Errorf("message = %q", it.Message)
	}
}

// No port answered and one was not asked: the report says it.
func TestNotAskedPortWithoutAnswerIsSaid(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.ExposedPorts = []int{8080}
	o.NotAskedPorts = []int{8080}
	p := mustGen(t, in)
	want1(t, p, "web", plan.Note, "listening", "no port answered while the program was observed; not asked: 8080")
}

// A port that is not in EXPOSE and was not asked: no advice to raise the time; one of EXPOSE has it.
func TestNotAskedPortOutsideExposeHasNoAdvice(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.NotAskedPorts = []int{34283}
	p := mustGen(t, in)
	want1(t, p, "web", plan.Note, "listening", "not asked: 34283 (the time of the observation was up)")
	if m := itemsOf(p, "web", plan.Note, "listening")[0].Message; strings.Contains(m, "--seconds") {
		t.Errorf("message = %q", m)
	}
	in = newInput(&fake{}, svc("web"))
	o = in.Services["web"].Observed
	o.ExposedPorts, o.NotAskedPorts = []int{1883}, []int{1883, 34283}
	want1(t, mustGen(t, in), "web", plan.Note, "listening", "not asked: 1883, 34283 (the time of the observation was up, for 1883 raise --seconds)")
}

// On a stop the report holds the log once: the item of the observation has it, the warning of the
// observation (the same text of observe.noteStopped) does not repeat it (ghost of the corpus, run
// 48882818067: report.txt lines 4 and 18).
func TestStoppedLogIsInTheReportOnce(t *testing.T) {
	const cause = "Error: ENOENT: no such file or directory, open '/var/lib/ghost/content/config.production.json'"
	log := "[2026-12-12 10:00:00] INFO Ghost starting\n" + cause + "\n[2026-12-12 10:00:01] ERROR Ghost has shut down\nYour site is now offline"
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.StoppedEarly, o.ExitCode, o.StoppedLog = true, 2, log
	o.StoppedHeadBytes = observe.HeadBytes(o.StoppedLog)
	o.StopWarning = "the container stopped with status 2 before the end of the observation; the program chosen is the last one it started, not necessarily a server: " + observe.LogDigest(log, observe.HeadBytes(log))
	o.Warnings = []string{o.StopWarning,
		"port 2368 could not be asked for /: connection refused"}
	p := mustGen(t, in)
	n := 0
	for _, it := range p.Report {
		n += strings.Count(it.Message, "ENOENT")
	}
	if n != 1 {
		t.Errorf("the log is %d times in the report: %+v", n, p.Report)
	}
	want1(t, p, "web", plan.Unsupported, "observation", "ENOENT")
	// the other warnings stay
	want1(t, p, "web", plan.Note, "observe", "port 2368 could not be asked")
	// the usage note of the stop is not lost with the warning
	o.StoppedLog = "Usage: tool <command>\nrun tool --help"
	o.StoppedHeadBytes = observe.HeadBytes(o.StoppedLog)
	o.StopWarning = "the container stopped with status 2 before the end of the observation; the program chosen is the last one it started, not necessarily a server: " + observe.LogDigest(o.StoppedLog, o.StoppedHeadBytes) + ". " + observe.UsageNote
	o.StoppedUsage = true
	o.Warnings = []string{o.StopWarning}
	p = mustGen(t, in)
	want1(t, p, "web", plan.Note, "observe", "The program printed its usage")
	if m := itemsOf(p, "web", plan.Note, "observe")[0].Message; strings.Contains(m, "Usage: tool") {
		t.Errorf("the log is in the note: %q", m)
	}
	// a stop whose log is empty has no digest to repeat: the warning is kept
	o.StoppedLog = ""
	o.StoppedHeadBytes = observe.HeadBytes(o.StoppedLog)
	o.Warnings = []string{"the container stopped with status 2 before the end of the observation; the program chosen is the last one it started, not necessarily a server"}
	want1(t, mustGen(t, in), "web", plan.Note, "observe", "the container stopped with status 2")
}
