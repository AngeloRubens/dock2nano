package cmd

import (
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

// A row with settings for a configuration file needs a card that asks the recipe for that file:
// internal/gen writes the settings of any such row, and without a card cmd would fetch nothing.
func TestEveryRowWithSettingsHasACardInTheHubStep(t *testing.T) {
	programs := hub.ConfigPrograms()
	if len(programs) == 0 {
		t.Fatal("no row has settings")
	}
	for _, p := range programs {
		if part, ok := hubPart(spec.Subject{}, spec.HubCase{Program: p}); !ok || len(part.ConfigFiles) == 0 {
			t.Errorf("no card of hubCards reads the configuration of %s", p)
		}
	}
}
