package cmd

import (
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
)

// maxExpandDepth is how deep a default word of ${V:-word} may hold another
// reference before the source is left unchecked.
const maxExpandDepth = 8

func isNameStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isNameChar(c byte) bool { return isNameStart(c) || c >= '0' && c <= '9' }

// expandWords replaces the references in s: $X, ${X}, ${X:-w}, ${X-w},
// ${X:+w} and ${X+w}. lookup gives the value of a name and whether it is
// known. It returns false when s holds another form of reference or a name
// whose value is not known, so that the caller leaves s as it is.
func expandWords(s string, lookup func(name string) (string, bool), depth int) (string, bool) {
	if depth > maxExpandDepth {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '$' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i >= len(s) {
			return "", false
		}
		if s[i] != '{' {
			if !isNameStart(s[i]) {
				return "", false
			}
			j := i
			for j < len(s) && isNameChar(s[j]) {
				j++
			}
			v, ok := lookup(s[i:j])
			if !ok {
				return "", false
			}
			b.WriteString(v)
			i = j - 1
			continue
		}
		// the matching closing brace
		level, end := 1, -1
		for j := i + 1; j < len(s) && end < 0; j++ {
			switch {
			case s[j] == '$' && j+1 < len(s) && s[j+1] == '{':
				level++
				j++
			case s[j] == '}':
				level--
				if level == 0 {
					end = j
				}
			}
		}
		if end < 0 {
			return "", false
		}
		inner := s[i+1 : end]
		n := 0
		for n < len(inner) && (n == 0 && isNameStart(inner[n]) || n > 0 && isNameChar(inner[n])) {
			n++
		}
		if n == 0 {
			return "", false
		}
		name, rest := inner[:n], inner[n:]
		v, ok := lookup(name)
		if !ok {
			return "", false
		}
		switch {
		case rest == "":
			b.WriteString(v)
		case strings.HasPrefix(rest, ":-"), strings.HasPrefix(rest, "-"):
			word := strings.TrimPrefix(strings.TrimPrefix(rest, ":"), "-")
			if v != "" || !strings.HasPrefix(rest, ":") {
				b.WriteString(v)
				break
			}
			w, ok := expandWords(word, lookup, depth+1)
			if !ok {
				return "", false
			}
			b.WriteString(w)
		case strings.HasPrefix(rest, ":+"), strings.HasPrefix(rest, "+"):
			word := strings.TrimPrefix(strings.TrimPrefix(rest, ":"), "+")
			if v == "" && strings.HasPrefix(rest, ":") {
				break
			}
			w, ok := expandWords(word, lookup, depth+1)
			if !ok {
				return "", false
			}
			b.WriteString(w)
		default:
			return "", false
		}
		i = end
	}
	return b.String(), true
}

// argUse is an ARG whose value was used to expand a source: given tells that
// the value came from build.args or --build-arg, not from the Dockerfile.
type argUse struct {
	name  string
	given bool
}

// platformArg tells whether docker gives the name its own value (the
// platform names), whatever default the Dockerfile writes for it.
func platformArg(name string) bool {
	return predefinedArgs[name] && name != "SOURCE_DATE_EPOCH"
}

// argValue is the value of the ARG name at a line of the stage st alone:
// declared tells that the stage declares it before the line, given that the
// user gave it, known that the value is known. The value is the one given by
// the user, else the last default of the stage, else the default of the ARG
// of the same name before the first FROM. The platform names are not known
// unless given, and a value that holds a $ is not known.
func argValue(in prebuildInput, st *dockerfile.Stage, line int, name string) (v string, given, declared, known bool) {
	var def *string
	for i, a := range st.Args {
		if a.Name != name || i >= len(st.ArgLines) || st.ArgLines[i] >= line {
			continue
		}
		declared = true
		if a.HasDefault {
			d := a.Default
			def = &d
		}
	}
	if !declared {
		return "", false, false, false
	}
	if g, ok := in.Args[name]; ok {
		return g, true, true, !strings.Contains(g, "$")
	}
	if platformArg(name) {
		return "", false, true, false
	}
	if def != nil {
		v = *def
	} else {
		found := false
		for _, a := range in.File.Args {
			if a.Name == name && a.HasDefault {
				v, found = a.Default, true
			}
		}
		if !found {
			return "", false, true, false
		}
	}
	return v, false, true, !strings.Contains(v, "$")
}

// stageValue is what the Dockerfile says a name is worth at a line of a
// stage. An ENV set before the line wins over an ARG of the same name, and
// the ENV of the stage it builds on is inherited. An ARG counts when it is
// declared in the stage before the line or, as BuildKit does, in a stage it
// builds on (any line there). fromArg tells that the value is the one of an
// ARG and given that the user gave it.
func stageValue(in prebuildInput, st *dockerfile.Stage, line int, name string) (val string, fromArg, given, ok bool) {
	if v, found := envValue(in.File, st, line, name); found {
		return v, false, false, !strings.Contains(v, "$")
	}
	if v, g, declared, known := argValue(in, st, line, name); declared {
		return v, true, g, known
	}
	seen := map[*dockerfile.Stage]bool{st: true}
	for b := in.File.BaseStage(st); b != nil && !seen[b]; b = in.File.BaseStage(b) {
		seen[b] = true
		if v, g, declared, known := argValue(in, b, math.MaxInt, name); declared {
			return v, true, g, known
		}
	}
	return "", false, false, false
}

// envValue is the last ENV of name before line in the stage or, when the stage
// has none, the last ENV of the stage it builds on.
func envValue(f *dockerfile.File, st *dockerfile.Stage, line int, name string) (string, bool) {
	var v string
	found := false
	for i, e := range st.Env {
		if e.Name == name && i < len(st.EnvLines) && st.EnvLines[i] < line {
			v, found = e.Value, true
		}
	}
	if found {
		return v, true
	}
	seen := map[*dockerfile.Stage]bool{st: true}
	for b := f.BaseStage(st); b != nil && !seen[b]; b = f.BaseStage(b) {
		seen[b] = true
		for _, e := range b.Env {
			if e.Name == name {
				v, found = e.Value, true
			}
		}
		if found {
			return v, true
		}
	}
	return "", false
}

// expandSource expands the variables of a COPY or ADD source with the values
// of the Dockerfile. used are the ARGs whose value was taken. It returns false
// when a name has no known value.
func expandSource(in prebuildInput, st *dockerfile.Stage, line int, src string) (out string, used []argUse, ok bool) {
	out, ok = expandWords(src, func(name string) (string, bool) {
		v, fromArg, given, known := stageValue(in, st, line, name)
		if known && fromArg && !slices.ContainsFunc(used, func(u argUse) bool { return u.name == name }) {
			used = append(used, argUse{name, given})
		}
		return v, known
	}, 0)
	return out, used, ok
}

type refKind int

const (
	// plainRef needs a value: $V, ${V} and any form that is not one of the next two.
	plainRef refKind = iota
	// defRef carries a default or an alternative: ${V:-x}, ${V-x}, ${V:+x}, ${V+x}.
	defRef
	// assignRef gives the name a value: ${V:=x}, ${V=x}.
	assignRef
)

type varRef struct {
	pos, end int
	kind     refKind
}

// scanRefs finds the references to the variable name in text. With shell, the
// quoting of a shell is followed: a $ in single quotes or after a backslash is
// not a reference. $$ is never one.
func scanRefs(text, name string, shell bool) []varRef {
	var out []varRef
	inS, inD := false, false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if shell {
			switch {
			case inS:
				if c == '\'' {
					inS = false
				}
				continue
			case c == '\\':
				i++
				continue
			case c == '\'' && !inD:
				inS = true
				continue
			case c == '"':
				inD = !inD
				continue
			}
		}
		if c != '$' {
			continue
		}
		if i+1 < len(text) && text[i+1] == '$' {
			i++
			continue
		}
		j := i + 1
		brace := j < len(text) && text[j] == '{'
		if brace {
			j++
		}
		if !strings.HasPrefix(text[j:], name) {
			continue
		}
		k := j + len(name)
		if k < len(text) && isNameChar(text[k]) {
			continue
		}
		rest := text[k:]
		r := varRef{pos: i, end: k, kind: plainRef}
		switch {
		case !brace:
		case strings.HasPrefix(rest, ":="), strings.HasPrefix(rest, "="):
			r.kind = assignRef
			r.end = len(text)
			if e := strings.IndexByte(rest, '}'); e >= 0 {
				r.end = k + e + 1
			}
		case strings.HasPrefix(rest, ":-"), strings.HasPrefix(rest, "-"), strings.HasPrefix(rest, ":+"), strings.HasPrefix(rest, "+"):
			r.kind = defRef
		}
		out = append(out, r)
	}
	return out
}

// assignRe finds a shell assignment of a name (V=, export V=).
func assignRe(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?:^|[\s;&|(])(?:(?:export|local|declare|readonly|typeset)\s+)?` + regexp.QuoteMeta(name) + `=`)
}

// needsValue tells whether text reads the variable name in a way that needs
// the value of the ARG: a plain reference that is not after an assignment of
// the name in the same text (V=${V:-x}; echo $V, or ${V:=x} and then $V). The
// assignment is taken to end at the next ;, &&, || or line end.
func needsValue(text, name string, shell bool) bool {
	refs := scanRefs(text, name, shell)
	if len(refs) == 0 {
		return false
	}
	eff := math.MaxInt
	for _, m := range assignRe(name).FindAllStringIndex(text, -1) {
		end := len(text)
		for _, sep := range []string{";", "&&", "||", "\n"} {
			if e := strings.Index(text[m[1]:], sep); e >= 0 && m[1]+e < end {
				end = m[1] + e
			}
		}
		eff = min(eff, end)
	}
	for _, r := range refs {
		if r.kind == assignRef {
			eff = min(eff, r.end)
		}
	}
	for _, r := range refs {
		if r.kind == plainRef && r.pos < eff {
			return true
		}
	}
	return false
}

// stageText is the text of an instruction of a stage and its line; line 0 is
// for what has no line. shell tells that the text is read with the quoting of
// a shell.
type stageText struct {
	line  int
	text  string
	shell bool
}

func commandText(c dockerfile.Command) string {
	return c.Shell + " " + strings.Join(c.Exec, " ")
}

// stageTexts are the instructions of a stage that expand a variable when the
// image is built: RUN, COPY and ADD, ENV, the defaults of ARG, WORKDIR, USER,
// LABEL, EXPOSE, VOLUME, STOPSIGNAL and the heredocs. CMD, ENTRYPOINT and
// HEALTHCHECK are not here: docker does not expand an ARG in them, the shell
// of the container reads the environment when it runs. skipArg is the index
// of the ARG whose own text is left out.
func stageTexts(st *dockerfile.Stage, skipArg int) []stageText {
	var out []stageText
	for _, r := range st.Runs {
		out = append(out, stageText{r.Line, commandText(r.Command), true})
	}
	for ci, c := range st.Copies {
		var refs []bool
		if ci < len(st.CopyRefs) {
			refs = st.CopyRefs[ci]
		}
		var parts []string
		for i, src := range c.Sources {
			if i >= len(refs) || refs[i] {
				parts = append(parts, src)
			}
		}
		if len(refs) <= len(c.Sources) || refs[len(c.Sources)] {
			parts = append(parts, c.Dest)
		}
		parts = append(parts, c.From, c.Chown, c.Chmod)
		out = append(out, stageText{c.Line, strings.Join(parts, " "), false})
	}
	for i, e := range st.Env {
		if e.Name == name && i < len(st.EnvLines) && st.EnvLines[i] < line {
			v, found = e.Value, true
		}
	}
	if found {
		return v, true
	}
	seen := map[*dockerfile.Stage]bool{st: true}
	for b := f.BaseStage(st); b != nil && !seen[b]; b = f.BaseStage(b) {
		seen[b] = true
		for _, e := range b.Env {
			if e.Name == name {
				v, found = e.Value, true
			}
		}
		if found {
			return v, true
		}
	}
	return "", false
}

// expandSource expands the variables of a COPY or ADD source with the values
// of the Dockerfile. used are the ARGs whose value was taken. It returns false
// when a name has no known value.
func expandSource(in prebuildInput, st *dockerfile.Stage, line int, src string) (out string, used []argUse, ok bool) {
	out, ok = expandWords(src, func(name string) (string, bool) {
		v, fromArg, given, known := stageValue(in, st, line, name)
		if known && fromArg && !slices.ContainsFunc(used, func(u argUse) bool { return u.name == name }) {
			used = append(used, argUse{name, given})
		}
		return v, known
	}, 0)
	return out, used, ok
}

type refKind int

const (
	// plainRef needs a value: $V, ${V} and any form that is not one of the next two.
	plainRef refKind = iota
	// defRef carries a default or an alternative: ${V:-x}, ${V-x}, ${V:+x}, ${V+x}.
	defRef
	// assignRef gives the name a value: ${V:=x}, ${V=x}.
	assignRef
)

type varRef struct {
	pos, end int
	kind     refKind
}

// scanRefs finds the references to the variable name in text. With shell, the
// quoting of a shell is followed: a $ in single quotes or after a backslash is
// not a reference. $$ is never one.
func scanRefs(text, name string, shell bool) []varRef {
	var out []varRef
	inS, inD := false, false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if shell {
			switch {
			case inS:
				if c == '\'' {
					inS = false
				}
				continue
			case c == '\\':
				i++
				continue
			case c == '\'' && !inD:
				inS = true
				continue
			case c == '"':
				inD = !inD
				continue
			}
		}
		if c != '$' {
			continue
		}
		if i+1 < len(text) && text[i+1] == '$' {
			i++
			continue
		}
		j := i + 1
		brace := j < len(text) && text[j] == '{'
		if brace {
			j++
		}
		if !strings.HasPrefix(text[j:], name) {
			continue
		}
		k := j + len(name)
		if k < len(text) && isNameChar(text[k]) {
			continue
		}
		rest := text[k:]
		r := varRef{pos: i, end: k, kind: plainRef}
		switch {
		case !brace:
		case strings.HasPrefix(rest, ":="), strings.HasPrefix(rest, "="):
			r.kind = assignRef
			r.end = len(text)
			if e := strings.IndexByte(rest, '}'); e >= 0 {
				r.end = k + e + 1
			}
		case strings.HasPrefix(rest, ":-"), strings.HasPrefix(rest, "-"), strings.HasPrefix(rest, ":+"), strings.HasPrefix(rest, "+"):
			r.kind = defRef
		}
		out = append(out, r)
	}
	return out
}

// assignRe finds a shell assignment of a name (V=, export V=).
func assignRe(name string) *regexp.Regexp {
	return regexp.MustCompile(`(?:^|[\s;&|(])(?:(?:export|local|declare|readonly|typeset)\s+)?` + regexp.QuoteMeta(name) + `=`)
}

// needsValue tells whether text reads the variable name in a way that needs
// the value of the ARG: a plain reference that is not after an assignment of
// the name in the same text (V=${V:-x}; echo $V, or ${V:=x} and then $V). The
// assignment is taken to end at the next ;, &&, || or line end.
func needsValue(text, name string, shell bool) bool {
	refs := scanRefs(text, name, shell)
	if len(refs) == 0 {
		return false
	}
	eff := math.MaxInt
	for _, m := range assignRe(name).FindAllStringIndex(text, -1) {
		end := len(text)
		for _, sep := range []string{";", "&&", "||", "\n"} {
			if e := strings.Index(text[m[1]:], sep); e >= 0 && m[1]+e < end {
				end = m[1] + e
			}
		}
		eff = min(eff, end)
	}
	for _, r := range refs {
		if r.kind == assignRef {
			eff = min(eff, r.end)
		}
	}
	for _, r := range refs {
		if r.kind == plainRef && r.pos < eff {
			return true
		}
	}
	return false
}

// stageText is the text of an instruction of a stage and its line; line 0 is
// for what has no line. shell tells that the text is read with the quoting of
// a shell.
type stageText struct {
	line  int
	text  string
	shell bool
}

func commandText(c dockerfile.Command) string {
	return c.Shell + " " + strings.Join(c.Exec, " ")
}

// stageTexts are the instructions of a stage that expand a variable when the
// image is built: RUN, COPY and ADD, ENV, the defaults of ARG, WORKDIR, USER,
// LABEL, EXPOSE, VOLUME, STOPSIGNAL and the heredocs. CMD, ENTRYPOINT and
// HEALTHCHECK are not here: docker does not expand an ARG in them, the shell
// of the container reads the environment when it runs. skipArg is the index
// of the ARG whose own text is left out.
func stageTexts(st *dockerfile.Stage, skipArg int) []stageText {
	var out []stageText
	for _, r := range st.Runs {
		out = append(out, stageText{r.Line, commandText(r.Command), true})
	}
	for _, c := range st.Copies {
		var parts []string
		for i, src := range c.Sources {
			if i >= len(c.Refs) || c.Refs[i] {
				parts = append(parts, src)
			}
		}
		if c.DestRef || c.Refs == nil {
			parts = append(parts, c.Dest)
		}
		parts = append(parts, c.From, c.Chown, c.Chmod)
		out = append(out, stageText{c.Line, strings.Join(parts, " "), false})
	}
	for i, e := range st.Env {
		line := 0
		if i < len(st.EnvLines) {
			line = st.EnvLines[i]
		}
		out = append(out, stageText{line, e.Raw, true})
	}
	for i, a := range st.Args {
		if i == skipArg {
			continue
		}
		line := 0
		if i < len(st.ArgLines) {
			line = st.ArgLines[i]
		}
		// a default on the line of the ARG that is looked at, after it, is read after it
		if skipArg >= 0 && skipArg < len(st.ArgLines) && i > skipArg && line == st.ArgLines[skipArg] {
			line++
		}
		out = append(out, stageText{line, a.RawDefault, true})
	}
	for _, r := range st.Reads {
		out = append(out, stageText{r.Line, r.Text, r.Verb != "heredoc"})
	}
	return out
}

// shadowLine is the line of the first ENV of name after line from; no ENV
// gives the largest line.
func shadowLine(st *dockerfile.Stage, name string, from int) int {
	to := math.MaxInt
	for k, e := range st.Env {
		if e.Name == name && k < len(st.EnvLines) && st.EnvLines[k] > from && st.EnvLines[k] < to {
			to = st.EnvLines[k]
		}
	}
	return to
}

// readsIn tells whether an instruction of the stage after line from and up to
// line to reads the name in a way that needs a value.
func readsIn(st *dockerfile.Stage, name string, from, to, skipArg int) bool {
	for _, t := range stageTexts(st, skipArg) {
		if t.line != 0 && (t.line <= from || t.line > to) {
			continue
		}
		if needsValue(t.text, name, t.shell) {
			return true
		}
	}
	return false
}

// argIsRead tells whether the ARG at index i of the stage is read in a way
// that needs a value: after its declaration, before an ENV of the same name
// replaces it and before a later ARG of the same name gives it a default, or
// in a built stage that builds on this one and does not declare the name
// itself (BuildKit passes the ARGs on). A reference with a default written in
// it, or no reference, does not need one.
func argIsRead(f *dockerfile.File, built []*dockerfile.Stage, st *dockerfile.Stage, i int) bool {
	if i >= len(st.ArgLines) {
		return true
	}
	name, from := st.Args[i].Name, st.ArgLines[i]
	to := shadowLine(st, name, from)
	later := false
	for j := i + 1; j < len(st.Args) && j < len(st.ArgLines); j++ {
		if st.Args[j].Name == name && st.Args[j].HasDefault {
			to, later = min(to, st.ArgLines[j]), true
			break
		}
	}
	if readsIn(st, name, from, to, i) {
		return true
	}
	if later || to != math.MaxInt {
		return false
	}
	var below func(s *dockerfile.Stage) bool
	below = func(s *dockerfile.Stage) bool {
		for _, d := range built {
			if d == s || f.BaseStage(d) != s || slices.ContainsFunc(d.Args, func(a dockerfile.Arg) bool { return a.Name == name }) {
				continue
			}
			dto := shadowLine(d, name, 0)
			if readsIn(d, name, 0, dto, -1) || dto == math.MaxInt && below(d) {
				return true
			}
		}
		return false
	}
	return below(st)
}
