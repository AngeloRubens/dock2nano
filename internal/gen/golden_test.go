package gen

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// Golden files of the generator: the plan that Generate gives for fixed inputs, in JSON with the keys of
// maps sorted, compared byte for byte with internal/gen/testdata/golden. DOCK2NANO_UPDATE_GOLDEN=1
// rewrites them (see docs/golden.md). Before the comparison the directory that t.TempDir made for the
// sysroot of an observation (a base whose name holds "Test") is replaced by <TEMP>, and its numbered
// children by <TEMP>/1, <TEMP>/2... in the order of appearance; nothing else is changed.

const (
	goldenUpdateEnv = "DOCK2NANO_UPDATE_GOLDEN"
	goldenCIOKEnv   = "DOCK2NANO_GOLDEN_CI_OK"
)

var (
	goldenMu    sync.Mutex
	goldenSeen  = map[string]string{}
	tempNumbers = regexp.MustCompile(`<TEMP>/\d{3}\b`)
	nonSlug     = regexp.MustCompile(`[^a-z0-9]+`)
)

// goldenUpdating says whether the files are rewritten; in a CI run only the workflow golden-gen may
// (DOCK2NANO_GOLDEN_CI_OK=1), because a job that rewrites the files compares nothing.
func goldenUpdating(t *testing.T) bool {
	t.Helper()
	if os.Getenv(goldenUpdateEnv) != "1" {
		return false
	}
	if (os.Getenv("CI") != "" || os.Getenv("GITHUB_ACTIONS") != "") && os.Getenv(goldenCIOKEnv) != "1" {
		t.Fatalf("%s=1 in a CI run: the golden files would be rewritten and nothing compared; only the workflow golden-gen may do that (%s=1)", goldenUpdateEnv, goldenCIOKEnv)
	}
	return true
}

// TestMain fails the run when a file of testdata/golden was not read by any scenario. It is skipped when
// -run selects tests and when the files are rewritten.
func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 && os.Getenv(goldenUpdateEnv) != "1" {
		if f := flag.Lookup("test.run"); f != nil && f.Value.String() == "" {
			goldenMu.Lock()
			entries, err := os.ReadDir(filepath.Join("testdata", "golden"))
			if err != nil {
				fmt.Fprintln(os.Stderr, "golden: cannot list testdata/golden:", err)
				code = 1
			}
			for _, e := range entries {
				if _, ok := goldenSeen[strings.TrimSuffix(e.Name(), ".golden")]; !ok {
					fmt.Fprintf(os.Stderr, "golden: testdata/golden/%s is not used by any scenario (remove it, or restore the scenario)\n", e.Name())
					code = 1
				}
			}
			goldenMu.Unlock()
		}
	}
	os.Exit(code)
}

func slug(s string) string {
	s = strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 70 {
		s = strings.TrimRight(s[:70], "-")
	}
	return s
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	goldenMu.Lock()
	other, seen := goldenSeen[name]
	goldenSeen[name] = t.Name()
	goldenMu.Unlock()
	if seen && other != t.Name() {
		t.Fatalf("two scenarios have the golden name %q: %s and %s", name, other, t.Name())
	}
	path := filepath.Join("testdata", "golden", name+".golden")
	if goldenUpdating(t) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no golden file %s (%v); to create it run the tests with %s=1 (docs/golden.md)", path, err, goldenUpdateEnv)
	}
	if string(want) != got {
		t.Errorf("the output differs from %s (to accept the change on purpose run with %s=1, see docs/golden.md)\n%s", path, goldenUpdateEnv, lineDiff(string(want), got))
	}
}

func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	i := 0
	for i < len(w) && i < len(g) && w[i] == g[i] {
		i++
	}
	var b strings.Builder
	fmt.Fprintf(&b, "first difference at line %d (golden: %d lines, now: %d lines)\n", i+1, len(w), len(g))
	for j := max(0, i-3); j < i; j++ {
		b.WriteString("  " + w[j] + "\n")
	}
	for j := i; j < min(len(w), i+6); j++ {
		b.WriteString("- " + w[j] + "\n")
	}
	for j := i; j < min(len(g), i+6); j++ {
		b.WriteString("+ " + g[j] + "\n")
	}
	return b.String()
}

func goldenJSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return "json error: " + err.Error() + "\n"
	}
	return b.String()
}

// tempFree replaces the directories that t.TempDir made for the sysroots of the input.
func tempFree(in Input, text string) string {
	for _, si := range in.Services {
		if si.Observed != nil && si.Observed.Sysroot != "" {
			if base := filepath.Dir(si.Observed.Sysroot); strings.Contains(filepath.Base(base), "Test") {
				text = strings.ReplaceAll(text, base, "<TEMP>")
			}
		}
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
