// Package goldentest holds what the snapshot tests of several packages share: comparing a text with a
// golden file, rewriting the files, and the checks at the end of a package that find a golden file
// without a scenario or a scenario without a file. It is used by tests only and has no logic of the tool.
//
// The files of a package are testdata/golden/NAME.golden. The list of the names that must exist is
// testdata/golden.names, one line "NAME TAB TESTNAME" for each file, where TESTNAME is the top-level test
// that writes it. The list is in git, so a scenario that is removed together with its file is a change of
// the list, which the review sees.
package goldentest

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
)

// Environment variables. UpdateEnv=1 rewrites the files and the list; in a CI run (CI or GITHUB_ACTIONS
// set) that is refused unless CIOKEnv=1.
const (
	UpdateEnv = "DOCK2NANO_UPDATE_GOLDEN"
	CIOKEnv   = "DOCK2NANO_GOLDEN_CI_OK"
)

// Set is the golden files of one package.
type Set struct {
	mu   sync.Mutex
	seen map[string]string // name -> top-level test
}

// New makes the set of a package; the files are in testdata/golden of the directory of the test.
func New() *Set { return &Set{seen: map[string]string{}} }

func top(name string) string {
	if i := strings.Index(name, "/"); i >= 0 {
		return name[:i]
	}
	return name
}

func updating(t *testing.T) bool {
	t.Helper()
	if os.Getenv(UpdateEnv) != "1" {
		return false
	}
	if (os.Getenv("CI") != "" || os.Getenv("GITHUB_ACTIONS") != "") && os.Getenv(CIOKEnv) != "1" {
		t.Fatalf("%s=1 in a CI run: the golden files would be rewritten and nothing compared; only the workflow golden-gen sets %s=1 (docs/golden.md)", UpdateEnv, CIOKEnv)
	}
	return true
}

// Check compares got with the golden file name, or writes it when the files are rewritten.
func (s *Set) Check(t *testing.T, name, got string) {
	t.Helper()
	s.mu.Lock()
	other, seen := s.seen[name]
	s.seen[name] = top(t.Name())
	s.mu.Unlock()
	if seen && other != top(t.Name()) {
		t.Fatalf("two scenarios have the golden name %q: %s and %s", name, other, top(t.Name()))
	}
	path := filepath.Join("testdata", "golden", name+".golden")
	if updating(t) {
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
		t.Fatalf("no golden file %s (%v); to create it run the tests with %s=1 (docs/golden.md)", path, err, UpdateEnv)
	}
	if string(want) != got {
		t.Errorf("the output differs from %s (to accept the change on purpose run with %s=1, see docs/golden.md)\n%s", path, UpdateEnv, LineDiff(string(want), got))
	}
}

// Main is the body of TestMain of a package. After the tests it
//   - refuses to rewrite the files when -run or -skip select part of the tests, and does nothing after go test -list;
//   - rewrites testdata/golden.names when the files are rewritten;
//   - otherwise fails when the files of testdata/golden are not the names of the list, when a scenario
//     ran that is not in the list, and when a test of the list was selected by the filters of the run
//     (-run, -skip) and did not run all of its scenarios. The first two checks do not depend on the filters.
//
// The checks run whether or not another test failed.
func (s *Set) Main(m *testing.M) {
	if !flag.Parsed() {
		flag.Parse()
	}
	flagValue := func(name string) string {
		if f := flag.Lookup(name); f != nil {
			return f.Value.String()
		}
		return ""
	}
	// a rewrite of part of the files would leave a list that is cut: the rewrite is of all the scenarios
	if os.Getenv(UpdateEnv) == "1" && (flagValue("test.run") != "" || flagValue("test.skip") != "") {
		fmt.Fprintf(os.Stderr, "golden: %s=1 with -run or -skip: the files and the list are rewritten for all the scenarios or for none (docs/golden.md)\n", UpdateEnv)
		os.Exit(2)
	}
	code := m.Run()
	// go test -list does not run any test: there is nothing to check
	if flagValue("test.list") != "" {
		os.Exit(code)
	}
	if os.Getenv(UpdateEnv) == "1" {
		var lines []string
		s.mu.Lock()
		for n, tn := range s.seen {
			lines = append(lines, n+"\t"+tn)
		}
		s.mu.Unlock()
		sort.Strings(lines)
		if len(lines) > 0 && code == 0 {
			if err := os.WriteFile(filepath.Join("testdata", "golden.names"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				fmt.Fprintln(os.Stderr, "golden:", err)
				code = 1
			}
		}
		os.Exit(code)
	}
	if problems := s.problems(); len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, "golden:", p)
		}
		code = 1
	}
	os.Exit(code)
}

// selected says whether the filters of the run select the top-level test name, and whether they cut
// into the subtests.
func selected(name string) (sel, partial bool) {
	get := func(flagName string) string {
		if f := flag.Lookup(flagName); f != nil {
			return f.Value.String()
		}
		return ""
	}
	run, skip := get("test.run"), get("test.skip")
	sel = true
	if run != "" {
		first, _, more := strings.Cut(run, "/")
		partial = partial || more
		if re, err := regexp.Compile(first); err != nil || !re.MatchString(name) {
			sel = false
		}
	}
	if skip != "" {
		first, _, more := strings.Cut(skip, "/")
		partial = partial || more
		if re, err := regexp.Compile(first); err == nil && re.MatchString(name) && !more {
			sel = false
		}
	}
	return sel, partial
}

func (s *Set) problems() []string {
	var out []string
	data, err := os.ReadFile(filepath.Join("testdata", "golden.names"))
	if err != nil {
		return []string{"testdata/golden.names cannot be read: " + err.Error()}
	}
	listed := map[string]string{}
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		n, tn, ok := strings.Cut(line, "\t")
		if !ok {
			out = append(out, fmt.Sprintf("testdata/golden.names: bad line %q", line))
			continue
		}
		listed[n] = tn
	}
	files := map[string]bool{}
	entries, err := os.ReadDir(filepath.Join("testdata", "golden"))
	if err != nil {
		return append(out, "testdata/golden cannot be listed: "+err.Error())
	}
	for _, e := range entries {
		n := strings.TrimSuffix(e.Name(), ".golden")
		files[n] = true
		if _, ok := listed[n]; !ok {
			out = append(out, fmt.Sprintf("testdata/golden/%s is not in testdata/golden.names (an orphan file, or a new scenario that was not listed)", e.Name()))
		}
	}
	for n := range listed {
		if !files[n] {
			out = append(out, fmt.Sprintf("%s is in testdata/golden.names and has no file", n))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for n, tn := range s.seen {
		if _, ok := listed[n]; !ok {
			out = append(out, fmt.Sprintf("the scenario %s (%s) ran and is not in testdata/golden.names", n, tn))
		}
	}
	ran := map[string]bool{}
	for _, tn := range s.seen {
		ran[tn] = true
	}
	for n, tn := range listed {
		sel, partial := selected(tn)
		if !sel || partial {
			continue
		}
		if _, ok := s.seen[n]; !ok {
			out = append(out, fmt.Sprintf("the scenario %s of %s is in testdata/golden.names and did not run (removed or renamed; the test is selected by the filters of this run)", n, tn))
		}
	}
	sort.Strings(out)
	return out
}

// LineDiff says where two texts first differ, with the lines around it.
func LineDiff(want, got string) string {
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

// JSON is v in JSON with two spaces of indentation and the keys of maps sorted.
func JSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return "json error: " + err.Error() + "\n"
	}
	return b.String()
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slug turns the name of a scenario into a part of a file name.
func Slug(s string) string {
	s = strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 70 {
		s = strings.TrimRight(s[:70], "-")
	}
	return s
}

// ThreeServices is the compose file of the project of three services that the snapshots of cmd and of
// internal/gen share: ports of both protocols, named volumes, depends_on out of order, a healthcheck with
// options, env_file, networks and replicas.
const ThreeServices = `name: shop
services:
  web:
    image: web:1
    ports:
      - "8080:80"
      - "5353:53/udp"
      - "9000:9000/tcp"
    volumes:
      - data:/var/lib/web
      - cache:/cache
    depends_on:
      - db
      - cache
    healthcheck:
      test: ["CMD", "curl", "-f", "http://localhost/"]
      interval: 5s
      retries: 3
    env_file: web.env
    environment:
      MODE: prod
    networks: [front, back]
    deploy:
      replicas: 2
  cache:
    image: cache:1
    ports:
      - "6379:6379"
      - "6380:6380/udp"
  db:
    image: db:1
    ports:
      - "5432:5432"
      - "5433:5433/udp"
    volumes:
      - pg:/var/lib/pg
    depends_on:
      - cache
    networks: [back]
volumes:
  data: {}
  cache: {}
  pg: {}
networks:
  front: {}
  back: {}
`

// TwoServicesEnv is the compose file of two services with environment, one of them with two env_file
// (first.env and second.env) that set the same variable.
const TwoServicesEnv = `services:
  web:
    image: web:1
    env_file:
      - first.env
      - second.env
    environment:
      MODE: prod
  db:
    image: db:1
    environment:
      DB_NAME: shop
`

var tempNumber = regexp.MustCompile(`<TEMP>/\d{3}\b`)

// TempNumberer (only three digits, as t.TempDir writes them: a test pins that "<TEMP>/9" is left alone) returns a function that replaces each directory "<TEMP>/001", "<TEMP>/002"... (what is left of
// a t.TempDir directory after its base was replaced) by <TEMP>/1, <TEMP>/2..., in the order in which the
// directories first appear in the texts given to it, the same number for the same directory.
func TempNumberer() func(string) string {
	number := map[string]int{}
	return func(text string) string {
		return tempNumber.ReplaceAllStringFunc(text, func(m string) string {
			n, ok := number[m]
			if !ok {
				n = len(number) + 1
				number[m] = n
			}
			return fmt.Sprintf("<TEMP>/%d", n)
		})
	}
}
