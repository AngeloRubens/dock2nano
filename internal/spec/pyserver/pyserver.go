// Package pyserver is what the cards of django, uvicorn and gunicorn share: how their command line
// is read, the advice that a card builds from it and the start plans made of an advice
// (docs/spec.md).
//
// Some servers start more than one process by default, and have an option, or a sibling program,
// that keeps one. The suggestion of the report reads the command line only (the plan that is
// applied by the card of gunicorn also reads its configuration file and the environment): it is a
// guess for the user to review, and a command is applied only through the rows single_process.django, single_process.gunicorn and
// single_process.uvicorn of hints/hub-tables.yaml.
package pyserver

import (
	"path"
	"regexp"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

var (
	pythonName = regexp.MustCompile(`^python(\d+(\.\d+)*)?$`)
	appSpec    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*:[A-Za-z_][A-Za-z0-9_]*$`)
)

// IsAppSpec says whether s names an application as module:attribute.
func IsAppSpec(s string) bool { return appSpec.MatchString(s) }

// WithPrefix is the words that start a server followed by rest, in a new slice.
func WithPrefix(prefix []string, rest ...string) []string {
	out := append([]string{}, prefix...)
	return append(out, rest...)
}

// Lookup finds the start mode of a program in the table. TableLookup is that of the binary.
type Lookup func(program string) (hub.StartMode, bool)

// TableLookup is the Lookup of the table that ships in the binary.
func TableLookup(program string) (hub.StartMode, bool) { return hub.RowFor(program).Start() }

// rowPrefix is what a key of the catalog of a start mode starts with.
const rowPrefix = "single_process."

// Match is the Matcher.Func of the card id of the server: it names the row when the observed command
// line starts that server.
func Match(id, server, row string) func(spec.Subject) (spec.Match, bool) {
	return func(s spec.Subject) (spec.Match, bool) {
		if s.Obs == nil {
			return spec.Match{}, false
		}
		if got, _, _, ok := Invocation(s.Obs.Program, s.Obs.Argv); !ok || got != server {
			return spec.Match{}, false
		}
		return spec.Match{Card: id, Row: row}, true
	}
}

// Row is the row of the table that the match names, when it is one whose command is built by a card
// (start_command: single_process).
func Row(m spec.Match, lookup Lookup) (hub.StartMode, bool) {
	mode, ok := lookup(strings.TrimPrefix(m.Row, rowPrefix))
	if !ok || mode.Command != hub.StartCommandSingleProcess {
		return hub.StartMode{}, false
	}
	return mode, true
}

// Plan is the start plan that replaces the command with the one of the advice, by the row of the
// match. When the advice has no command the plan says so in Skipped and has no words. Assumed is
// left to the card: what the report of an applied plan says is longer than Advice.Assumed.
func Plan(adv Advice, m spec.Match, mode hub.StartMode) spec.StartPlan {
	p := spec.StartPlan{
		Program:  mode.Program,
		Row:      m.Row,
		Kind:     spec.Replace,
		Words:    adv.Command,
		Reason:   adv.Reason,
		Evidence: mode.Evidence,
		Entry:    spec.EntryPolicy{Stay: mode.EntrypointsStay, Replace: mode.Entrypoints},
	}
	switch {
	case adv.Withheld:
		p.Skipped = trace.WithheldWith(adv.Unknown)
	case len(adv.Command) == 0:
		p.Skipped = "no command that runs it in one process can be built from the observed command line"
	}
	return p
}

// Suggestion is the plan that the report tells for the advice of a server whose row has the key row.
// It is not one to apply: it has no entrypoint that stays and no evidence.
func Suggestion(adv Advice, row string) spec.StartPlan {
	p := spec.StartPlan{Program: adv.Server, Row: row, Kind: spec.Replace, Words: adv.Command, Reason: adv.Reason, Assumed: adv.Assumed}
	if adv.Withheld {
		p.Skipped = trace.WithheldWith(adv.Unknown)
	}
	return p
}

// Advice is what is known about running a multi-process program in one process.
type Advice struct {
	// Server is "django", "uvicorn" or "gunicorn".
	Server string

	// Command is the command that runs the program in one process, as words. It is empty when no
	// command could be built from the command line.
	Command []string

	// Reason says why the program starts more than one process, and what was changed.
	Reason string

	// Assumed says which values of the command were not found in the command line and were
	// assumed ("host and port"), or is "" when none was.
	Assumed string

	// Chdir is the directory gunicorn changes to (--chdir or the setting chdir), carried as
	// --app-dir, or "".
	Chdir string

	// Withheld is true when a command could have been built but a word of the command line is not
	// one the suggestion carries (an option that may hold a secret or is not known): nothing of the
	// command line is repeated then.
	Withheld bool

	// Unknown names the first option (its name, never its value) or setting that made the command
	// withheld, or is "" when it is not one that can be named.
	Unknown string
}

// OptionName is the name of an option word without its value: --name=value gives --name, and
// -pVALUE gives -p... . A word that is not an option gives "an argument that is not an option".
func OptionName(a string) string {
	switch {
	case strings.HasPrefix(a, "--"):
		n, _, _ := strings.Cut(a, "=")
		return n
	case strings.HasPrefix(a, "-") && len(a) > 2:
		// -kVALUE: the value may be a secret
		return a[:2] + "..."
	case strings.HasPrefix(a, "-") && len(a) > 1:
		return a
	}
	return "an argument that is not an option"
}

// Invocation reads a command line that starts one of the servers: the server, the words that
// start it (the interpreter, its options, the script) and the arguments of the server.
func Invocation(program string, argv []string) (server string, prefix, args []string, ok bool) {
	if len(argv) == 0 {
		return "", nil, nil, false
	}
	known := func(name string) string {
		switch name {
		case "uvicorn", "gunicorn":
			return name
		case "django-admin":
			return "django"
		}
		return ""
	}
	if s := known(path.Base(argv[0])); s != "" {
		return s, argv[:1], argv[1:], true
	}
	if !pythonName.MatchString(path.Base(argv[0])) && !pythonName.MatchString(path.Base(program)) {
		return "", nil, nil, false
	}
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "-m":
			if i+1 >= len(argv) {
				return "", nil, nil, false
			}
			mod := argv[i+1]
			if mod == "django" {
				return "django", argv[:i+2], argv[i+2:], true
			}
			if s := known(mod); s != "" && s != "django" {
				return s, argv[:i+2], argv[i+2:], true
			}
			return "", nil, nil, false
		case a == "-c" || a == "-" || a == "--":
			return "", nil, nil, false
		case a == "-W" || a == "-X":
			// the value is the next word
			i++
		case strings.HasPrefix(a, "-"):
		default:
			b := path.Base(a)
			if b == "manage.py" {
				return "django", argv[:i+1], argv[i+1:], true
			}
			if s := known(b); s == "uvicorn" || s == "gunicorn" {
				return s, argv[:i+1], argv[i+1:], true
			}
			return "", nil, nil, false
		}
	}
	return "", nil, nil, false
}
