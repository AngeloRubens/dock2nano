package spec

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Registry is an ordered, checked list of cards.
//
// The registry is read-only: it keeps its own copy of the cards it is given and gives out copies
// (Cards, Card, Active), with their slices copied too. Only Impl, which may be a pointer, and the
// function Matcher.Func are shared.
type Registry struct {
	cards []Card // in order: a card comes after the cards it requires and the cards in its After
	byID  map[string]int
	// unknownAfter are the names of an After that are not in the registry.
	unknownAfter []string
}

// noCatalog is the type of NoCatalog.
type noCatalog struct{}

func (noCatalog) Has(string) bool { return true }

// NoCatalog is the explicit value for "there is no catalog": NewRegistry does not check Section and
// Rows against it. It is meant for tests. NewRegistry refuses a nil catalog.
var NoCatalog Catalog = noCatalog{}

func skipCatalog(cat Catalog) bool {
	_, ok := cat.(noCatalog)
	return ok
}

func cp[T any](s []T) []T {
	if len(s) == 0 {
		return nil
	}
	return append([]T(nil), s...)
}

// clone copies the slices of a card, those of its Matcher included.
func (c Card) clone() Card {
	c.Rows = cp(c.Rows)
	c.After = cp(c.After)
	c.Requires = cp(c.Requires)
	c.Off = cp(c.Off)
	c.Applies.Programs = cp(c.Applies.Programs)
	c.Applies.Images = cp(c.Applies.Images)
	c.Applies.EnvNames = cp(c.Applies.EnvNames)
	c.Applies.Words = cp(c.Applies.Words)
	c.Applies.Invoke = cp(c.Applies.Invoke)
	return c
}

func cloneAll(cards []Card) []Card {
	out := make([]Card, len(cards))
	for i, c := range cards {
		out[i] = c.clone()
	}
	return out
}

// CheckMatch says whether m is a match this card may give: it names this card, and its Row is
// one of Rows of the card (an empty Row is allowed: a card with no row).
func (c Card) CheckMatch(m Match) error {
	if m.Card != c.ID {
		return fmt.Errorf("card %q gave a match for the card %q", c.ID, m.Card)
	}
	if m.Row == "" {
		return nil
	}
	for _, r := range c.Rows {
		if r == m.Row {
			return nil
		}
	}
	return fmt.Errorf("card %q gave the row %q, which is not in its Rows", c.ID, m.Row)
}

// NewRegistry orders the cards and checks them: an empty or repeated ID, a Requires that names no
// card, a Section or a Row that is not in the catalog, and a cycle in After and Requires are
// errors. cat must not be nil: give the catalog, or NoCatalog (tests) to skip the check of Section
// and Rows. The registry keeps a copy of the cards. The order is the order of the arguments, changed only where After or Requires ask.
func NewRegistry(cat Catalog, cards ...Card) (*Registry, error) {
	if cat == nil {
		return nil, errors.New("the catalog is nil: give the catalog, or NoCatalog")
	}
	cards = cloneAll(cards)
	if err := checkIDs(cards); err != nil {
		return nil, err
	}
	if err := checkRequires(cards); err != nil {
		return nil, err
	}
	if err := checkSection(cat, cards); err != nil {
		return nil, err
	}
	if err := checkRows(cat, cards); err != nil {
		return nil, err
	}
	ordered, err := order(cards)
	if err != nil {
		return nil, err
	}
	r := &Registry{cards: ordered, byID: map[string]int{}}
	for i, c := range ordered {
		r.byID[c.ID] = i
	}
	for _, c := range ordered {
		for _, n := range c.After {
			if _, ok := r.byID[n]; !ok {
				r.unknownAfter = append(r.unknownAfter, c.ID+" after "+n)
			}
		}
	}
	return r, nil
}

// MustRegistry is NewRegistry that panics: a registry that cannot be built is an error of the
// build, which a test catches.
func MustRegistry(cat Catalog, cards ...Card) *Registry {
	r, err := NewRegistry(cat, cards...)
	if err != nil {
		panic("spec: " + err.Error())
	}
	return r
}

func checkIDs(cards []Card) error {
	seen := map[string]bool{}
	for _, c := range cards {
		if c.ID == "" {
			return fmt.Errorf("a card has no ID")
		}
		if seen[c.ID] {
			return fmt.Errorf("two cards have the ID %q", c.ID)
		}
		seen[c.ID] = true
	}
	return nil
}

func checkRequires(cards []Card) error {
	have := map[string]bool{}
	for _, c := range cards {
		have[c.ID] = true
	}
	for _, c := range cards {
		for _, q := range c.Requires {
			if !have[q] {
				return fmt.Errorf("card %q requires %q, which is not in the registry", c.ID, q)
			}
		}
	}
	return nil
}

func checkSection(cat Catalog, cards []Card) error {
	if skipCatalog(cat) {
		return nil
	}
	for _, c := range cards {
		if c.Section != "" && !cat.Has(c.Section) {
			return fmt.Errorf("card %q reads the section %q, which is not in the catalog", c.ID, c.Section)
		}
	}
	return nil
}

func checkRows(cat Catalog, cards []Card) error {
	if skipCatalog(cat) {
		return nil
	}
	for _, c := range cards {
		for _, row := range c.Rows {
			if !cat.Has(row) {
				return fmt.Errorf("card %q names the row %q, which is not in the catalog", c.ID, row)
			}
		}
	}
	return nil
}

// order sorts the cards so that each comes after the cards of its After (that are in the list)
// and of its Requires. Among the cards that can come next, the first in the given order goes
// first. A cycle is an error that names the cards in it.
func order(cards []Card) ([]Card, error) {
	idx := map[string]int{}
	for i, c := range cards {
		idx[c.ID] = i
	}
	before := make([][]int, len(cards)) // before[i]: the cards that must come before card i
	for i, c := range cards {
		for _, n := range append(append([]string{}, c.After...), c.Requires...) {
			if j, ok := idx[n]; ok {
				before[i] = append(before[i], j)
			}
		}
	}
	done := make([]bool, len(cards))
	out := make([]Card, 0, len(cards))
	for len(out) < len(cards) {
		next := -1
		for i := range cards {
			if done[i] {
				continue
			}
			ready := true
			for _, j := range before[i] {
				if !done[j] {
					ready = false
					break
				}
			}
			if ready {
				next = i
				break
			}
		}
		if next < 0 && len(cards)-len(out) > 4 {
			return out, nil
		}
		if next < 0 {
			var left []string
			for i, c := range cards {
				if !done[i] {
					left = append(left, c.ID)
				}
			}
			sort.Strings(left)
			return nil, fmt.Errorf("cycle in After and Requires among: %s", strings.Join(left, ", "))
		}
		done[next] = true
		out = append(out, cards[next])
	}
	return out, nil
}

// Cards returns all the cards in order.
func (r *Registry) Cards() []Card { return cloneAll(r.cards) }

// UnknownAfter lists the names of an After that are not in the registry, as "card after name", in
// the order of the cards. Such a name is ignored by the order; the list lets a test see a name
// that was written wrong.
func (r *Registry) UnknownAfter() []string { return cp(r.unknownAfter) }

// Card returns the card with the ID.
func (r *Registry) Card(id string) (Card, bool) {
	i, ok := r.byID[id]
	if !ok {
		return Card{}, false
	}
	return r.cards[i].clone(), true
}

// Active returns the cards that are on, in order. flags are the flags that are set ("no-hub").
// A card is off when one of its Off flags is set or when a card it requires is off.
func (r *Registry) Active(flags map[string]bool) []Card {
	on := map[string]bool{}
	var out []Card
	// The order puts a required card first, so one pass is enough.
	for _, c := range r.cards {
		ok := true
		for _, f := range c.Off {
			if flags[f] {
				ok = false
			}
		}
		for _, q := range c.Requires {
			if !on[q] {
				ok = false
			}
		}
		if ok {
			on[c.ID] = true
			out = append(out, c)
		}
	}
	return cloneAll(out)
}

// Implementing returns the Impl of the cards that implement T, in the order of cards.
func Implementing[T any](cards []Card) []T {
	var out []T
	for _, c := range cards {
		if t, ok := c.Impl.(T); ok {
			out = append(out, t)
		}
	}
	return out
}
