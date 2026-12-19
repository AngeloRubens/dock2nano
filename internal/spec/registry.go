package spec

import (
	"fmt"
	"sort"
	"strings"
)

// Registry is an ordered, checked list of cards.
type Registry struct {
	cards []Card // in order: a card comes after the cards it requires and the cards in its After
	byID  map[string]int
}

// NewRegistry orders the cards and checks them: an empty or repeated ID, a Requires that names no
// card, a Section or a Row that is not in the catalog, and a cycle in After and Requires are
// errors. cat may be nil, and then Section and Row are not checked (the catalog is not known).
// The order is the order of the arguments, changed only where After or Requires ask.
func NewRegistry(cat Catalog, cards ...Card) (*Registry, error) {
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
	if cat == nil {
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
	if cat == nil {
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
func (r *Registry) Cards() []Card { return append([]Card(nil), r.cards...) }

// Card returns the card with the ID.
func (r *Registry) Card(id string) (Card, bool) {
	i, ok := r.byID[id]
	if !ok {
		return Card{}, false
	}
	return r.cards[i], true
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
	return out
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
