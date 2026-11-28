package gen

import (
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// The note says which directory, how many files, why, and the flag that turns it off.
func TestJDKLibsAreSaidInANote(t *testing.T) {
	in := passedOverInput(t)
	in.Services["web"].Observed.JDKLibDir = "/opt/java/openjdk/lib"
	in.Services["web"].Observed.JDKLibs = 27
	want1(t, mustGen(t, in), "web", plan.Note, "jdk native libraries", "the observation opened only some of the .so files of the JDK (/opt/java/openjdk/lib); all of them (27 files) are carried because a code path that the observation did not run can load another one (measured: libextnet.so with Netty on Halo). --no-jdk-libs carries only the ones that were opened")
}

func TestNoJDKLibsNoteWhenNothingWasAdded(t *testing.T) {
	wantNone(t, mustGen(t, passedOverInput(t)), "web", plan.Note, "jdk native libraries")
}

// A package of the hub that is used whole does not carry the files observed from the image.
func TestApplyHubWholeForgetsTheJDKLibraries(t *testing.T) {
	obs := hubWholeObs()
	obs.JDKLibDir, obs.JDKLibs = "/opt/java/openjdk/lib", 27
	ApplyHubWhole(hubWholeUse(hub.Exact, "16.2", "16.2"), obs)
	if obs.JDKLibDir != "" || obs.JDKLibs != 0 {
		t.Errorf("the observation keeps %q %d", obs.JDKLibDir, obs.JDKLibs)
	}
}
