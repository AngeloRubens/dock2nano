package gen

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

func review21Stopped(t *testing.T, code int, warnings ...string) *plan.Plan {
	t.Helper()
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.StoppedEarly, o.ExitCode = true, code
	o.StoppedLog = "starting\nError: connect ECONNREFUSED 10.0.0.5:5432\nexiting"
	o.Warnings = warnings
	return mustGen(t, in)
}

func review21Has(p *plan.Plan, sub string) bool {
	for _, it := range p.Report {
		if strings.Contains(it.Message, sub) {
			return true
		}
	}
	return false
}

// cmd/hub.go adds warnings of its own that begin with "the container stopped with status": they
// are not the warning of noteStopped and carry no log, and they must stay in the report.
func TestReview21HubStopWarningsAreKept(t *testing.T) {
	stop := "the container stopped with status 1 before the end of the observation; the program chosen is the last one it started, not necessarily a server: starting | Error: connect ECONNREFUSED 10.0.0.5:5432 | exiting"
	held := "the container stopped with status 1 while the services it needs (db) were not running; the stop may be that, so the hub was not consulted for it"
	up := "the container stopped with status 1 although the services it needs (db) were running; the stop may be a problem of a dependency (credentials, a schema, a name) or of the configuration, not of the program"
	p := review21Stopped(t, 1, stop, held)
	if !review21Has(p, "while the services it needs (db) were not running") {
		t.Errorf("the warning of the held stop is lost: %+v", p.Report)
	}
	p = review21Stopped(t, 1, stop, up)
	if !review21Has(p, "although the services it needs (db) were running") {
		t.Errorf("the warning of the stop with the services running is lost: %+v", p.Report)
	}
}

// A stop whose status could not be read: the warning says why ("unknown (...)"), the item says
// -1. Skipping the warning loses the reason.
func TestReview21UnknownStatusReasonIsKept(t *testing.T) {
	w := "the container stopped with status unknown (docker wait: unexpected EOF) before the end of the observation; the program chosen is the last one it started, not necessarily a server: starting | Error: connect ECONNREFUSED 10.0.0.5:5432 | exiting"
	p := review21Stopped(t, -1, w)
	if !review21Has(p, "unknown (docker wait: unexpected EOF)") {
		t.Errorf("the reason of the unknown status is lost: %+v", p.Report)
	}
}

// Nothing answered and the port of EXPOSE was cut short: observe warns "port N was not asked" and
// gen says "no port answered ...; not asked: N": the same fact twice in the report.
func TestReview21NotAskedPortIsSaidOnce(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.ExposedPorts, o.NotAskedPorts = []int{8080}, []int{8080}
	o.Warnings = []string{"port 8080 was not asked for /: the time of the observation was up; raise --seconds"}
	p := mustGen(t, in)
	n := 0
	for _, it := range p.Report {
		if strings.Contains(it.Message, "8080") && strings.Contains(it.Message, "not asked") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the port that was not asked is said %d times: %+v", n, p.Report)
	}
}

// A port seen listening, not in EXPOSE, not asked because the time was up, while EXPOSE answered:
// nothing in the report names it.
func TestReview21UnaskedPortIsNotSilentWhenAnotherAnswered(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.ExposedPorts, o.AnsweredPorts, o.NotAskedPorts = []int{8080}, []int{8080}, []int{9090}
	p := mustGen(t, in)
	if !review21Has(p, "9090") {
		t.Errorf("port 9090 is in no item: %+v", p.Report)
	}
}

// A port of EXPOSE cut short while another answered: the rule of the round says that the advice to
// raise --seconds is for the ports of EXPOSE.
func TestReview21UnaskedExposedPortGetsTheAdviceWhenAnotherAnswered(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.ExposedPorts, o.AnsweredPorts, o.NotAskedPorts = []int{8080, 8443}, []int{8080}, []int{8443}
	p := mustGen(t, in)
	want1(t, p, "web", plan.Note, "listening", "raise --seconds")
}
