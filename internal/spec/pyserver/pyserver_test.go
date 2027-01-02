package pyserver

import (
	"slices"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

// the plan takes both lists of entrypoints of the row: the ones that stay and the ones it replaces
func TestPlanCarriesTheEntrypointsOfTheRow(t *testing.T) {
	mode := hub.StartMode{Program: "uvicorn", Entrypoints: []string{"a"}, EntrypointsStay: []string{"b"}}
	p := Plan(Advice{Command: []string{"uvicorn"}}, spec.Match{Row: "single_process.uvicorn"}, mode)
	if !slices.Equal(p.Entry.Replace, []string{"a"}) || !slices.Equal(p.Entry.Stay, []string{"b"}) {
		t.Errorf("entry = %+v", p.Entry)
	}
}

// the suggestion of the report is a command that replaces the observed one
func TestSuggestionReplacesTheCommand(t *testing.T) {
	if p := Suggestion(Advice{Command: []string{"uvicorn"}}, "single_process.uvicorn"); p.Kind != spec.Replace {
		t.Errorf("kind = %v", p.Kind)
	}
}
