package gen

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/goldentest"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// Golden files of the generator: the plan that Generate gives for fixed inputs, in JSON with the keys of
// maps sorted, compared byte for byte with internal/gen/testdata/golden. DOCK2NANO_UPDATE_GOLDEN=1
// rewrites them (see docs/golden.md); the comparison and the checks at the end of the package are in
// internal/goldentest. Before the comparison the directory that t.TempDir made for the sysroot of the
// observation of a service (a base whose name holds "Test") is replaced by <TEMP>/NAME, with the name of
// the service, and other numbered directories of the same base by <TEMP>/1, <TEMP>/2... in the order of
// appearance; nothing else is changed.

var golden = goldentest.New()

func TestMain(m *testing.M) { golden.Main(m) }

func checkGolden(t *testing.T, name, got string) { t.Helper(); golden.Check(t, name, got) }

func goldenJSON(v any) string { return goldentest.JSON(v) }

func slug(s string) string { return goldentest.Slug(s) }

var tempNumbers = regexp.MustCompile(`<TEMP>/\d{3}\b`)

// tempFree replaces the directories that t.TempDir made for the sysroots of the input.
func tempFree(in Input, text string) string {
	var bases []string
	for name, si := range in.Services {
		if si.Observed != nil && si.Observed.Sysroot != "" {
			if base := filepath.Dir(si.Observed.Sysroot); strings.Contains(filepath.Base(base), "Test") {
				text = strings.ReplaceAll(text, si.Observed.Sysroot, "<TEMP>/"+name)
				bases = append(bases, base)
			}
		}
	}
	for _, base := range bases {
		text = strings.ReplaceAll(text, base, "<TEMP>")
	}
	number := map[string]int{}
	return tempNumbers.ReplaceAllStringFunc(text, func(m string) string {
		n, ok := number[m]
		if !ok {
			n = len(number) + 1
			number[m] = n
		}
		return fmt.Sprintf("<TEMP>/%d", n)
	})
}

// snapGen generates the plan of the input and compares it with the golden file name. An error of
// Generate is part of the snapshot.
func snapGen(t *testing.T, name string, in Input) {
	t.Helper()
	p, err := Generate(in)
	text := "error: <none>\n"
	if err != nil {
		text = "error: " + err.Error() + "\n"
	}
	text += goldenJSON(p)
	checkGolden(t, name, tempFree(in, text))
}

// snapItems compares a list of items with the golden file name.
func snapItems(t *testing.T, name string, items []plan.Item) {
	t.Helper()
	checkGolden(t, name, goldenJSON(items))
}
