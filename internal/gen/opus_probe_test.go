package gen

import (
	"slices"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/hub"
)

// keep is the list of the options that the row lets through: one more of them does not change what
// the row does with apache2 -DFOREGROUND, and must not take the suggestion away.
func TestProbeOneMoreKeepOption(t *testing.T) {
	m, ok := hub.StartModeFor("apache2")
	if !ok || m.Rewrite == nil {
		t.Fatal("no row")
	}
	argv := []string{"apache2", "-DFOREGROUND"}
	in := apacheInput(t, argv, &docker.ImageConfig{Entrypoint: []string{"docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}})
	before := processesMessage(t, in)
	wordsBefore, ok1 := m.Rewrite.Words(argv)
	old := m.Rewrite.Keep
	defer func() { m.Rewrite.Keep = old }()
	m.Rewrite.Keep = append(slices.Clone(old), "-DEXTRA")
	wordsAfter, ok2 := m.Rewrite.Words(argv)
	if !ok1 || !ok2 || !slices.Equal(wordsBefore, wordsAfter) {
		t.Fatalf("the row itself changed: %q %q", wordsBefore, wordsAfter)
	}
	if after := processesMessage(t, in); after != before {
		t.Errorf("PROBE keep: the suggestion changed\nbefore %q\nafter  %q", before, after)
	}
}
