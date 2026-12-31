package gunicorn

import (
	"slices"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

// tableCatalog is the rows of the start modes, as the registry asks for them.
type tableCatalog struct{}

func (tableCatalog) Has(key string) bool {
	name, ok := strings.CutPrefix(key, "single_process.")
	if !ok {
		return false
	}
	_, ok = hub.RowFor(name).Start()
	return ok
}

func gunicornSubject(env ...string) spec.Subject {
	return spec.Subject{Obs: &observe.Result{
		Program: "/usr/local/bin/python3",
		Argv:    []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "app:app"},
		Env:     env,
	}}
}

func planner1(t *testing.T, c spec.Card) spec.StartPlanner {
	t.Helper()
	planners := spec.Implementing[spec.StartPlanner]([]spec.Card{c})
	if len(planners) != 1 {
		t.Fatalf("planners = %d", len(planners))
	}
	return planners[0]
}

// the card names its row in the table by the Match, and the plan has the data of that row
func TestCardLinksToItsRowByTheMatch(t *testing.T) {
	r, err := spec.NewRegistry(tableCatalog{}, Card())
	if err != nil {
		t.Fatal(err)
	}
	c, ok := r.Card(ID)
	if !ok || c.Family != spec.Server || !slices.Equal(c.Rows, []string{"single_process.gunicorn"}) || c.Applies.Func == nil {
		t.Fatalf("card = %+v, %v", c, ok)
	}
	m, ok := c.Applies.Func(gunicornSubject())
	if !ok || m.Card != ID || m.Row != "single_process.gunicorn" {
		t.Fatalf("match = %+v, %v", m, ok)
	}
	if err := c.CheckMatch(m); err != nil {
		t.Error(err)
	}
	for _, s := range []spec.Subject{{}, {Obs: &observe.Result{Program: "/usr/local/bin/uvicorn", Argv: []string{"uvicorn", "app:app"}}}} {
		if m, ok := c.Applies.Func(s); ok {
			t.Errorf("match of another program: %+v", m)
		}
		if p, ok := planner1(t, c).PlanStart(s); ok {
			t.Errorf("plan of another program: %+v", p)
		}
	}
	p, ok := planner1(t, c).PlanStart(gunicornSubject("PORT=5000"))
	mode, has := hub.RowFor("gunicorn").Start()
	if !ok || !has || p.Row != m.Row || p.Program != "gunicorn" || p.Evidence != mode.Evidence || !slices.Equal(p.Entry.Replace, mode.Entrypoints) || p.Kind != spec.Replace {
		t.Fatalf("plan = %+v, %v", p, ok)
	}
	if !slices.Contains(p.Words, "5000") || !strings.Contains(p.Assumed, "0.0.0.0:5000") {
		t.Errorf("plan = %+v", p)
	}
}

// a server whose row is not in the table, or whose row is not one whose command a card builds, has
// no plan to apply; the report still suggests a command
func TestCardWithoutARowGivesNoPlan(t *testing.T) {
	for name, lookup := range map[string]func(string) (hub.StartMode, bool){
		"no row": func(string) (hub.StartMode, bool) { return hub.StartMode{}, false },
		"a row that rewrites": func(string) (hub.StartMode, bool) {
			return hub.StartMode{Program: "gunicorn", Command: hub.StartCommandRewrite}, true
		},
	} {
		if p, ok := planner1(t, card(lookup)).PlanStart(gunicornSubject()); ok {
			t.Errorf("%s: plan = %+v", name, p)
		}
	}
	// the name that is looked up is the one of the row of the Match
	var asked []string
	planner1(t, card(func(program string) (hub.StartMode, bool) {
		asked = append(asked, program)
		return hub.StartMode{}, false
	})).PlanStart(gunicornSubject())
	if !slices.Equal(asked, []string{"gunicorn"}) {
		t.Errorf("asked = %q", asked)
	}
	s := gunicornSubject()
	if p, ok := Suggest(s.Obs.Program, s.Obs.Argv); !ok || len(p.Words) == 0 || p.Program != "gunicorn" || p.Row != Row || p.Assumed != "host and port" {
		t.Errorf("suggestion = %+v, %v", p, ok)
	}
}

// the environment is checked for the plan that is applied, not for the suggestion
func TestEnvironmentWithholdsThePlanOnly(t *testing.T) {
	p, ok := planner1(t, Card()).PlanStart(gunicornSubject("GUNICORN_CMD_ARGS=--certfile=/c.pem"))
	if !ok || len(p.Words) != 0 || !strings.Contains(p.Skipped, "GUNICORN_CMD_ARGS") || strings.Contains(p.Skipped, "c.pem") || p.Assumed != "" {
		t.Errorf("plan = %+v, %v", p, ok)
	}
}
