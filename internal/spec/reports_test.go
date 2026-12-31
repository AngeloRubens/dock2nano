package spec_test

import (
	"fmt"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/spec/dotnet"
	"github.com/AngeloRubens/dock2nano/internal/spec/inits"
	"github.com/AngeloRubens/dock2nano/internal/spec/nodelaunchers"
	"github.com/AngeloRubens/dock2nano/internal/spec/supervisors"
)

type items []plan.Item

func (i *items) Add(it plan.Item) { *i = append(*i, it) }

// The report-only cards are cards of the registry, each is a Reporter, and none says anything
// before an observation or about an ordinary program.
func TestReportOnlyCards(t *testing.T) {
	cards := []spec.Card{dotnet.Card(), inits.Card(), nodelaunchers.Card(), supervisors.Card()}
	if _, err := spec.NewRegistry(spec.NoCatalog, cards...); err != nil {
		t.Fatal(err)
	}
	svc := &compose.Service{Name: "web"}
	subjects := []spec.Subject{
		{Service: svc},
		{Service: svc, Obs: &observe.Result{Program: "/app/server", Argv: []string{"server"}}},
	}
	for _, c := range cards {
		r, ok := c.Impl.(spec.Reporter)
		if !ok {
			t.Errorf("card %s is not a Reporter", c.ID)
			continue
		}
		for i, s := range subjects {
			var got items
			r.Report(s, &got)
			if p, ok := c.Impl.(spec.PassedOverReporter); ok {
				p.ReportPassedOver(s, &got)
			}
			if p, ok := c.Impl.(spec.ChildReporter); ok {
				p.ReportChildren(s, false, &got)
			}
			if len(got) != 0 {
				t.Errorf("card %s, subject %d: %+v", c.ID, i, got)
			}
		}
	}
}

func TestListedAndDistinctCounted(t *testing.T) {
	var names []string
	for i := 0; i <= spec.MaxListed; i++ {
		names = append(names, fmt.Sprintf("n%d", i))
	}
	if got := spec.Listed(names[:2]); got != "n0, n1" {
		t.Errorf("Listed = %q", got)
	}
	if got := spec.Listed(names); spec.MaxListed != 20 || got[len(got)-len("n19 and 1 more"):] != "n19 and 1 more" {
		t.Errorf("Listed over the limit = %q", got)
	}
	if got := fmt.Sprint(spec.DistinctCounted([]string{"a", "b", "a"})); got != "[a (x2) b]" {
		t.Errorf("DistinctCounted = %s", got)
	}
}
