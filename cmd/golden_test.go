package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/output"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// Golden files: the behaviour of convert for a fixed list of scenarios, written to cmd/testdata/golden
// and compared byte for byte. DOCK2NANO_UPDATE_GOLDEN=1 rewrites them (see docs/golden.md).
//
// What is replaced before the comparison, with a fixed placeholder:
//   <DIR>      the working directory of the test (the directory of the compose file)
//   <TMPDIR>   the TMPDIR of the test (the copies of the binds are made in it)
//   <TEMP>/NNN any other directory made by t.TempDir (sysroots of the fake observation)
//   dock2nano-<NET>   the name of the network of a run (eight hex digits that change at each run)
//   <TMPDIR>/name-<RAND>   the random number that os.MkdirTemp adds to the name of a directory
// Nothing else is changed: a text of the report that changes is a difference.

const goldenUpdateEnv = "DOCK2NANO_UPDATE_GOLDEN"

var (
	goldenMu   sync.Mutex
	goldenSeen = map[string]string{}
)

var (
	tempNumber = regexp.MustCompile(`<TEMP>/\d{3}`)
	netPattern = regexp.MustCompile(`dock2nano-[0-9a-f]{8}`)
	randSuffix = regexp.MustCompile(`(<TMPDIR>/[A-Za-z0-9_.-]*?-)\d+`)
)

// checkGolden compares got with the golden file name (without extension), or writes it when the
// update variable is 1.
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
	if os.Getenv(goldenUpdateEnv) == "1" {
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

// lineDiff says where two texts first differ, with the lines around it.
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

// goldenText is the normalizer of one harness.
func (h *harness) goldenText(s string) string {
	base := filepath.Dir(h.dir)
	s = strings.NewReplacer(h.tmp, "<TMPDIR>", h.dir, "<DIR>", base, "<TEMP>").Replace(s)
	s = tempNumber.ReplaceAllString(s, "<TEMP>/NNN")
	s = randSuffix.ReplaceAllString(s, "${1}<RAND>")
	return netPattern.ReplaceAllString(s, "dock2nano-<NET>")
}

// snapSection is an extra part of a snapshot: a title and a text.
type snapSection struct{ title, text string }

type snapOptions struct {
	Image            string
	Pull             bool
	TargetExecutable string
	Entrypoint       *[]string
	Cmd              []string
	Args             []string
	ReadFiles        []string
	Env              []string
	WorkingDir       string
	User             string
	Binds            []string
	Network          string
	NetworkAliases   []string
	Seconds          int
	Hostname         string
	TakenNames       []string
	ServiceName      string
}

func snapOf(o observe.Options) snapOptions {
	return snapOptions{o.Image, o.Pull, o.TargetExecutable, o.Entrypoint, o.Cmd, o.Args, o.ReadFiles, o.Env, o.WorkingDir, o.User, o.Binds, o.Network, o.NetworkAliases, o.Seconds, o.Hostname, o.TakenNames, o.ServiceName}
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

// snapshot runs convert with args on the harness, expects the exit status, and compares what it did
// with the golden file name: the status, stdout, stderr, each plan given to the writer (JSON, the keys
// of maps sorted), the options of each observation, the calls to docker and the Dockerfile of each
// build. extra gives more sections once the run is over.
func (h *harness) snapshot(t *testing.T, name string, exit int, args []string, extra func() []snapSection) {
	t.Helper()
	var plans []*plan.Plan
	write := h.app.Write
	h.app.Write = func(p *plan.Plan, o output.Options) ([]string, error) {
		plans = append(plans, p)
		return write(p, o)
	}
	var builds []string
	onBuild := h.dock.onBuild
	h.dock.onBuild = func(o docker.BuildOptions) {
		text := "(not readable)"
		if b, err := os.ReadFile(o.Dockerfile); err == nil {
			text = string(b)
		}
		builds = append(builds, fmt.Sprintf("tag %s\ncontext %s\ndockerfile %s\n%s", o.Tag, o.Context, o.Dockerfile, text))
		if onBuild != nil {
			onBuild(o)
		}
	}
	if got := h.run(args...); got != exit {
		t.Fatalf("exit status %d, want %d\nstdout:\n%s\nstderr:\n%s", got, exit, h.stdout, h.stderr)
	}
	var b strings.Builder
	section := func(title, text string) {
		b.WriteString("=== " + title + " ===\n" + h.goldenText(text))
		if !strings.HasSuffix(text, "\n") {
			b.WriteString("\n")
		}
	}
	section("args", fmt.Sprintf("%q", args))
	section("exit", fmt.Sprint(exit))
	section("stdout", h.stdout.String())
	section("stderr", h.stderr.String())
	if len(plans) == 0 {
		section("plan", "(none written)")
	}
	for i, p := range plans {
		section(fmt.Sprintf("plan %d", i+1), goldenJSON(p))
	}
	var obs []snapOptions
	for _, o := range h.observed {
		obs = append(obs, snapOf(o))
	}
	section("observations", goldenJSON(obs))
	section("docker calls", goldenJSON(h.dock.calls))
	for i, bt := range builds {
		section(fmt.Sprintf("build %d", i+1), bt)
	}
	if extra != nil {
		for _, s := range extra() {
			section(s.title, s.text)
		}
	}
	checkGolden(t, name, b.String())
}

// hubSections are the sections of a hub harness: what the hub was asked, the configuration that the
// writer saw, and the sysroots left behind.
func (h *hubHarness) hubSections() []snapSection {
	return []snapSection{
		{"hub calls", goldenJSON(h.stub.calls)},
		{"nginx.conf at the writer", h.conf},
	}
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slug turns the name of a scenario into a part of a file name.
func slug(s string) string {
	s = strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 70 {
		s = strings.TrimRight(s[:70], "-")
	}
	return s
}
