package django

import (
	"slices"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

func subject() spec.Subject {
	return spec.Subject{Obs: &observe.Result{Program: "/usr/local/bin/python3", Argv: []string{"python3", "manage.py", "runserver"}}}
}

// the card names its row by the Match, and the plan has the data of that row of the table
func TestCardLinksToItsRowByTheMatch(t *testing.T) {
	c := Card()
	m, ok := c.Applies.Func(subject())
	if !ok || m.Card != ID || m.Row != "single_process.django" || !slices.Equal(c.Rows, []string{m.Row}) {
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
	mode, has := hub.RowFor("django").Start()
	if !ok || !has || p.Row != m.Row || p.Program != "django" || p.Evidence != mode.Evidence || p.Kind != spec.Replace || len(p.Words) == 0 || p.Skipped != "" || p.Assumed != "" {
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
	if p, ok := Suggest(s.Obs.Program, s.Obs.Argv); !ok || len(p.Words) == 0 || p.Program != "django" || p.Row != Row {
		t.Errorf("suggestion = %+v, %v", p, ok)
	}
}

// django-admin is the name of the executable and not of a module: python -m django-admin starts
// nothing, and gets no advice
func TestDjangoAdminIsNotAModule(t *testing.T) {
	argv := []string{"python", "-m", "django-admin", "runserver"}
	if adv, ok := Advise("/usr/local/bin/python3", argv); ok {
		t.Errorf("advice = %+v", adv)
	}
	if p, ok := Suggest("/usr/local/bin/python3", argv); ok {
		t.Errorf("suggestion = %+v", p)
	}
}
