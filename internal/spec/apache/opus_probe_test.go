package apache

import (
	"slices"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
)

// the words of the suggestion are the ones the row gives for the same command line
func TestProbeSameWordsAsTheRow(t *testing.T) {
	m, _ := hub.StartModeFor("apache2")
	argv := []string{"apache2", "-DFOREGROUND"}
	check := func(when string) {
		want, ok := m.Rewrite.Words(argv)
		p, ok2 := Suggest("/usr/sbin/apache2", argv)
		if !ok || !ok2 || !slices.Equal(want, p.Words) {
			t.Errorf("PROBE %s: row %q, suggestion %q", when, want, p.Words)
		}
	}
	check("shipped")
	old := m.Rewrite.SetValues
	defer func() { m.Rewrite.SetValues = old }()
	m.Rewrite.SetValues = []hub.Setting{{Name: "-e", Value: "info"}}
	check("set_values")
}
