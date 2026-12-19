package spec

import (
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
	_, err := NewRegistry(nil, Card{ID: "a"}, Card{ID: "b"}, Card{ID: "a"})
	if err == nil || !strings.Contains(err.Error(), `"a"`) {
		t.Fatalf("want an error naming a, got %v", err)
	}
}

func TestRegistryEmptyID(t *testing.T) {
	if _, err := NewRegistry(nil, Card{}); err == nil {
		t.Fatal("want an error for a card with no ID")
	}
}

func TestRegistryCycleInAfter(t *testing.T) {
	_, err := NewRegistry(nil,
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
	_, err := NewRegistry(nil,
		Card{ID: "a", Requires: []string{"b"}},
		Card{ID: "b", After: []string{"a"}})
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("want a cycle error, got %v", err)
	}
}

func TestRegistryMissingRequires(t *testing.T) {
	_, err := NewRegistry(nil, Card{ID: "jvm", Requires: []string{"libc"}})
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
	r := MustRegistry(nil,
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
	MustRegistry(nil, Card{ID: "a"}, Card{ID: "a"})
}

func TestRegistryActive(t *testing.T) {
	r := MustRegistry(nil,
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
	r := MustRegistry(nil, Card{ID: "a", Impl: planner{}}, Card{ID: "b"}, Card{ID: "c", Impl: 3})
	if got := Implementing[StartPlanner](r.Cards()); len(got) != 1 {
		t.Fatalf("want one planner, got %d", len(got))
	}
	if got := Implementing[Hubber](r.Cards()); len(got) != 0 {
		t.Fatalf("want no hubber, got %d", len(got))
	}
}
