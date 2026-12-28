package pyserver

import (
	"slices"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

func TestZZPlanCarriesTheEntrypointsOfTheRow(t *testing.T) {
	mode := hub.StartMode{Program: "x", Entrypoints: []string{"a"}, EntrypointsStay: []string{"b"}}
	p := Plan(Advice{Command: []string{"x"}}, spec.Match{Row: "single_process.x"}, mode)
	if !slices.Equal(p.Entry.Replace, []string{"a"}) || !slices.Equal(p.Entry.Stay, []string{"b"}) {
		t.Errorf("entry = %+v", p.Entry)
	}
}

func TestZZSuggestionKind(t *testing.T) {
	if p := Suggestion(Advice{Command: []string{"x"}}, "r"); p.Kind != spec.Replace {
		t.Errorf("kind = %q", p.Kind)
	}
}
