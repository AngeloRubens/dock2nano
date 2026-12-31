// Package apache is the card of httpd and apache2: the suggestion of the report that runs them in
// one process (docs/spec.md).
//
// The command, the environment and the entrypoint that stays come from the rows
// single_process.httpd and single_process.apache2 of hints/hub-tables.yaml, the same ones that the
// table of start modes applies. The card only suggests, and is stricter than the row of apache2
// (Suggest).
package apache

import (
	"fmt"
	"path"
	"slices"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// ID is the name of the card.
const ID = "apache"

// The rows of the catalog that the card reads, by the key of the registry.
const (
	rowHTTPD   = "single_process.httpd"
	rowApache2 = "single_process.apache2"
)

// The scripts of the images that the service has to start the program through for the command to
// apply.
const (
	httpdScript   = "httpd-foreground"
	apache2Script = "apache2-foreground"
)

// ApacheCaveat says how far the suggestion for apache2 was measured.
const ApacheCaveat = "measured on one image only, php:7.2-apache, which answered 200 on nanos with this command; an image with an entrypoint of its own that checks the command (nextcloud) was tried once with the same command, apache started and exited again and again, and the cause is not known"

// HttpdCaveat says how far the suggestion for httpd was measured.
const HttpdCaveat = "measured on one image only, httpd:2.4-alpine replaced by httpd:2.4 (glibc) by the libc twin: run 48319330608 with the command httpd -DONE_PROCESS and run 48347603892 with httpd -DONE_PROCESS -DFOREGROUND (the one suggested here) answered 200 in 3 of 3 trials each, and run 48316697525 without the argument never answered in 3 of 3; the log directives of the image (/proc/self/fd/2) are rewritten in the package by this tool, see the item apache logs; other httpd images were not measured"

// Card is the card of httpd and apache2.
func Card() spec.Card {
	return spec.Card{
		ID:      ID,
		Family:  spec.Server,
		Rows:    []string{rowHTTPD, rowApache2},
		Applies: spec.Matcher{Programs: []string{"httpd", "apache2"}},
		Impl:    planner{},
	}
}

type planner struct{}

// PlanStart is Suggest for the program and the command line of the observation.
func (planner) PlanStart(s spec.Subject) (spec.StartPlan, bool) {
	if s.Obs == nil {
		return spec.StartPlan{}, false
	}
	return Suggest(s.Obs.Program, s.Obs.Argv)
}

// Suggest reads the command line of apache2 or httpd as apache2-foreground / httpd-foreground
// start it. apache starts several processes (fork, prefork); -DONE_PROCESS keeps one. The plan is
// one to tell, not to apply: for apache2 it is given only for the one argument -DFOREGROUND, and
// its words are those the rule of the row gives for that command line, with the values of the
// prefix of the row (/etc/apache2/envvars of the image is not read); for httpd it is given only
// for the arguments start_when of the row. Other arguments of the program are never repeated:
// only their number is told, and Skipped says that there is no command. It is false for any other program, for the applet httpd of busybox, and
// when the command line already keeps one process (-X, -DONE_PROCESS).
//
// Entry.Stay is the list of the row of apache2 for both programs.
func Suggest(program string, argv []string) (spec.StartPlan, bool) {
	if len(argv) == 0 {
		return spec.StartPlan{}, false
	}
	// the program itself, not only argv[0]: busybox runs "httpd" as an applet, with no -DONE_PROCESS
	name := path.Base(argv[0])
	if (name != "apache2" && name != "httpd") || path.Base(program) != name {
		return spec.StartPlan{}, false
	}
	args := argv[1:]
	for _, a := range args {
		if a == "-X" || a == "-DONE_PROCESS" {
			return spec.StartPlan{}, false
		}
	}
	apache2 := row("apache2")
	p := spec.StartPlan{Program: name, Entry: spec.EntryPolicy{Stay: slices.Clone(apache2.EntrypointsStay)}}
	var expected, words []string
	var rule hub.Rewrite
	var script, caveat string
	if name == "httpd" {
		httpd := row("httpd")
		p.Row, p.Kind = rowHTTPD, spec.Added
		p.Reason = "httpd starts several processes (fork, prefork); the option -DONE_PROCESS keeps one"
		expected, script, caveat = httpd.When, httpdScript, HttpdCaveat
		words = slices.Concat([]string{name}, httpd.Args, httpd.When)
	} else {
		rule = rewriteRule(apache2)
		p.Row, p.Kind = rowApache2, spec.Rewrite
		p.Reason = "apache2 starts several processes (fork, prefork); -DONE_PROCESS keeps one, and apache2-foreground sets an environment (from /etc/apache2/envvars) that the command has to write out"
		// stricter than the row, whose keep lists the options that may be carried
		expected, script, caveat = []string{"-DFOREGROUND"}, apache2Script, ApacheCaveat
	}
	if !slices.Equal(args, expected) {
		count := "without arguments"
		if len(args) == 1 {
			count = "with 1 argument"
		} else if len(args) > 1 {
			count = fmt.Sprintf("with %d arguments", len(args))
		}
		p.Reason += "; " + name + " was started " + count + " that are not the ones of " + script
		p.Skipped = trace.WithheldWith("arguments other than -DFOREGROUND")
		return p, true
	}
	if name == "apache2" {
		ruled, unknown, ok := rule.WordsUnknown(append([]string{name}, args...))
		if !ok {
			p.Skipped = trace.WithheldWith(unknown)
			return p, true
		}
		words = ruled
	}
	p.Words, p.Requires, p.Caveat = words, script, caveat
	if name == "apache2" {
		p.Assumed = "environment values (user, group and directories)"
	}
	return p, true
}

// row is a row of the table that ships in the binary. A row that is not there is a mistake of the
// build, which the tests of the card catch.
func row(program string) hub.StartMode {
	m, ok := hub.RowFor(program).Start()
	if !ok {
		panic("apache: no row single_process." + program)
	}
	return m
}

// rewriteRule is the rule of a row that rewrites the command line, which the suggestion for apache2
// is built from. A row without one (start_args in place of start_command: rewrite) is a mistake of
// the table, which the tests of the card catch.
func rewriteRule(m hub.StartMode) hub.Rewrite {
	if m.Rewrite == nil {
		panic("apache: the row single_process." + m.Program + " has no start_rewrite (it needs start_command: rewrite)")
	}
	return *m.Rewrite
}
