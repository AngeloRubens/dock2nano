package gen

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// The first version showed the first three lines; a cause in lower case on the second line is one of them.
func TestStoppedLogLowercaseCause(t *testing.T) {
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

// No port answered and one was not asked: the report says it.
func TestNotAskedPortWithoutAnswerIsSaid(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	o := in.Services["web"].Observed
	o.ExposedPorts = []int{8080}
	o.NotAskedPorts = []int{8080}
	p := mustGen(t, in)
	want1(t, p, "web", plan.Note, "listening", "no port answered while the program was observed; not asked: 8080")
}
