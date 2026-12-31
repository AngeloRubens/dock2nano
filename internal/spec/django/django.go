// Package django is the card of the development server of django: manage.py runserver starts a
// second process that reloads the code unless --noreload is given (docs/spec.md).
package django

import (
	"regexp"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/spec/pyserver"
)

// ID is the name of the card.
const ID = "django"

// Row is the key of the row of the catalog that the card reads.
const Row = "single_process.django"

// Card is the card of django.
func Card() spec.Card {
	return card(pyserver.TableLookup)
}

func card(lookup pyserver.Lookup) spec.Card {
	match := pyserver.Match(ID, "django", Row)
	return spec.Card{
		ID:      ID,
		Family:  spec.Server,
		Rows:    []string{Row},
		Applies: spec.Matcher{Func: match},
		Impl:    planner{match: match, lookup: lookup},
	}
}

type planner struct {
	match  func(spec.Subject) (spec.Match, bool)
	lookup pyserver.Lookup
}

// PlanStart is the plan that replaces the observed command line by the one of Advise, when the row
// of the card is in the table. The environment of the program is not looked at.
func (p planner) PlanStart(s spec.Subject) (spec.StartPlan, bool) {
	m, ok := p.match(s)
	if !ok {
		return spec.StartPlan{}, false
	}
	adv, ok := Advise(s.Obs.Program, s.Obs.Argv)
	if !ok {
		return spec.StartPlan{}, false
	}
	mode, ok := pyserver.Row(m, p.lookup)
	if !ok {
		return spec.StartPlan{}, false
	}
	return pyserver.Plan(adv, m, mode), true
}

// Suggest is the plan that the report tells for a program started as program with argv. It is false
// for any other program, and for django when it already runs as one process.
func Suggest(program string, argv []string) (spec.StartPlan, bool) {
	adv, ok := Advise(program, argv)
	if !ok {
		return spec.StartPlan{}, false
	}
	return pyserver.Suggestion(adv, Row), true
}

// Advise says how to run django in one process when the command line starts it with more than one.
func Advise(program string, argv []string) (pyserver.Advice, bool) {
	server, prefix, args, ok := pyserver.Invocation(program, argv)
	if !ok || server != ID {
		return pyserver.Advice{}, false
	}
	return djangoAdvice(prefix, args)
}

// djangoFlags are the options of runserver that the suggestion carries (they take no value).
var djangoFlags = map[string]bool{
	"--insecure": true, "--nothreading": true, "--ipv6": true, "-6": true, "--nostatic": true,
	"--skip-checks": true, "--noreload": true,
}

// djangoAddrport is the optional argument of runserver: [ADDR:]PORT, with an IPv6 address in
// brackets or a name.
var djangoAddrport = regexp.MustCompile(`^[A-Za-z0-9._:\[\]-]+$`)

func djangoAdvice(prefix, args []string) (pyserver.Advice, bool) {
	if len(args) == 0 || args[0] != "runserver" {
		return pyserver.Advice{}, false
	}
	for _, a := range args {
		if a == "--noreload" {
			return pyserver.Advice{}, false
		}
		if a == "--" {
			return pyserver.Advice{}, false
		}
	}
	adv := pyserver.Advice{
		Server: "django",
		Reason: "the development server of django starts a second process that reloads the code; --noreload keeps one",
	}
	addrport := false
	for _, a := range args[1:] {
		switch {
		case djangoFlags[a]:
		case !strings.HasPrefix(a, "-") && !addrport && djangoAddrport.MatchString(a):
			addrport = true
		default:
			adv.Withheld = true
			adv.Unknown = pyserver.OptionName(a)
			return adv, true
		}
	}
	adv.Command = pyserver.WithPrefix(prefix, append(append([]string{}, args...), "--noreload")...)
	return adv, true
}
