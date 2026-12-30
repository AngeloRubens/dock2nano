package cmd

import (
	"math"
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

// shiftRef gives isRef for a word that starts at offset off of the string
// isRef is about; nil stays nil (every $ is a reference).
func shiftRef(isRef func(int) bool, off int) func(int) bool {
	if isRef == nil {
		return nil
	}
	return func(pos int) bool { return isRef(pos + off) }
}

// unsetValue is what a lookup gives for a name that is known to have no value,
// which differs from an empty one in ${X-w} and ${X+w}. No Dockerfile holds it.
const unsetValue = "\x00unset"

// expandWords replaces the references in s: $X, ${X}, ${X:-w}, ${X-w},
// ${X:+w} and ${X+w}. lookup gives the value of a name and whether it is
// known. It returns false when s holds another form of reference or a name
// whose value is not known, so that the caller leaves s as it is. isRef, when
// it is not nil, tells whether the $ at an offset of s is a reference; any
// other $ is kept as a character. A lookup that gives unsetValue tells that the
// name is known to be unset.
func expandWords(s string, lookup func(name string) (string, bool), depth int, isRef func(pos int) bool) (string, bool) {
	if depth > maxExpandDepth {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '$' || isRef != nil && !isRef(i) {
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
			if v != unsetValue {
				b.WriteString(v)
			}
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
		unset := v == unsetValue
		if unset {
			v = ""
		}
		switch {
		case rest == "":
			b.WriteString(v)
		case strings.HasPrefix(rest, ":-"), strings.HasPrefix(rest, "-"):
			word := strings.TrimPrefix(strings.TrimPrefix(rest, ":"), "-")
			if !unset && (v != "" || !strings.HasPrefix(rest, ":")) {
				b.WriteString(v)
				break
			}
			w, ok := expandWords(word, lookup, depth+1, shiftRef(isRef, i+1+n+len(rest)-len(word)))
			if !ok {
				return "", false
			}
			b.WriteString(w)
		case strings.HasPrefix(rest, ":+"), strings.HasPrefix(rest, "+"):
			word := strings.TrimPrefix(strings.TrimPrefix(rest, ":"), "+")
			if unset || v == "" && strings.HasPrefix(rest, ":") {
				break
			}
			w, ok := expandWords(word, lookup, depth+1, shiftRef(isRef, i+1+n+len(rest)-len(word)))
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

// platformArg tells whether the name is one of the platform arguments that
// docker gives a value to. A default of an ARG before the first FROM replaces
// that value in a FROM; in a stage the value is taken as not known unless given.
func platformArg(name string) bool {
	return predefinedArgs[name] && name != "SOURCE_DATE_EPOCH"
}

// argVal is what argValue finds: the value v, whether the user gave it, whether
// the stage declares the ARG, whether the declaration gives it a value (given,
// a default or a default before the first FROM), whether the value is known
// and the line of the last declaration that gives it a value (a later ARG V
// without a default does not set it again).
type argVal struct {
	v                         string
	given, declared, hasValue bool
	known                     bool
	last                      int
}

// argValue is the value of the ARG name at a line of the stage st alone:
// declared tells that the stage declares it before the line. The value is
// the one given by the user, else the last default of the stage, else the
// default of the ARG of the same name before the first FROM. The platform
// names are not known unless given, and a value that holds a $ is not known.
func argValue(in prebuildInput, st *dockerfile.Stage, line int, name string) argVal {
	var r argVal
	var def *string
	// a declaration gives the variable a value when the user gave one, when
	// the ARG before the first FROM has a default, or when it has its own
	_, givenArg := in.Args[name]
	globalDef := false
	for _, a := range in.File.Args {
		globalDef = globalDef || a.Name == name && a.HasDefault
	}
	for i, a := range st.Args {
		if a.Name != name || i >= len(st.ArgLines) || st.ArgLines[i] >= line {
			continue
		}
		r.declared = true
		if a.HasDefault || givenArg || globalDef {
			r.last = max(r.last, st.ArgLines[i])
		}
		if a.HasDefault {
			d := a.Default
			def = &d
		}
	}
	if !r.declared {
		return r
	}
	if g, ok := in.Args[name]; ok {
		r.v, r.given, r.hasValue, r.known = g, true, true, !strings.Contains(g, "$")
		return r
	}
	if platformArg(name) {
		r.hasValue = true
		return r
	}
	if def != nil {
		r.v = *def
	} else {
		found := false
		for _, a := range in.File.Args {
			if a.Name == name && a.HasDefault {
				r.v, found = a.Default, true
			}
		}
		if !found {
			return r
		}
	}
	r.hasValue, r.known = true, !strings.Contains(r.v, "$")
	return r
}

// valueFound is a lookupValue result: the value, whether it is the one of an
// ARG and whether the user gave it, whether it is known, and whether the name
// has a value at all.
type valueFound struct {
	v                     string
	fromArg, given, known bool
	ok                    bool
}

// lookupValue is what the Dockerfile says a name is worth at a line of a
// stage. An ENV set before the line, in the stage or in a stage it builds on,
// wins over an ARG of the same name, unless an ARG of the stage with a value
// (a default or a given one) is declared after that ENV: docker then takes the
// value of the ARG. An ARG without a value after the ENV leaves it as it is,
// and so does the ARG that a stage inherits from the one it builds on (all
// observed by .github/workflows/docker-arg.yml). An ARG counts when the stage
// declares it before the line or a stage it builds on declares it.
func lookupValue(in prebuildInput, st *dockerfile.Stage, line int, name string) valueFound {
	own := argValue(in, st, line, name)
	if v, el, ok := envValue(in.File, st, line, name); ok {
		if own.declared && own.hasValue && own.last > el {
			return valueFound{own.v, true, own.given, own.known, true}
		}
		return valueFound{v, false, false, !strings.Contains(v, "$"), true}
	}
	if own.declared {
		return valueFound{own.v, true, own.given, own.known, true}
	}
	seen := map[*dockerfile.Stage]bool{st: true}
	for b := in.File.BaseStage(st); b != nil && !seen[b]; b = in.File.BaseStage(b) {
		seen[b] = true
		if r := argValue(in, b, math.MaxInt, name); r.declared {
			return valueFound{r.v, true, r.given, r.known, true}
		}
	}
	return valueFound{}
}

// ownEnv is the last ENV of name before line in the stage, with its line.
func ownEnv(st *dockerfile.Stage, line int, name string) (string, int, bool) {
	var v string
	el, ok := 0, false
	for i, e := range st.Env {
		if e.Name == name && i < len(st.EnvLines) && st.EnvLines[i] < line {
			v, el, ok = e.Value, st.EnvLines[i], true
		}
	}
	return v, el, ok
}

// envValue is the last ENV of name before line in the stage with its line or,
// when the stage has none, the last ENV of the stage it builds on (line 0).
func envValue(f *dockerfile.File, st *dockerfile.Stage, line int, name string) (string, int, bool) {
	if v, el, ok := ownEnv(st, line, name); ok {
		return v, el, true
	}
	var v string
	seen := map[*dockerfile.Stage]bool{st: true}
	for b := f.BaseStage(st); b != nil && !seen[b]; b = f.BaseStage(b) {
		seen[b] = true
		ok := false
		for _, e := range b.Env {
			if e.Name == name {
				v, ok = e.Value, true
			}
		}
		if ok {
			return v, 0, true
		}
	}
	return "", 0, false
}

// expandSource expands the variables of a COPY or ADD source with the values
// of the Dockerfile. refAt are the offsets of the $ that are references (nil
// for every $). used are the ARGs whose value was taken. It returns false when
// a name has no known value.
func expandSource(in prebuildInput, st *dockerfile.Stage, line int, src string, refAt []int, all bool) (out string, used []argUse, ok bool) {
	var isRef func(int) bool
	if !all {
		isRef = func(pos int) bool { return slices.Contains(refAt, pos) }
	}
	out, ok = expandWords(src, func(name string) (string, bool) {
		r := lookupValue(in, st, line, name)
		if r.known && r.fromArg && !slices.ContainsFunc(used, func(u argUse) bool { return u.name == name }) {
			used = append(used, argUse{name, r.given})
		}
		return r.v, r.known
	}, 0, isRef)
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

// quoteMode is how the quoting of a text is followed when it is searched for
// references.
type quoteMode int

const (
	// noQuote: every $ is a reference.
	noQuote quoteMode = iota
	// shellMode: the quoting of a shell; a $ in single quotes or after a
	// backslash is not a reference.
	shellMode
	// escapeOnly: only the backslash counts (the body of an unquoted heredoc,
	// where a quote is an ordinary character).
	escapeOnly
)

// scanRefs finds the references to the variable name in text. $$ is never one.
func scanRefs(text, name string, mode quoteMode) []varRef {
	var out []varRef
	inS, inD := false, false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if mode == escapeOnly && c == '\\' {
			i++
			continue
		}
		if mode == shellMode {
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

// simpleCommands splits text into the simple commands that are not inside
// parentheses or quotes, at ;, & (so also && and ||), | and a line end. A
// backslash escapes the next character.
func simpleCommands(text string) [][2]int {
	var out [][2]int
	start, depth := 0, 0
	inS, inD, inBack := false, false, false
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case inS:
			if c == '\'' {
				inS = false
			}
		case c == '\\':
			i++
		case c == '\'' && !inD:
			inS = true
		case c == '"':
			inD = !inD
		case inD:
		case c == '(' || c == '`' && !inBack:
			depth++
			inBack = inBack || c == '`'
		case c == ')':
			if depth > 0 {
				depth--
			}
		case c == '`':
			inBack = false
			if depth > 0 {
				depth--
			}
		case c == '&' && (i > 0 && (text[i-1] == '>' || text[i-1] == '<') || i+1 < len(text) && text[i+1] == '>'):
			// a redirection: 2>&1, >&2, &>file
		case depth == 0 && (c == ';' || c == '\n' || c == '|' || c == '&'):
			out = append(out, [2]int{start, i})
			start = i + 1
		}
	}
	return append(out, [2]int{start, len(text)})
}

// shellWords splits a simple command into words at white space that is not
// inside quotes or parentheses.
func shellWords(cmd string) []string {
	var out []string
	start, depth := -1, 0
	inS, inD, inBack := false, false, false
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if start < 0 && (c == ' ' || c == '\t' || c == '\n' || c == '\r') {
			continue
		}
		if start < 0 {
			start = i
		}
		switch {
		case inS:
			if c == '\'' {
				inS = false
			}
		case c == '\\':
			i++
		case c == '\'' && !inD:
			inS = true
		case c == '"':
			inD = !inD
		case inD:
		case c == '(' || c == '`' && !inBack:
			depth++
			inBack = inBack || c == '`'
		case c == ')':
			if depth > 0 {
				depth--
			}
		case c == '`':
			inBack = false
			if depth > 0 {
				depth--
			}
		case depth == 0 && (c == ' ' || c == '\t' || c == '\n' || c == '\r'):
			out = append(out, cmd[start:i])
			start = -1
		}
	}
	if start >= 0 {
		out = append(out, cmd[start:])
	}
	return out
}

// assignedName is the name of a word of the form NAME=value.
func assignedName(w string) (string, bool) {
	if w == "" || !isNameStart(w[0]) {
		return "", false
	}
	n := 1
	for n < len(w) && isNameChar(w[n]) {
		n++
	}
	if n < len(w) && w[n] == '=' {
		return w[:n], true
	}
	return "", false
}

// redirection tells whether a word of a simple command is a redirection
// (>file, 2>&1, <in) and whether it takes the next word as its target.
func redirection(w string) (is, takesNext bool) {
	i := 0
	for i < len(w) && w[i] >= '0' && w[i] <= '9' {
		i++
	}
	if i >= len(w) || w[i] != '>' && w[i] != '<' {
		return false, false
	}
	j := i
	for j < len(w) && (w[j] == '>' || w[j] == '<' || w[j] == '&' || w[j] == '|') {
		j++
	}
	return true, j == len(w)
}

// assignsOnly tells whether the simple command only assigns shell variables
// (V=x, W=y, export V=x, with redirections allowed) and one of them is name,
// or is read V or for V in. V=x make is not such a command: the value is for
// make only.
func assignsOnly(cmd, name string) bool {
	var words []string
	skip := false
	for _, w := range shellWords(cmd) {
		if skip {
			skip = false
			continue
		}
		if is, next := redirection(w); is {
			skip = next
			continue
		}
		words = append(words, w)
	}
	if len(words) == 0 {
		return false
	}
	switch words[0] {
	case "export", "local", "declare", "readonly", "typeset":
		words = words[1:]
	case "read":
		for _, w := range words[1:] {
			if w == name {
				return true
			}
		}
		return false
	case "for":
		return len(words) > 2 && words[1] == name && words[2] == "in"
	}
	found := false
	for _, w := range words {
		n, ok := assignedName(w)
		if !ok {
			return false
		}
		found = found || n == name
	}
	return found
}

// needsValue tells whether text reads the variable name in a way that needs
// the value of the ARG: a plain reference that is not after an assignment of
// the name in the same text. With assign, a simple command that only assigns
// the name (V=${V:-x}; echo $V, export V=x; echo $V) counts, and the
// reference is after it when it is after the end of that command. ${V:=x}
// is an assignment too. An assignment inside parentheses or quotes, or in
// front of a command (V=x make), is not one.
func needsValue(text, name string, mode quoteMode, assign bool) bool {
	refs := scanRefs(text, name, mode)
	if len(refs) == 0 {
		return false
	}
	eff := math.MaxInt
	if assign {
		for _, seg := range simpleCommands(text) {
			if assignsOnly(text[seg[0]:seg[1]], name) {
				eff = min(eff, seg[1])
			}
		}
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
// for what has no line. mode tells how the quoting of the text is followed,
// assign that a simple command that only assigns the name before the
// reference makes the reference need no value (shell code of a RUN).
type stageText struct {
	line   int
	text   string
	mode   quoteMode
	assign bool
}

func commandText(c dockerfile.Command) string {
	return c.Shell + " " + strings.Join(c.Exec, " ")
}

// maskLiterals replaces, in the value of a word, every $ that is not one of
// the references at refAt, so that it is not read as a reference. refs is nil
// when the parser gave no information: every $ is a reference then.
func maskLiterals(val string, refs []int, known bool) string {
	if !known || !strings.Contains(val, "$") {
		return val
	}
	b := []byte(val)
	for i := range b {
		if b[i] == '$' && !slices.Contains(refs, i) {
			b[i] = 1
		}
	}
	return string(b)
}

// stageTexts are the instructions of a stage that expand a variable when the
// image is built: RUN, COPY and ADD (the words, the options and the line of an
// instruction with a heredoc), ENV, the defaults of ARG, WORKDIR, USER,
// LABEL, EXPOSE, VOLUME, STOPSIGNAL and the heredocs. CMD, ENTRYPOINT and
// HEALTHCHECK are not here: docker does not expand an ARG in them, the shell
// of the container reads the environment when it runs. skipArg is the index
// of the ARG whose own text is left out.
func stageTexts(st *dockerfile.Stage, skipArg int) []stageText {
	var out []stageText
	for _, r := range st.Runs {
		out = append(out, stageText{r.Line, commandText(r.Command), shellMode, true})
	}
	for ci, c := range st.Copies {
		var refs [][]int
		known := ci < len(st.CopyRefs)
		if known {
			refs = st.CopyRefs[ci]
		}
		word := func(i int, val string) string {
			var at []int
			if i < len(refs) {
				at = refs[i]
			}
			return maskLiterals(val, at, known && i < len(refs))
		}
		var parts []string
		for i, src := range c.Sources {
			parts = append(parts, word(i, src))
		}
		// --from, --chown and --chmod are read once, in the Read of the options
		parts = append(parts, word(len(c.Sources), c.Dest))
		out = append(out, stageText{c.Line, strings.Join(parts, " "), noQuote, false})
	}
	for i, e := range st.Env {
		line := 0
		if i < len(st.EnvLines) {
			line = st.EnvLines[i]
		}
		out = append(out, stageText{line, e.Raw, shellMode, false})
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
		out = append(out, stageText{line, a.RawDefault, shellMode, false})
	}
	for _, r := range st.Reads {
		switch r.Verb {
		case "RUN heredoc":
			switch {
			case r.Script:
				// the body is the script that the shell of the RUN runs
				out = append(out, stageText{r.Line, r.Text, shellMode, true})
			case !r.Quoted:
				// the body is data for another command, and the shell of the
				// RUN line expands it
				out = append(out, stageText{r.Line, r.Text, escapeOnly, false})
			}
		case "COPY heredoc", "ADD heredoc":
			// a quoted delimiter is not expanded by BuildKit; the content
			// of the file is text, not shell code
			if !r.Quoted {
				out = append(out, stageText{r.Line, r.Text, escapeOnly, false})
			}
		default:
			out = append(out, stageText{r.Line, r.Text, shellMode, r.Verb == "RUN" || r.Verb == "RUN options"})
		}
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
		if needsValue(t.text, name, t.mode, t.assign) {
			return true
		}
	}
	return false
}

// argIsRead tells whether the ARG at index i of the stage is read in a way
// that needs a value: after its declaration, before an ENV of the same name
// replaces it (an ENV of the name before it, in the stage or in a stage it
// builds on, wins too) and before a later ARG of the same name gives it a
// default, or in a built stage that builds on this one, up to its own ARG or
// ENV of the name (BuildKit passes the ARGs on). A reference with a default written in
// it, or no reference, does not need one.
func argIsRead(f *dockerfile.File, built []*dockerfile.Stage, st *dockerfile.Stage, i int) bool {
	if i >= len(st.ArgLines) {
		return true
	}
	name, from := st.Args[i].Name, st.ArgLines[i]
	// an ENV of the name before an ARG without a value stays (observed by
	// .github/workflows/docker-arg.yml), and an ENV after it replaces it
	if _, _, ok := envValue(f, st, from, name); ok {
		return false
	}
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
			if d == s || f.BaseStage(d) != s {
				continue
			}
			// the stage sees the inherited value up to its own ARG or ENV of the name
			own := math.MaxInt
			for k, a := range d.Args {
				if a.Name == name && k < len(d.ArgLines) {
					own = min(own, d.ArgLines[k])
				}
			}
			dto := shadowLine(d, name, 0)
			if readsIn(d, name, 0, min(own, dto), -1) || own == math.MaxInt && dto == math.MaxInt && below(d) {
				return true
			}
		}
		return false
	}
	return below(st)
}
