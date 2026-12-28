package cmd

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/spec/apache"
)

type zzTable struct{}

func (zzTable) Has(key string) bool {
	_, ok := hub.StartModeFor(strings.TrimPrefix(key, "single_process."))
	return ok
}

// all the cards together make a registry, and at most one card matches a command line
func TestZZRegistryOfAllCards(t *testing.T) {
	cards := append([]spec.Card{apache.Card()}, serverCards...)
	if _, err := spec.NewRegistry(zzTable{}, cards...); err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{{"httpd", "-DFOREGROUND"}, {"python3", "manage.py", "runserver"}, {"uvicorn", "a:a"}, {"python3", "-m", "gunicorn", "a:a"}} {
		n := 0
		for _, c := range serverCards {
			if m, ok := c.Applies.Func(spec.Subject{Obs: &observe.Result{Program: "/usr/bin/" + argv[0], Argv: argv}}); ok {
				n++
				if err := c.CheckMatch(m); err != nil {
					t.Error(err)
				}
			}
		}
		if n > 1 || n == 0 && argv[0] != "httpd" {
			t.Errorf("%q: %d cards", argv, n)
		}
	}
}
