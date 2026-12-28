package cmd

import (
	"slices"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/gen"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

// The start plan that startModeStep gives to spec.ApplyStart is made of the rows of the table: these tests
// read it from the three functions that build it, so that a row that is read into another field is seen.

func TestStartPlanOfAnAddedRow(t *testing.T) {
	res := &observe.Result{Program: "/usr/local/apache2/bin/httpd", Argv: []string{"httpd", "-DFOREGROUND"}}
	sm, words, row := addedStartMode(res)
	if sm == nil {
		t.Fatal("httpd has a row of added arguments")
	}
	p := startPlanOf(sm, words, row, spec.Added, false)
	if p.Kind != spec.Added || p.Program != "httpd" || p.Row != "single_process.httpd" {
		t.Errorf("plan %+v", p)
	}
	if want := []string{"httpd", "-DONE_PROCESS", "-DFOREGROUND"}; !slices.Equal(p.Words, want) {
		t.Errorf("Words %q, want %q", p.Words, want)
	}
	if !slices.Equal(p.Args, []string{"-DONE_PROCESS"}) || !slices.Equal(p.When, []string{"-DFOREGROUND"}) || p.Evidence == "" {
		t.Errorf("Args %q When %q Evidence %q", p.Args, p.When, p.Evidence)
	}
	// an Added plan is not a replacement of the command
	out := startModeOf(p)
	if len(out.Replace) != 0 || !slices.Equal(out.Args, p.Args) || !slices.Equal(out.When, p.When) || out.Program != "httpd" {
		t.Errorf("start mode %+v", out)
	}
}

func TestStartPlanOfARewriteRowCarriesTheEntrypointsOfTheRow(t *testing.T) {
	res := &observe.Result{Program: "/usr/local/sbin/haproxy", Argv: []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}}
	sm, words, row, byOption := replacedStartMode(res)
	if sm == nil || !byOption {
		t.Fatalf("haproxy -W has a row that rewrites: %+v %v", sm, byOption)
	}
	p := startPlanOf(sm, words, row, spec.Rewrite, byOption)
	if p.Row != "single_process.haproxy" || p.Kind != spec.Rewrite || !p.ByOption {
		t.Errorf("plan %+v", p)
	}
	if !slices.Equal(p.Entry.Replace, []string{"docker-entrypoint.sh"}) || len(p.Entry.Stay) != 0 {
		t.Errorf("Entry %+v", p.Entry)
	}
	if want := []string{"haproxy", "-db", "-f", "/c.cfg"}; !slices.Equal(p.Words, want) {
		t.Errorf("Words %q, want %q", p.Words, want)
	}
	if p.Reason == "" || p.Evidence == "" {
		t.Errorf("Reason %q Evidence %q", p.Reason, p.Evidence)
	}
	// the report tells the command that replaces the observed one
	if out := startModeOf(p); !slices.Equal(out.Replace, p.Words) || !out.ByOption {
		t.Errorf("start mode %+v", out)
	}
}

func TestStartPlanOfARowThatStaysIsReadIntoStay(t *testing.T) {
	res := &observe.Result{Program: "/usr/sbin/apache2", Argv: []string{"apache2", "-DFOREGROUND"}}
	sm, words, row, byOption := replacedStartMode(res)
	if sm == nil {
		t.Fatal("apache2 has a row that rewrites")
	}
	p := startPlanOf(sm, words, row, spec.Rewrite, byOption)
	// Row is the key of the catalog row, as the card of apache writes it
	if p.Row != "single_process.apache2" {
		t.Errorf("Row %q", p.Row)
	}
	if !slices.Equal(p.Entry.Stay, []string{"docker-php-entrypoint"}) || len(p.Entry.Replace) != 0 {
		t.Errorf("Entry %+v", p.Entry)
	}
}

func TestStartPlanOfASingleProcessRowKeepsTheAssumption(t *testing.T) {
	res := &observe.Result{Program: "/usr/local/bin/python3.12", Argv: []string{"python3", "/usr/local/bin/gunicorn", "-k", "uvicorn.workers.UvicornWorker", "app:app"}, Children: 2}
	sm, words, row, byOption := replacedStartMode(res)
	if sm == nil || sm.Skipped != "" {
		t.Fatalf("gunicorn with a uvicorn worker has a command: %+v", sm)
	}
	p := startPlanOf(sm, words, row, spec.Replace, byOption)
	if p.Row != "single_process.gunicorn" || p.Assumed == "" || p.Assumed != sm.Assumed || p.Reason != sm.Reason {
		t.Errorf("plan %+v", p)
	}
	if !slices.Equal(p.Entry.Replace, []string{"gunicorn"}) {
		t.Errorf("Entry %+v", p.Entry)
	}
	if out := startModeOf(p); out.Assumed != p.Assumed || !slices.Equal(out.Replace, words) {
		t.Errorf("start mode %+v", out)
	}
}

func TestStartModeOfCarriesWhatApplyStartDecided(t *testing.T) {
	p := spec.StartPlan{Program: "haproxy", Kind: spec.Rewrite, Words: []string{"haproxy", "-db"}, Skipped: "why", EntrypointWas: []string{"e.sh"}, ByOption: true, Reason: "r", Evidence: "ev", Assumed: "a"}
	want := &gen.StartMode{Program: "haproxy", Replace: []string{"haproxy", "-db"}, Skipped: "why", EntrypointWas: []string{"e.sh"}, ByOption: true, Reason: "r", Evidence: "ev", Assumed: "a"}
	got := startModeOf(p)
	if got.Program != want.Program || !slices.Equal(got.Replace, want.Replace) || got.Skipped != want.Skipped || !slices.Equal(got.EntrypointWas, want.EntrypointWas) || got.ByOption != want.ByOption || got.Reason != want.Reason || got.Evidence != want.Evidence || got.Assumed != want.Assumed {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
