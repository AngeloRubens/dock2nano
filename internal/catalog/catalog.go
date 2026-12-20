// Package catalog reads hints/programs.yaml: groups of names that the
// decisions per program use. A group is a list of names or a pattern.
package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/AngeloRubens/dock2nano/hints"
)

// group is a list of names or a pattern, never both.
type group struct {
	names   []string
	pattern *regexp.Regexp
}

// Catalog is the content of programs.yaml, read and checked.
type Catalog struct {
	// groups by dotted key: "interpreters.script_runners"
	groups map[string]group
	// sections that the file has: "interpreters"
	sections map[string]bool
}

// file is the shape of programs.yaml. A key that is not here is an error.
type file struct {
	Interpreters map[string]rawGroup `yaml:"interpreters"`
}

// rawGroup is a group as the file writes it: a list, or a map with the key pattern.
type rawGroup struct {
	names   []string
	pattern string
	isPat   bool
}

func (g *rawGroup) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.SequenceNode:
		for _, item := range n.Content {
			v, err := text(item)
			if err != nil {
				return err
			}
			g.names = append(g.names, v)
		}
		return nil
	case yaml.MappingNode:
		if len(n.Content) != 2 || n.Content[0].Value != "pattern" {
			return fmt.Errorf("line %d: a group that is not a list has exactly one key, pattern", n.Line)
		}
		g.isPat = true
		v, err := text(n.Content[1])
		g.pattern = v
		return err
	}
	return fmt.Errorf("line %d: a group is a list of names or {pattern: ...}", n.Line)
}

// text is the value of a node that is a string: a number or a boolean is not taken as one.
func text(n *yaml.Node) (string, error) {
	if n.Kind != yaml.ScalarNode || n.ShortTag() != "!!str" {
		return "", fmt.Errorf("line %d: a name or a pattern must be a string", n.Line)
	}
	return n.Value, nil
}

// Parse reads the text of programs.yaml. An unknown key, a repeated key, a repeated or empty name,
// an empty list and a pattern that does not compile are errors.
func Parse(data []byte) (*Catalog, error) {
	var f file
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("the catalog of programs is not readable: %w", err)
	}
	// a second document after --- would be ignored: it is refused
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return nil, errors.New("the catalog of programs has more than one YAML document")
	}
	c := &Catalog{groups: map[string]group{}, sections: map[string]bool{}}
	if f.Interpreters != nil {
		c.sections["interpreters"] = true
	}
	for name, raw := range f.Interpreters {
		if name == "" || strings.Contains(name, ".") {
			return nil, fmt.Errorf("the catalog of programs: the name of a group is empty or has a dot: %q", name)
		}
		key := "interpreters." + name
		g, err := raw.check()
		if err != nil {
			return nil, fmt.Errorf("the catalog of programs: %s: %w", key, err)
		}
		c.groups[key] = g
	}
	return c, nil
}

func (r rawGroup) check() (group, error) {
	if r.isPat {
		if r.pattern == "" {
			return group{}, errors.New("the pattern is empty")
		}
		re, err := regexp.Compile(r.pattern)
		if err != nil {
			return group{}, fmt.Errorf("the pattern does not compile: %w", err)
		}
		return group{pattern: re}, nil
	}
	if len(r.names) == 0 {
		return group{}, errors.New("the list is empty")
	}
	seen := map[string]bool{}
	for _, n := range r.names {
		if n == "" {
			return group{}, errors.New("a name is empty")
		}
		if strings.Contains(n, ".") {
			return group{}, fmt.Errorf("the name %q has a dot", n)
		}
		if seen[n] {
			return group{}, fmt.Errorf("the name %q is repeated", n)
		}
		seen[n] = true
	}
	return group{names: slices.Clone(r.names)}, nil
}

// Has says whether key is a group ("interpreters.script_runners") or a section ("interpreters")
// of the catalog. It makes Catalog a spec.Catalog.
func (c *Catalog) Has(key string) bool {
	if _, ok := c.groups[key]; ok {
		return true
	}
	return c.sections[key]
}

// Names returns a copy of the list of names of a group. It is false when the group is not there
// or is a pattern.
func (c *Catalog) Names(key string) ([]string, bool) {
	g, ok := c.groups[key]
	if !ok || g.pattern != nil {
		return nil, false
	}
	return slices.Clone(g.names), true
}

// Pattern returns the pattern of a group. It is false when the group is not there or is a list.
func (c *Catalog) Pattern(key string) (*regexp.Regexp, bool) {
	g, ok := c.groups[key]
	if !ok || g.pattern == nil {
		return nil, false
	}
	return g.pattern, true
}

// MustNames is Names that panics: a group that is not there is a mistake of the build, which a test
// catches.
func (c *Catalog) MustNames(key string) []string {
	n, ok := c.Names(key)
	if !ok {
		panic("catalog: no list of names " + key)
	}
	return n
}

// MustPattern is Pattern that panics, like MustNames.
func (c *Catalog) MustPattern(key string) *regexp.Regexp {
	p, ok := c.Pattern(key)
	if !ok {
		panic("catalog: no pattern " + key)
	}
	return p
}

// lazy reads a text once. A text that cannot be read is a mistake of the build: every call panics
// with the same error, so that a recovered first call does not leave a nil catalog for the next.
type lazy struct {
	text []byte
	once sync.Once
	cat  *Catalog
	err  error
}

func (l *lazy) get() *Catalog {
	l.once.Do(func() { l.cat, l.err = Parse(l.text) })
	if l.err != nil {
		panic(l.err)
	}
	return l.cat
}

var shipped = lazy{text: hints.Programs}

// Default is the catalog that ships in the binary. One that cannot be read is a mistake of the
// build: it panics at every call. TestShippedScriptRunners reads it, so a bad file does not pass CI.
func Default() *Catalog { c, _ := Parse(hints.Programs); return c }
