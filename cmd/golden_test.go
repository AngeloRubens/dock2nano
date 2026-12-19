package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/goldentest"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/output"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// Golden files: the behaviour of convert for a fixed list of scenarios, written to cmd/testdata/golden
// and compared byte for byte. DOCK2NANO_UPDATE_GOLDEN=1 rewrites them (see docs/golden.md). The
// comparison, the rewriting and the checks at the end of the package are in internal/goldentest.
//
// What is replaced before the comparison, with a fixed placeholder:
//   <DIR>      the working directory of the test (the directory of the compose file)
//   <TMPDIR>   the TMPDIR of the test (the copies of the binds are made in it)
//   <TEMP>/NAME  the directory of t.TempDir that is the sysroot of the service NAME of the plan
//   <TEMP>/1, <TEMP>/2 ...  the other directories made by t.TempDir, numbered in order of appearance
//   dock2nano-<NET>   the exact names of the networks that the fake docker was asked to create
//   <TMPDIR>/dock2nano-hub-<RAND> (also binds, jvm, twin)  the random number that os.MkdirTemp adds
// Nothing else is changed: a text of the report that changes is a difference.

var golden = goldentest.New()

func TestMain(m *testing.M) { golden.Main(m) }

func checkGolden(t *testing.T, name, got string) { t.Helper(); golden.Check(t, name, got) }

func goldenJSON(v any) string { return goldentest.JSON(v) }

func slug(s string) string { return goldentest.Slug(s) }

// randSuffix is the number that os.MkdirTemp adds to the four patterns of this tool that make a
// directory under TMPDIR.
var randSuffix = regexp.MustCompile(`(<TMPDIR>/dock2nano-(?:hub|binds|jvm|twin)-)\d+`)

// normalizer returns the function that replaces what changes at each run. The directories of the
// sysroots of the services of the plans are named after the service, so that two services that
// swap their sysroots give two different snapshots; the other numbered directories of t.TempDir become
// <TEMP>/1, <TEMP>/2... in the order in which the function meets them.
func (h *harness) normalizer(plans []*plan.Plan) func(string) string {
	base := filepath.Dir(h.dir)
	pairs := []string{h.tmp, "<TMPDIR>", h.dir, "<DIR>"}
	for _, n := range h.dock.netCreated {
		pairs = append(pairs, n, "dock2nano-<NET>")
	}
	pairs = append(pairs, base, "<TEMP>")
	r := strings.NewReplacer(pairs...)
	type named struct {
		re    *regexp.Regexp
		label string
	}
	var names []named
	for _, p := range plans {
		for _, s := range p.Services {
			if s.Sysroot == "" {
				continue
			}
			key := r.Replace(s.Sysroot)
			if strings.HasPrefix(key, "<TEMP>/") {
				names = append(names, named{regexp.MustCompile(regexp.QuoteMeta(key) + `\b`), "<TEMP>/" + s.Name})
			}
		}
	}
	number := map[string]int{}
	tempNumber := regexp.MustCompile(`<TEMP>/\d{3}\b`)
	return func(s string) string {
		s = r.Replace(s)
		for _, n := range names {
			s = n.re.ReplaceAllString(s, n.label)
		}
		s = tempNumber.ReplaceAllStringFunc(s, func(m string) string {
			n, ok := number[m]
			if !ok {
				n = len(number) + 1
				number[m] = n
			}
			return fmt.Sprintf("<TEMP>/%d", n)
		})
		return randSuffix.ReplaceAllString(s, "${1}<RAND>")
	}
}

// snapSection is an extra part of a snapshot: a title and a text.
type snapSection struct{ title, text string }

// snapOptions are the fields of observe.Options that a snapshot keeps; of the fields that are functions
// or interfaces only whether they are set is kept.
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
	Verbose          bool
	LogSet           bool
	ProbeSet         bool
	Exercise         []string
	ExerciseHost     string
	ExerciseCmd      string
	RunCommandSet    bool
	NoJDKLibs        bool
	KeepTrace        string
	Hostname         string
	TakenNames       []string
	ServiceName      string
}

func snapOf(o observe.Options) snapOptions {
	return snapOptions{o.Image, o.Pull, o.TargetExecutable, o.Entrypoint, o.Cmd, o.Args, o.ReadFiles, o.Env, o.WorkingDir, o.User, o.Binds, o.Network, o.NetworkAliases, o.Seconds,
		o.Verbose, o.Log != nil, o.Probe != nil, o.Exercise, o.ExerciseHost, o.ExerciseCmd, o.RunCommand != nil, o.NoJDKLibs, o.KeepTrace, o.Hostname, o.TakenNames, o.ServiceName}
}

// treeOf lists the files under root, with the content of the small ones; "" when root does not exist.
func treeOf(root string) string {
	var b strings.Builder
	n := 0
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root || n >= 40 {
			return nil
		}
		n++
		rel, _ := filepath.Rel(root, p)
		switch {
		case d.IsDir():
			fmt.Fprintf(&b, "  %s/\n", rel)
		case d.Type()&fs.ModeSymlink != 0:
			l, _ := os.Readlink(p)
			fmt.Fprintf(&b, "  %s -> %s\n", rel, l)
		default:
			data, _ := os.ReadFile(p)
			if len(data) <= 200 {
				fmt.Fprintf(&b, "  %s: %q\n", rel, data)
			} else {
				fmt.Fprintf(&b, "  %s: %d bytes\n", rel, len(data))
			}
		}
		return nil
	})
	return b.String()
}

// snapshot runs convert with args on the harness, expects the exit status, and compares what it did
// with the golden file name: the status, stdout, stderr, each plan given to the writer (JSON, the keys
// of maps sorted), the files of the sysroot of each service at the moment of the write, the options of the
// writer, the options of each observation, the calls to docker, the paths that were removed and the
// Dockerfile of each build. extra gives more sections once the run is over.
func (h *harness) snapshot(t *testing.T, name string, exit int, args []string, extra func() []snapSection) {
	t.Helper()
	var plans []*plan.Plan
	var trees []string
	write := h.app.Write
	h.app.Write = func(p *plan.Plan, o output.Options) ([]string, error) {
		plans = append(plans, p)
		for _, s := range p.Services {
			trees = append(trees, fmt.Sprintf("service %s sysroot %s\n%s", s.Name, s.Sysroot, treeOf(s.Sysroot)))
		}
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
	norm := h.normalizer(plans)
	section := func(title, text string) {
		b.WriteString("=== " + title + " ===\n" + norm(text))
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
	section("sysroots at the write", strings.Join(trees, ""))
	section("writer options", goldenJSON(h.wopts))
	section("removed", goldenJSON(h.removed))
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

// hubSections are the sections of a hub harness: what the hub was asked and the configuration that the
// writer saw.
func (h *hubHarness) hubSections() []snapSection {
	return []snapSection{
		{"hub calls", goldenJSON(h.stub.calls)},
		{"nginx.conf at the writer", h.conf},
	}
}
