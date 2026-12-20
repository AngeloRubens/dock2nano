package trace

import (
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/goldentest"
)

// Golden files of the choice of the program: the program that FinalExec picks in fixed strace texts,
// compared byte for byte with internal/trace/testdata/golden. DOCK2NANO_UPDATE_GOLDEN=1 rewrites them
// (see docs/golden.md); the comparison and the checks at the end of the package are in internal/goldentest.
// Nothing in the text is replaced.

var golden = goldentest.New()

func TestMain(m *testing.M) { golden.Main(m) }

func checkGolden(t *testing.T, name, got string) { t.Helper(); golden.Check(t, name, got) }

func goldenJSON(v any) string { return goldentest.JSON(v) }
