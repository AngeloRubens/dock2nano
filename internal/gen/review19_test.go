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
