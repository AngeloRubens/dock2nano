package catalog

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/spec"
)

// the catalog is a spec.Catalog
var _ spec.Catalog = (*Catalog)(nil)

func TestParseFormat(t *testing.T) {
	c, err := Parse([]byte("interpreters:\n  a: [x, y]\n  b: {pattern: '^z+$'}\n"))
	if err != nil {
		t.Fatal(err)
	}
	n, ok := c.Names("interpreters.a")
	if !ok || strings.Join(n, ",") != "x,y" {
		t.Fatalf("Names = %v, %v", n, ok)
	}
	p, ok := c.Pattern("interpreters.b")
	if !ok || !p.MatchString("zz") || p.MatchString("a") {
		t.Fatalf("Pattern = %v, %v", p, ok)
	}
	if _, ok := c.Pattern("interpreters.a"); ok {
		t.Fatal("a list answers as a pattern")
	}
	if _, ok := c.Names("interpreters.b"); ok {
		t.Fatal("a pattern answers as a list")
	}
	// the text of the caller is not shared
	n[0] = "changed"
	if again, _ := c.Names("interpreters.a"); again[0] != "x" {
		t.Fatal("Names gives out its own slice")
	}
}

func TestParseEmptyText(t *testing.T) {
	c, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Has("interpreters") {
		t.Fatal("an empty file has a section")
	}
}

func TestParseRefuses(t *testing.T) {
	for name, text := range map[string]string{
		"unknown section":        "shells:\n  a: [x]\n",
		"unknown key in a group": "interpreters:\n  a: {pattern: x, flags: i}\n",
		"map without pattern":    "interpreters:\n  a: {names: [x]}\n",
		"scalar group":           "interpreters:\n  a: x\n",
		"repeated group":         "interpreters:\n  a: [x]\n  a: [y]\n",
		"repeated section":       "interpreters:\n  a: [x]\ninterpreters:\n  b: [y]\n",
		"repeated name":          "interpreters:\n  a: [x, y, x]\n",
		"empty name":             "interpreters:\n  a: [x, '']\n",
		"empty list":             "interpreters:\n  a: []\n",
		"bad pattern":            "interpreters:\n  a: {pattern: '('}\n",
		"not yaml":               "interpreters: [\n",
	} {
		t.Run(name, func(t *testing.T) {
			if c, err := Parse([]byte(text)); err == nil {
				t.Fatalf("accepted: %+v", c)
			}
		})
	}
}

func TestHas(t *testing.T) {
	c, err := Parse([]byte("interpreters:\n  a: [x]\n  b: {pattern: x}\n"))
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{
		"interpreters":     true,
		"interpreters.a":   true,
		"interpreters.b":   true,
		"interpreters.c":   false,
		"interpreters.a.x": false,
		"shells":           false,
		"":                 false,
	} {
		if got := c.Has(key); got != want {
			t.Errorf("Has(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestMissingGroup(t *testing.T) {
	c, _ := Parse([]byte("interpreters:\n  a: [x]\n"))
	if _, ok := c.Names("interpreters.nope"); ok {
		t.Error("Names found a group that is not there")
	}
	if _, ok := c.Pattern("interpreters.nope"); ok {
		t.Error("Pattern found a group that is not there")
	}
	mustPanic(t, "MustNames", func() { c.MustNames("interpreters.nope") })
	mustPanic(t, "MustPattern", func() { c.MustPattern("interpreters.a") })
}

func mustPanic(t *testing.T, name string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s did not panic", name)
		}
	}()
	f()
}

// The shipped file is read, and the group that cmd/convert.go uses is the pattern that was a literal
// there (copied here as the reference: it proves the content moved without loss).
func TestShippedScriptRunners(t *testing.T) {
	const old = `^(ruby[0-9.]*|perl|python[0-9.]*)$`
	p, ok := Default().Pattern("interpreters.script_runners")
	if !ok {
		t.Fatal("no group interpreters.script_runners in hints/programs.yaml")
	}
	if p.String() != old {
		t.Fatalf("pattern = %q, was %q", p.String(), old)
	}
	if !Default().Has("interpreters") {
		t.Fatal("the shipped catalog has no section interpreters")
	}
}

// Every group of the shipped file is used by the code or listed here: no group is left unread.
func TestShippedGroupsAreKnown(t *testing.T) {
	known := map[string]bool{"interpreters.script_runners": true}
	for key := range Default().groups {
		if !known[key] {
			t.Errorf("group %s is in hints/programs.yaml and in no test or code that reads it", key)
		}
	}
	for key := range known {
		if !Default().Has(key) {
			t.Errorf("group %s is not in hints/programs.yaml", key)
		}
	}
}
