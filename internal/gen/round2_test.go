package gen

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// Only a directive was rewritten (httpd:2.4 has ErrorLog /proc/self/fd/2 and no link in logs/):
// the item must not say that a link of the logs directory was removed.
func TestApacheLogsItemDoesNotClaimALinkThatWasNotThere(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	in.Services["web"].Observed.ApacheLogs = []observe.ApacheLog{
		{File: "/usr/local/apache2/conf/httpd.conf", Directive: "ErrorLog", Old: "/proc/self/fd/2", New: "logs/error_log"},
	}
	for _, it := range itemsOf(mustGen(t, in), "web", plan.Approximated, "apache logs") {
		if strings.Contains(it.Message, "a link of the logs directory to the console was removed") {
			t.Errorf("the item says a link was removed, but none was: %s", it.Message)
		}
	}
}

// Both kinds present: both are said; only a link: no directive is claimed.
func TestApacheLogsItemSaysOnlyTheKindsThatHappened(t *testing.T) {
	in := newInput(&fake{}, svc("web"))
	in.Services["web"].Observed.ApacheLogs = []observe.ApacheLog{{File: "/usr/local/apache2/logs/error_log", Directive: "link", Old: "/dev/stderr"}}
	for _, it := range itemsOf(mustGen(t, in), "web", plan.Approximated, "apache logs") {
		if strings.Contains(it.Message, "were rewritten to files") || !strings.Contains(it.Message, "a link of the logs directory to the console was removed") {
			t.Errorf("link only: %s", it.Message)
		}
	}
	in.Services["web"].Observed.ApacheLogs = append(in.Services["web"].Observed.ApacheLogs, observe.ApacheLog{File: "/c", Directive: "ErrorLog", Old: "/dev/stderr", New: "logs/error_log"})
	for _, it := range itemsOf(mustGen(t, in), "web", plan.Approximated, "apache logs") {
		if !strings.Contains(it.Message, "were rewritten to files") || !strings.Contains(it.Message, "a link of the logs directory to the console was removed") {
			t.Errorf("both: %s", it.Message)
		}
	}
}
