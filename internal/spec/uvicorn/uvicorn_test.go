package uvicorn

import (
	"slices"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

func subject() spec.Subject {
	return spec.Subject{Obs: &observe.Result{Program: "/usr/local/bin/uvicorn", Argv: []string{"uvicorn", "app:app", "--workers", "4"}}}
}

// the card names its row by the Match, and the plan has the data of that row of the table
func TestCardLinksToItsRowByTheMatch(t *testing.T) {
	c := Card()
	m, ok := c.Applies.Func(subject())
	if !ok || m.Card != ID || m.Row != "single_process.uvicorn" || !slices.Equal(c.Rows, []string{m.Row}) {
		t.Fatalf("match = %+v, %v; rows %q", m, ok, c.Rows)
	}
	if p, ok := c.Applies.Func(spec.Subject{}); ok {
		t.Errorf("match with no observation: %+v", p)
	}
	planners := spec.Implementing[spec.StartPlanner]([]spec.Card{c})
	if len(planners) != 1 {
		t.Fatalf("planners = %d", len(planners))
	}
	p, ok := planners[0].PlanStart(subject())
	mode, has := hub.RowFor("uvicorn").Start()
	if !ok || !has || p.Row != m.Row || p.Program != "uvicorn" || p.Evidence != mode.Evidence || p.Kind != spec.Replace || len(p.Words) == 0 || p.Skipped != "" || p.Assumed != "" {
		t.Fatalf("plan = %+v, %v", p, ok)
	}
}

// a server whose row is not in the table has no plan to apply; the report still suggests a command
func TestCardWithoutARowGivesNoPlan(t *testing.T) {
	none := card(func(string) (hub.StartMode, bool) { return hub.StartMode{}, false })
	if p, ok := spec.Implementing[spec.StartPlanner]([]spec.Card{none})[0].PlanStart(subject()); ok {
		t.Errorf("plan = %+v", p)
	}
	s := subject()
	if p, ok := Suggest(s.Obs.Program, s.Obs.Argv); !ok || len(p.Words) == 0 || p.Program != "uvicorn" || p.Row != Row {
		t.Errorf("suggestion = %+v, %v", p, ok)
	}
}
