package gen

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/gendiff"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/oldtrace"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/spec/apache"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

func zzOld(obs *observe.Result) (spec.StartPlan, bool) {
	if p, ok := apache.Suggest(obs.Program, obs.Argv); ok {
		return p, true
	}
	adv, ok := oldtrace.SingleProcess(obs.Program, obs.Argv)
	if !ok {
		return spec.StartPlan{}, false
	}
	p := spec.StartPlan{Program: adv.Server, Words: adv.Command, Reason: adv.Reason, Assumed: adv.Assumed}
	if adv.Withheld {
		p.Skipped = trace.WithheldWith(adv.Unknown)
	}
	return p, true
}

func TestZZDifferentialSuggestion(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	stats := map[string]int{}
	bad := 0
	for range 3000000 {
		obs := &observe.Result{Program: gendiff.Program(r), Argv: gendiff.Argv(r)}
		po, oko := zzOld(obs)
		pn, okn := singleProcessPlan(obs)
		if po.Row == "" {
			// Row and Kind are new fields of the suggestion; the note does not read them
			pn.Row, pn.Kind = "", ""
		}
		if oko != okn || !reflect.DeepEqual(po, pn) {
			t.Errorf("program %q argv %q\n old %v %#v\n new %v %#v", obs.Program, obs.Argv, oko, po, okn, pn)
			if bad++; bad > 15 {
				t.FailNow()
			}
		}
		if oko {
			k := po.Program
			if po.Skipped != "" {
				k += " withheld"
			}
			if len(po.Words) == 0 {
				k += " nocommand"
			}
			stats[k]++
		}
	}
	t.Logf("suggestions: %v", stats)
}
