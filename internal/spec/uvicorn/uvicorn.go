// Package uvicorn is the card of uvicorn: with --workers above 1 or with --reload it starts more
// than one process (docs/spec.md).
package uvicorn

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/spec/pyserver"
)

// ID is the name of the card.
const ID = "uvicorn"

// Row is the key of the row of the catalog that the card reads.
const Row = "single_process.uvicorn"

// Card is the card of uvicorn.
func Card() spec.Card {
	return card(pyserver.TableLookup)
}

func card(lookup pyserver.Lookup) spec.Card {
	match := pyserver.Match(ID, "uvicorn", Row)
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
// for any other program, and for uvicorn when it already runs as one process.
func Suggest(program string, argv []string) (spec.StartPlan, bool) {
	adv, ok := Advise(program, argv)
	if !ok {
		return spec.StartPlan{}, false
	}
	return pyserver.Suggestion(adv, Row), true
}

// Advise says how to run uvicorn in one process when the command line starts it with more than one.
func Advise(program string, argv []string) (pyserver.Advice, bool) {
	server, prefix, args, ok := pyserver.Invocation(program, argv)
	if !ok || server != ID {
		return pyserver.Advice{}, false
	}
	return uvicornAdvice(prefix, args)
}

// uvicornFlags are the options of uvicorn that the suggestion carries and that take no value;
// uvicornValues take one (the next word, or after =). Any other option makes the command withheld:
// it may hold a secret (a key password, a header) or not be known.
var uvicornFlags = map[string]bool{
	"--factory": true, "--proxy-headers": true, "--no-proxy-headers": true, "--no-access-log": true,
	"--access-log": true, "--no-server-header": true, "--no-date-header": true,
}

var uvicornValues = map[string]bool{
	"--host": true, "--port": true, "--uds": true, "--fd": true, "--app-dir": true,
	"--root-path": true, "--forwarded-allow-ips": true, "--log-level": true, "--loop": true,
	"--http": true, "--ws": true, "--lifespan": true, "--interface": true,
}

// uvicornNumbers are harmless options that take a number (the next word, or after =); the value is
// checked, and any other text withholds the command.
var uvicornNumbers = map[string]bool{
	"--timeout-keep-alive": true, "--limit-concurrency": true, "--backlog": true,
	"--limit-max-requests": true, "--timeout-graceful-shutdown": true,
	"--h11-max-incomplete-event-size": true,
}

var digits = regexp.MustCompile(`^[0-9]{1,18}$`)

// uvicornReloadValues are the options of the reloader; they are left out together with --reload.
// UVICORN_RELOAD and UVICORN_WORKERS of the environment are not looked at here.
var uvicornReloadValues = map[string]bool{
	"--reload-dir": true, "--reload-include": true, "--reload-exclude": true, "--reload-delay": true,
}

func uvicornAdvice(prefix, args []string) (pyserver.Advice, bool) {
	var kept []string
	changed, hasApp := false, false
	unknown := ""
	mark := func(a string) {
		if unknown == "" {
			unknown = pyserver.OptionName(a)
		}
	}
	workersAt, lastWorkers := -1, 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, hasValue := a, "", false
		if strings.HasPrefix(a, "--") {
			name, value, hasValue = strings.Cut(a, "=")
		}
		switch {
		case name == "--reload" && !hasValue:
			changed = true
		case uvicornReloadValues[name]:
			if !hasValue {
				i++
			}
		case name == "--workers":
			if !hasValue {
				if i+1 >= len(args) {
					return pyserver.Advice{}, false
				}
				i++
				value = args[i]
			}
			n, err := strconv.Atoi(value)
			if err != nil {
				return pyserver.Advice{}, false
			}
			// click keeps the last value of an option given more than once
			lastWorkers = n
			if workersAt < 0 {
				workersAt = len(kept)
			}
		case uvicornFlags[name] && !hasValue:
			kept = append(kept, a)
		case uvicornNumbers[name]:
			word := a
			if !hasValue {
				if i+1 >= len(args) {
					mark(a)
					break
				}
				i++
				value = args[i]
				word = args[i]
			}
			if !digits.MatchString(value) {
				mark(a)
				break
			}
			if hasValue {
				kept = append(kept, word)
			} else {
				kept = append(kept, a, word)
			}
		case uvicornValues[name]:
			if hasValue {
				kept = append(kept, a)
				break
			}
			if i+1 >= len(args) {
				mark(a)
				break
			}
			i++
			kept = append(kept, a, args[i])
		case !strings.HasPrefix(a, "-") && !hasApp && pyserver.IsAppSpec(a):
			hasApp = true
			kept = append(kept, a)
		default:
			mark(a)
		}
	}
	if lastWorkers > 1 {
		changed = true
	}
	if !changed {
		return pyserver.Advice{}, false
	}
	adv := pyserver.Advice{
		Server: "uvicorn",
		Reason: "uvicorn starts one process per worker, and a reloader process with --reload; --workers (above 1) and --reload are left out, and --workers 1 is written because WEB_CONCURRENCY or UVICORN_WORKERS in the environment would start workers again; UVICORN_RELOAD in the environment is not covered by --workers 1, and uvicorn has no --no-reload",
	}
	if unknown != "" {
		adv.Withheld = true
		adv.Unknown = unknown
		return adv, true
	}
	// --workers 1 stands in place of the first --workers given, else at the end
	at := len(kept)
	if workersAt >= 0 {
		at = workersAt
	}
	kept = append(kept[:at:at], append([]string{"--workers", "1"}, kept[at:]...)...)
	adv.Command = pyserver.WithPrefix(prefix, kept...)
	return adv, true
}
