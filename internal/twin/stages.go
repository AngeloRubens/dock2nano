package twin

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
)

// apkWord matches the command apk (also /sbin/apk) as a word of a shell line.
var apkWord = regexp.MustCompile("(?:^|[\\s;&|(`$/])apk(?:\\s|$|;|&|\\|)")

// busyboxUser matches adduser or addgroup with a flag that only the busybox
// version has: -D (adduser) and -S (addgroup, adduser).
var busyboxUser = regexp.MustCompile(`(?:^|[\s;&|(])(?:adduser|addgroup)\s(?:[^;&|\n]*\s)?-[a-zA-Z]*[DS][a-zA-Z]*(?:\s|$)`)

// AlpineIdiom returns what a RUN line holds that works on Alpine only, or "".
func AlpineIdiom(line string) string {
	switch {
	case apkWord.MatchString(line):
		return "apk"
	case busyboxUser.MatchString(line):
		return "adduser or addgroup with a busybox flag"
	}
	return ""
}

// stageIdiom returns the first Alpine-only idiom of the RUN lines of a stage
// (shell form, exec form and heredoc bodies) and of its SHELL, or "".
func stageIdiom(s *dockerfile.Stage) string {
	for _, r := range s.Runs {
		line := r.Command.Shell
		if len(r.Command.Exec) > 0 {
			line = strings.Join(r.Command.Exec, " ")
		}
		if w := AlpineIdiom(line); w != "" {
			return w
		}
	}
	for _, rd := range s.Reads {
		if rd.Verb == "RUN" || rd.Verb == "RUN heredoc" {
			if w := AlpineIdiom(rd.Text); w != "" {
				return w
			}
		}
	}
	for _, w := range s.Shell {
		if w == "ash" || strings.HasSuffix(w, "/ash") {
			return "the ash shell"
		}
	}
	return ""
}

// Decision is what the rule says about one stage of a Dockerfile that starts
// from an Alpine image.
type Decision struct {
	// Line is the line of the FROM and Base the image written in it.
	Line int
	Base string
	// Twin is the image that replaces Base, "" when the stage is kept.
	Twin string
	// Note says why the stage was kept; "" for a stage that is swapped.
	Note string
}

// Resolve gives the first of the candidates that exists, or "" when none does.
type Resolve func(cands []string) (string, error)

// Plan applies the rule to the stages 0..last of f (last < 0 means all of
// them) and returns one Decision for each stage that starts from an Alpine
// image, in file order. A stage is swapped when its base has a twin that
// exists, no RUN of it (or of a stage built on it) holds an Alpine-only
// idiom, and every stage that copies from it with COPY --from is swapped too
// or is not Alpine. A stage whose base is another stage is never decided by
// itself: it follows its base.
func Plan(f *dockerfile.File, last int, resolve Resolve) ([]Decision, error) {
	n := len(f.Stages)
	if last >= 0 && last+1 < n {
		n = last + 1
	}
	stages := f.Stages[:n]
	index := map[*dockerfile.Stage]int{}
	for i, s := range f.Stages {
		index[s] = i
	}
	// root[i] is the stage whose base is an image, which stage i starts from
	root := make([]int, n)
	for i, s := range stages {
		root[i] = i
		if b := f.BaseStage(s); b != nil {
			root[i] = root[index[b]]
		}
	}
	decide := map[int]*Decision{}
	for i, s := range stages {
		if root[i] != i || s.Base == "" || s.Base == "scratch" {
			continue
		}
		if strings.Contains(s.Base, "$") {
			if argsMentionAlpine(f) {
				decide[i] = &Decision{Line: s.Line, Base: s.Base, Note: "alpine stage kept: the base image " + s.Base + " is a variable"}
			}
			continue
		}
		cands, ok := Candidates(s.Base)
		if !ok {
			continue
		}
		d := &Decision{Line: s.Line, Base: s.Base}
		decide[i] = d
		twin, err := resolve(cands)
		if err != nil {
			return nil, err
		}
		if twin == "" {
			d.Note = fmt.Sprintf("alpine stage kept: no glibc twin of %s was found (tried %s)", s.Base, strings.Join(cands, ", "))
			continue
		}
		d.Twin = twin
	}
	// an Alpine idiom in a stage keeps the stage it starts from
	for i, s := range stages {
		d := decide[root[i]]
		if d == nil || d.Twin == "" {
			continue
		}
		if w := stageIdiom(s); w != "" {
			d.Twin = ""
			d.Note = "alpine stage kept: RUN uses " + w
		}
	}
	// a swapped stage that feeds a stage that stays Alpine is kept: its
	// output is linked against glibc and would not run there
	for changed := true; changed; {
		changed = false
		for i, s := range stages {
			for _, c := range s.Copies {
				if c.From == "" {
					continue
				}
				src := f.Stage(c.From)
				if src == nil || index[src] >= n {
					continue
				}
				sr := root[index[src]]
				sd := decide[sr]
				if sd == nil || sd.Twin == "" || sr == root[i] {
					continue
				}
				if staysAlpine(stages, decide, root[i]) {
					sd.Twin = ""
					sd.Note = "alpine stage kept: its output is copied into a stage that stays Alpine"
					changed = true
				}
			}
		}
	}
	var out []Decision
	for i := range stages {
		if d := decide[i]; d != nil {
			out = append(out, *d)
		}
	}
	return out, nil
}

// argsMentionAlpine reports whether an ARG before the first FROM has Alpine in
// its default, so that FROM ${NAME} may be an Alpine image.
func argsMentionAlpine(f *dockerfile.File) bool {
	for _, a := range f.Args {
		if strings.Contains(strings.ToLower(a.Default), "alpine") {
			return true
		}
	}
	return false
}

// staysAlpine reports whether the stage r, whose base is an image, is Alpine
// and is not swapped: its decision has no twin, or it starts from the image
// alpine itself, which has no decision.
func staysAlpine(stages []*dockerfile.Stage, decide map[int]*Decision, r int) bool {
	if d := decide[r]; d != nil {
		return d.Twin == ""
	}
	return IsAlpineOS(stages[r].Base)
}

var fromLine = regexp.MustCompile(`(?i)^(\s*FROM\s+(?:--\S+\s+)*)(\S+)`)

// Rewrite returns a copy of the Dockerfile text with the base image of each
// decision that has a twin replaced. Only the image after FROM changes. It
// fails when a FROM line is not as the parser saw it, so that a wrong line is
// never written.
func Rewrite(src string, ds []Decision) (string, error) {
	lines := strings.Split(src, "\n")
	for _, d := range ds {
		if d.Twin == "" {
			continue
		}
		if d.Line < 1 || d.Line > len(lines) {
			return "", fmt.Errorf("line %d is not in the Dockerfile", d.Line)
		}
		l := lines[d.Line-1]
		m := fromLine.FindStringSubmatchIndex(l)
		if m == nil || strings.Trim(l[m[4]:m[5]], `"'`) != d.Base {
			return "", fmt.Errorf("line %d is not a FROM of %s", d.Line, d.Base)
		}
		lines[d.Line-1] = l[:m[4]] + d.Twin + l[m[5]:]
	}
	return strings.Join(lines, "\n"), nil
}
