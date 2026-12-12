package gen

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// The base showed the first three lines; the digest drops a lower case cause on the second line.
func TestReview19StoppedLogLowercaseCause(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.StoppedEarly, o.ExitCode = true, 1
	o.StoppedLog = "entrypoint: starting app\nopen /etc/app/tls/key.pem: no such file or directory\nentrypoint: app exited with code 1\nentrypoint: cleaning up"
	p := mustGen(t, in)
	it := itemsOf(p, "web", plan.Unsupported, "observation")[0]
	if !strings.Contains(it.Message, "no such file or directory") {
		t.Errorf("message = %q", it.Message)
	}
}

// No port answered and one was not asked: the report says nothing of it.
func TestReview19NotAskedPortWithoutAnswerIsSaid(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.ExposedPorts = []int{8080}
	o.NotAskedPorts = []int{8080}
	p := mustGen(t, in)
	for _, it := range p.Report {
		if strings.Contains(it.Message, "8080") {
			return
		}
	}
	t.Errorf("port 8080 is in no item")
}
