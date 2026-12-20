package diagnose

import (
	"os"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/goldentest"
)

// Golden files of the diagnosis: for each console of testdata (the files, not the directories) the
// findings of Analyze, with the meaning and the advice that they hold, and what Classify says of it.
// A new console file is a new scenario: the list testdata/golden.names must then have its name.

var golden = goldentest.New()

func TestMain(m *testing.M) { golden.Main(m) }

func TestGoldenAnalyzeOfTheConsoles(t *testing.T) {
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		console := fixture(t, e.Name())
		golden.Check(t, "console-"+goldentest.Slug(strings.TrimSuffix(e.Name(), ".txt")), goldentest.JSON(struct {
			Findings []Finding
			Class    string
		}{Analyze(console), Classify(console)}))
	}
}

func TestGoldenClassifyOfShortConsoles(t *testing.T) {
	for _, c := range []struct{ name, text string }{
		{"empty", ""},
		{"white-space", " \n\t\n"},
		{"network-only", "[ 0.5] eth0: assigned 10.0.2.15\n"},
		{"program-output", "[ 0.5] eth0: assigned 10.0.2.15\nhello\n"},
	} {
		golden.Check(t, "classify-"+c.name, goldentest.JSON(struct {
			Findings []Finding
			Class    string
		}{Analyze(c.text), Classify(c.text)}))
	}
}
