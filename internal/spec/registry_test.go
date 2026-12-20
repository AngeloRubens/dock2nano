package spec

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

type fakeCat map[string]bool

func (f fakeCat) Has(k string) bool { return f[k] }

func ids(cs []Card) []string {
	var o []string
	for _, c := range cs {
		o = append(o, c.ID)
	}
	return o
}

func TestRegistryDuplicateID(t *testing.T) {
	_, err := NewRegistry(NoCatalog, Card{ID: "a"}, Card{ID: "b"}, Card{ID: "a"})
	if err == nil || !strings.Contains(err.Error(), `"a"`) {
		t.Fatalf("want an error naming a, got %v", err)
	}
}

func TestRegistryEmptyID(t *testing.T) {
	if _, err := NewRegistry(NoCatalog, Card{}); err == nil {
		t.Fatal("want an error for a card with no ID")
	}
}

func TestRegistryCycleInAfter(t *testing.T) {
	_, err := NewRegistry(NoCatalog,
		Card{ID: "a", After: []string{"b"}},
		Card{ID: "b", After: []string{"c"}},
		Card{ID: "c", After: []string{"a"}},
		Card{ID: "free"})
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("want a cycle error, got %v", err)
	}
	if strings.Contains(err.Error(), "free") {
		t.Fatalf("the card outside the cycle is named: %v", err)
	}
}

func TestRegistryCycleThroughRequires(t *testing.T) {
	_, err := NewRegistry(NoCatalog,
		Card{ID: "a", Requires: []string{"b"}},
		Card{ID: "b", After: []string{"a"}})
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("want a cycle error, got %v", err)
	}
}

func TestRegistryMissingRequires(t *testing.T) {
	_, err := NewRegistry(NoCatalog, Card{ID: "jvm", Requires: []string{"libc"}})
	if err == nil || !strings.Contains(err.Error(), `"libc"`) {
		t.Fatalf("want an error naming libc, got %v", err)
	}
}

func TestRegistryMissingRow(t *testing.T) {
	cat := fakeCat{"single_process.nginx": true}
	if _, err := NewRegistry(cat, Card{ID: "nginx", Section: "single_process.nginx", Rows: []string{"single_process.nginx"}}); err != nil {
		t.Fatalf("a card with an existing row: %v", err)
	}
	_, err := NewRegistry(cat, Card{ID: "nginx", Rows: []string{"single_process.nginx", "single_process.gone"}})
	if err == nil || !strings.Contains(err.Error(), "single_process.gone") {
		t.Fatalf("want an error naming the row, got %v", err)
	}
}

func TestRegistryMissingSection(t *testing.T) {
	cat := fakeCat{}
	_, err := NewRegistry(cat, Card{ID: "g", Section: "single_process.gunicorn"})
	if err == nil || !strings.Contains(err.Error(), "single_process.gunicorn") {
		t.Fatalf("want an error naming the section, got %v", err)
	}
}

func TestRegistryOrder(t *testing.T) {
	r := MustRegistry(NoCatalog,
		Card{ID: "jvm", Requires: []string{"libc"}, After: []string{"libc"}},
		Card{ID: "report"},
		Card{ID: "libc"},
		Card{ID: "hub", After: []string{"startmode", "absent"}},
		Card{ID: "startmode"})
	got := ids(r.Cards())
	want := []string{"report", "libc", "jvm", "startmode", "hub"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
}

func TestRegistryMustPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("MustRegistry did not panic on a duplicate")
		}
	}()
	MustRegistry(NoCatalog, Card{ID: "a"}, Card{ID: "a"})
}

func TestRegistryActive(t *testing.T) {
	r := MustRegistry(NoCatalog,
		Card{ID: "libc", Off: []string{"no-libc-swap"}},
		Card{ID: "jvm", Requires: []string{"libc"}, Off: []string{"no-jvm-swap"}},
		Card{ID: "hub", Off: []string{"no-hub"}})
	if got := ids(r.Active(nil)); !reflect.DeepEqual(got, []string{"libc", "jvm", "hub"}) {
		t.Fatalf("no flags: %v", got)
	}
	if got := ids(r.Active(map[string]bool{"no-libc-swap": true})); !reflect.DeepEqual(got, []string{"hub"}) {
		t.Fatalf("libc off must turn jvm off: %v", got)
	}
	if got := ids(r.Active(map[string]bool{"no-hub": true, "no-jvm-swap": true})); !reflect.DeepEqual(got, []string{"libc"}) {
		t.Fatalf("flags: %v", got)
	}
}

type planner struct{}

func (planner) PlanStart(Subject) (StartPlan, bool) { return StartPlan{}, false }

func TestImplementing(t *testing.T) {
	r := MustRegistry(NoCatalog, Card{ID: "a", Impl: planner{}}, Card{ID: "b"}, Card{ID: "c", Impl: 3})
	if got := Implementing[StartPlanner](r.Cards()); len(got) != 1 {
		t.Fatalf("want one planner, got %d", len(got))
	}
	if got := Implementing[Hubber](r.Cards()); len(got) != 0 {
		t.Fatalf("want no hubber, got %d", len(got))
	}
}

type idPlanner struct{ id string }

func (p idPlanner) PlanStart(Subject) (StartPlan, bool) { return StartPlan{Program: p.id}, true }

func TestRegistrySelfLoopAfter(t *testing.T) {
	if _, err := NewRegistry(NoCatalog, Card{ID: "a", After: []string{"a"}}); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("self After: %v", err)
	}
}

func TestRegistrySelfLoopRequires(t *testing.T) {
	if _, err := NewRegistry(NoCatalog, Card{ID: "a", Requires: []string{"a"}}); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("self Requires: %v", err)
	}
}

func TestRegistryLongCycle(t *testing.T) {
	var cs []Card
	n := 60
	for i := 0; i < n; i++ {
		cs = append(cs, Card{ID: fmt.Sprintf("c%02d", i), After: []string{fmt.Sprintf("c%02d", (i+1)%n)}})
	}
	cs = append(cs, Card{ID: "free"})
	_, err := NewRegistry(NoCatalog, cs...)
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("long cycle: %v", err)
	}
	if !strings.Contains(err.Error(), "c00") || !strings.Contains(err.Error(), "c59") || strings.Contains(err.Error(), "free") {
		t.Fatalf("names: %v", err)
	}
}

func TestRegistryLongChainReversed(t *testing.T) {
	var cs []Card
	n := 200
	for i := 0; i < n; i++ {
		c := Card{ID: fmt.Sprintf("c%03d", i)}
		if i+1 < n {
			c.After = []string{fmt.Sprintf("c%03d", i+1)}
		}
		cs = append(cs, c)
	}
	r, err := NewRegistry(NoCatalog, cs...)
	if err != nil {
		t.Fatal(err)
	}
	got := ids(r.Cards())
	for i := 0; i < n; i++ {
		if got[i] != fmt.Sprintf("c%03d", n-1-i) {
			t.Fatalf("pos %d: %s", i, got[i])
		}
	}
}

func TestRegistryStableOrder(t *testing.T) {
	r := MustRegistry(NoCatalog, Card{ID: "z"}, Card{ID: "m"}, Card{ID: "a"}, Card{ID: "k"})
	if got := ids(r.Cards()); !reflect.DeepEqual(got, []string{"z", "m", "a", "k"}) {
		t.Fatalf("unconstrained order changed: %v", got)
	}
	r = MustRegistry(NoCatalog, Card{ID: "a", After: []string{"c"}}, Card{ID: "b"}, Card{ID: "c"})
	if got := ids(r.Cards()); !reflect.DeepEqual(got, []string{"b", "c", "a"}) {
		t.Fatalf("got %v", got)
	}
	var first []string
	for i := 0; i < 50; i++ {
		var cs []Card
		for j := 0; j < 30; j++ {
			c := Card{ID: fmt.Sprintf("n%02d", j)}
			if j%3 == 0 && j+5 < 30 {
				c.After = []string{fmt.Sprintf("n%02d", j+5)}
			}
			if j%7 == 0 && j+2 < 30 {
				c.Requires = []string{fmt.Sprintf("n%02d", j+2)}
			}
			cs = append(cs, c)
		}
		g := ids(MustRegistry(NoCatalog, cs...).Cards())
		if first == nil {
			first = g
		} else if !reflect.DeepEqual(first, g) {
			t.Fatalf("not deterministic")
		}
	}
}

func TestRegistryRequiresOrdersAlone(t *testing.T) {
	r := MustRegistry(NoCatalog, Card{ID: "jvm", Requires: []string{"libc"}}, Card{ID: "libc"})
	if got := ids(r.Cards()); !reflect.DeepEqual(got, []string{"libc", "jvm"}) {
		t.Fatalf("got %v", got)
	}
}

func TestRegistryAfterOrdersAlone(t *testing.T) {
	r := MustRegistry(NoCatalog, Card{ID: "hub", After: []string{"mode"}}, Card{ID: "mode"})
	if got := ids(r.Cards()); !reflect.DeepEqual(got, []string{"mode", "hub"}) {
		t.Fatalf("got %v", got)
	}
}

func TestRegistryActiveChain(t *testing.T) {
	r := MustRegistry(NoCatalog,
		Card{ID: "c", Requires: []string{"b"}},
		Card{ID: "b", Requires: []string{"a"}},
		Card{ID: "a", Off: []string{"x"}},
		Card{ID: "d"})
	if got := ids(r.Active(map[string]bool{"x": true})); !reflect.DeepEqual(got, []string{"d"}) {
		t.Fatalf("chain: %v", got)
	}
	if got := ids(r.Active(nil)); !reflect.DeepEqual(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("none: %v", got)
	}
	if got := ids(r.Active(map[string]bool{"x": false})); len(got) != 4 {
		t.Fatalf("false flag: %v", got)
	}
}

func TestRegistryActiveOff(t *testing.T) {
	r := MustRegistry(NoCatalog, Card{ID: "a", Off: []string{"x", "y"}}, Card{ID: "b"})
	if got := ids(r.Active(map[string]bool{"y": true})); !reflect.DeepEqual(got, []string{"b"}) {
		t.Fatalf("got %v", got)
	}
}

func TestRegistryEmptyAndSingle(t *testing.T) {
	r := MustRegistry(NoCatalog)
	if len(r.Cards()) != 0 || len(r.Active(nil)) != 0 {
		t.Fatal("empty")
	}
	if _, ok := r.Card("x"); ok {
		t.Fatal("found in empty")
	}
	r = MustRegistry(NoCatalog, Card{ID: "one"})
	c, ok := r.Card("one")
	if !ok || c.ID != "one" || len(r.Cards()) != 1 {
		t.Fatal("single")
	}
}

func TestRegistryCardLookupAfterReorder(t *testing.T) {
	r := MustRegistry(NoCatalog, Card{ID: "a", After: []string{"c"}, Section: "sa"}, Card{ID: "b", Section: "sb"}, Card{ID: "c", Section: "sc"})
	for _, id := range []string{"a", "b", "c"} {
		c, ok := r.Card(id)
		if !ok || c.ID != id || c.Section != "s"+id {
			t.Fatalf("Card(%s) = %+v", id, c)
		}
	}
}

func TestRegistryCaseSensitive(t *testing.T) {
	if _, err := NewRegistry(NoCatalog, Card{ID: "A"}, Card{ID: "a"}); err != nil {
		t.Fatalf("A and a: %v", err)
	}
	if _, err := NewRegistry(NoCatalog, Card{ID: "a", Requires: []string{"A"}}); err == nil {
		t.Fatal("Requires A with only a must fail")
	}
}

func TestRegistryCardsIsACopyOfTheSlice(t *testing.T) {
	r := MustRegistry(NoCatalog, Card{ID: "a"}, Card{ID: "b"})
	x := r.Cards()
	x[0] = Card{ID: "zz"}
	if got := ids(r.Cards()); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("got %v", got)
	}
}

func TestRegistryImplementing(t *testing.T) {
	r := MustRegistry(NoCatalog,
		Card{ID: "a", Impl: idPlanner{"a"}}, Card{ID: "n"}, Card{ID: "b", Impl: idPlanner{"b"}},
		Card{ID: "p", Impl: &idPlanner{"p"}}, Card{ID: "c", Impl: idPlanner{"c"}})
	got := Implementing[StartPlanner](r.Cards())
	if len(got) != 4 {
		t.Fatalf("want 4, got %d", len(got))
	}
	var order []string
	for _, g := range got {
		p, _ := g.PlanStart(Subject{})
		order = append(order, p.Program)
	}
	if order[0] != "a" || order[1] != "b" || order[2] != "p" || order[3] != "c" {
		t.Fatalf("order %v", order)
	}
	if got := Implementing[StartPlanner](nil); len(got) != 0 {
		t.Fatal("nil cards")
	}
}

func TestRegistryMissingRequiresBeatsCycleReport(t *testing.T) {
	_, err := NewRegistry(NoCatalog, Card{ID: "a", Requires: []string{"ghost"}}, Card{ID: "b", After: []string{"b"}})
	if err == nil || !strings.Contains(err.Error(), "ghost") {
		t.Fatalf("got %v", err)
	}
}

func TestRegistryNilCatalogRefused(t *testing.T) {
	if _, err := NewRegistry(nil, Card{ID: "a"}); err == nil || !strings.Contains(err.Error(), "NoCatalog") {
		t.Fatalf("nil catalog: %v", err)
	}
	if _, err := NewRegistry(NoCatalog, Card{ID: "a", Section: "nope", Rows: []string{"nope"}}); err != nil {
		t.Fatalf("NoCatalog skips the checks: %v", err)
	}
	if _, err := NewRegistry(fakeCat{}, Card{ID: "a", Section: "nope"}); err == nil {
		t.Fatal("an empty catalog must check")
	}
	var typed fakeCat // a nil map in a non-nil interface is a catalog, and it checks
	if _, err := NewRegistry(typed, Card{ID: "a", Section: "nope"}); err == nil {
		t.Fatal("a typed nil catalog must check")
	}
}

func TestRegistryUnknownAfter(t *testing.T) {
	r := MustRegistry(NoCatalog,
		Card{ID: "a", After: []string{"ghost", "b"}},
		Card{ID: "b", After: []string{"other"}},
		Card{ID: "c"})
	got := r.UnknownAfter()
	want := []string{"b after other", "a after ghost"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	got[0] = "changed"
	if r.UnknownAfter()[0] != "b after other" {
		t.Fatal("UnknownAfter gives out its own list")
	}
	if len(MustRegistry(NoCatalog, Card{ID: "a"}).UnknownAfter()) != 0 {
		t.Fatal("no unknown After expected")
	}
}

func fullCard() Card {
	return Card{
		ID: "a", Rows: []string{"r1"}, After: []string{"x"}, Requires: []string{"x"}, Off: []string{"f"},
		Applies: Matcher{
			Programs: []string{"p"}, Images: []string{"i"}, EnvNames: []string{"E"}, Words: []string{"w"},
			Invoke: []Invocation{{Module: "m"}},
		},
	}
}

func scribble(c Card) {
	c.Rows[0], c.After[0], c.Requires[0], c.Off[0] = "z", "z", "z", "z"
	c.Applies.Programs[0], c.Applies.Images[0], c.Applies.EnvNames[0], c.Applies.Words[0] = "z", "z", "z", "z"
	c.Applies.Invoke[0].Module = "z"
}

func checkFull(t *testing.T, r *Registry) {
	t.Helper()
	c, _ := r.Card("a")
	if !reflect.DeepEqual(c, fullCard()) {
		t.Fatalf("the registry changed: %+v", c)
	}
}

func regWithX() *Registry {
	return MustRegistry(NoCatalog, Card{ID: "x"}, fullCard())
}

func TestRegistryCardsAreCopies(t *testing.T) {
	r := regWithX()
	for _, c := range r.Cards() {
		if c.ID == "a" {
			scribble(c)
		}
	}
	checkFull(t, r)
}

func TestRegistryCardIsACopy(t *testing.T) {
	r := regWithX()
	c, _ := r.Card("a")
	scribble(c)
	checkFull(t, r)
}

func TestRegistryActiveAreCopies(t *testing.T) {
	r := regWithX()
	for _, c := range r.Active(nil) {
		if c.ID == "a" {
			scribble(c)
		}
	}
	checkFull(t, r)
}

func TestRegistryInputIsCopied(t *testing.T) {
	c := fullCard()
	r := MustRegistry(NoCatalog, Card{ID: "x"}, c)
	scribble(c)
	checkFull(t, r)
}

func TestRegistryCheckMatch(t *testing.T) {
	c := Card{ID: "gunicorn", Rows: []string{"single_process.gunicorn"}}
	if err := c.CheckMatch(Match{Card: "gunicorn", Row: "single_process.gunicorn"}); err != nil {
		t.Fatal(err)
	}
	if err := c.CheckMatch(Match{Card: "gunicorn"}); err != nil {
		t.Fatalf("a card with no row: %v", err)
	}
	if err := c.CheckMatch(Match{Card: "gunicorn", Row: "single_process.uvicorn"}); err == nil || !strings.Contains(err.Error(), "single_process.uvicorn") {
		t.Fatalf("a row that is not in Rows: %v", err)
	}
	if err := c.CheckMatch(Match{Card: "other", Row: "single_process.gunicorn"}); err == nil {
		t.Fatal("a match of another card must fail")
	}
}
