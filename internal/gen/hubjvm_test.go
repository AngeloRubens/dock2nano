package gen

import (
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
)

// A package of the hub that is used whole does not run what the image ran: the JVM that the image
// started to start the program is not a note about that package.
func TestApplyHubWholeForgetsTheJVMThatWasPassedOver(t *testing.T) {
	obs := hubWholeObs()
	obs.PassedJVM = true
	ApplyHubWhole(hubWholeUse(hub.Exact, "16.2", "16.2"), obs)
	if obs.PassedJVM {
		t.Errorf("the observation keeps PassedJVM")
	}
}
