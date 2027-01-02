package cmd

import (
	"path"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// TestScriptRunnerNames pins which program names are taken for an interpreter that runs a script with
// a row of its own (puma run by ruby, celery by python): the script is the program of the row. A name
// is added or taken out of the group and one of these cases changes.
func TestScriptRunnerNames(t *testing.T) {
	cases := []struct {
		program string
		runs    bool
	}{
		{"/usr/local/bin/ruby", true},
		{"/usr/local/bin/ruby3.2", true},
		{"/usr/bin/ruby3.", true},
		{"/usr/bin/ruby2.7.1", true},
		{"/usr/bin/perl", true},
		{"/usr/local/bin/python", true},
		{"/usr/local/bin/python3", true},
		{"/usr/local/bin/python3.12", true},
		{"/usr/bin/python3.11.4", true},
		{"ruby", true},
		// names that look alike and are not in the group
		{"/usr/bin/perl5", false},
		{"/usr/bin/perl5.36", false},
		{"/usr/bin/pypy3", false},
		{"/usr/bin/pythonw", false},
		{"/usr/bin/python3-config", false},
		{"/usr/bin/ruby-build", false},
		{"/usr/bin/rubyx", false},
		{"/usr/bin/Ruby", false},
		{"/usr/bin/Python3", false},
		{"/usr/bin/php", false},
		{"/usr/bin/node", false},
		{"/usr/bin/nodejs", false},
		{"/usr/bin/bun", false},
		{"/usr/bin/deno", false},
		{"/bin/sh", false},
		{"/bin/bash", false},
		{"/usr/bin/java", false},
	}
	for _, c := range cases {
		t.Run(c.program, func(t *testing.T) {
			base := path.Base(c.program)
			res := &observe.Result{
				Program: c.program,
				Argv:    []string{base, "/usr/local/bundle/bin/puma", "-w", "2", "config.ru"},
			}
			sm, words, _, _ := rewrittenStartMode(res)
			if !c.runs {
				if sm != nil || words != nil {
					t.Fatalf("%s is not an interpreter of the group, and the script was taken as the program: %+v", base, sm)
				}
				return
			}
			if sm == nil {
				t.Fatalf("%s is an interpreter of the group, and the row of puma was not found", base)
			}
			if len(words) < 2 || words[0] != base || words[1] != "/usr/local/bundle/bin/puma" {
				t.Fatalf("the interpreter and the script are not kept: %v", words)
			}
		})
	}
}

// An option as the first argument is not a script, for any interpreter of the group.
func TestScriptRunnerOptionFirst(t *testing.T) {
	for _, prog := range []string{"ruby", "perl", "python3.12"} {
		res := &observe.Result{Program: "/usr/bin/" + prog, Argv: []string{prog, "-w", "/usr/local/bundle/bin/puma"}}
		if sm, _, _, _ := rewrittenStartMode(res); sm != nil {
			t.Errorf("%s with an option first: the script was taken as the program", prog)
		}
	}
}
