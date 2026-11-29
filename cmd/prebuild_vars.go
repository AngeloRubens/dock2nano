package cmd

import (
	"slices"
	"strconv"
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

// stageValue is what the Dockerfile says a name is worth at a line of a
// stage. An ENV set before the line wins over an ARG of the same name, and
// the ENV of the stage it builds on is inherited. An ARG counts when it is
// declared in the stage before the line: its value is the one given by the
// user, else the last default of the stage, else the default of the ARG of
// the same name before the first FROM. A value that holds a $ is not known.
// fromArg tells that the value is the one of an ARG.
func stageValue(in prebuildInput, st *dockerfile.Stage, line int, name string) (val string, fromArg, ok bool) {
	if v, found := envValue(in.File, st, line, name); found {
		return v, false, !strings.Contains(v, "$")
	}
	declared := false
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
		return "", false, false
	}
	var v string
	switch g, given := in.Args[name]; {
	case given:
		v = g
	case def != nil:
		v = *def
	default:
		found := false
		for _, a := range in.File.Args {
			if a.Name == name && a.HasDefault {
				v, found = a.Default, true
			}
		}
		if !found {
			return "", true, false
		}
	}
	return v, true, !strings.Contains(v, "$")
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
// of the Dockerfile. usedArgs are the names of the ARGs whose value was
// taken. It returns false when a name has no known value.
func expandSource(in prebuildInput, st *dockerfile.Stage, line int, src string) (out string, usedArgs []string, ok bool) {
	out, ok = expandWords(src, func(name string) (string, bool) {
		v, fromArg, known := stageValue(in, st, line, name)
		if known && fromArg && !slices.Contains(usedArgs, name) {
			usedArgs = append(usedArgs, name)
		}
		return v, known
	}, 0)
	return out, usedArgs, ok
}

// refKinds tells how text refers to the variable name: plain is a reference
// that needs a value ($V, ${V}, ${V:?x} and any other form), def is one that
// carries a default or an alternative (${V:-x}, ${V-x}, ${V:+x}, ${V+x}).
func refKinds(text, name string) (plain, def bool) {
	for i := 0; i < len(text); i++ {
		if text[i] != '$' {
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
		switch {
		case !brace:
			plain = true
		case strings.HasPrefix(rest, ":-"), strings.HasPrefix(rest, "-"), strings.HasPrefix(rest, ":+"), strings.HasPrefix(rest, "+"):
			def = true
		default:
			plain = true
		}
	}
	return plain, def
}

// stageText is the text of an instruction of a stage and its line; line 0 is
// for what the parser does not give a line to.
type stageText struct {
	line int
	text string
}

func commandText(c dockerfile.Command) string {
	return c.Shell + " " + strings.Join(c.Exec, " ")
}

// stageTexts are the instructions of a stage that can read a variable, except
// the ones that declare ENV and ARG, which are given by skipArg and the Env.
func stageTexts(st *dockerfile.Stage, skipArg int) []stageText {
	var out []stageText
	add := func(line int, parts ...string) { out = append(out, stageText{line, strings.Join(parts, " ")}) }
	for _, r := range st.Runs {
		add(r.Line, commandText(r.Command))
	}
	for _, c := range st.Copies {
		add(c.Line, strings.Join(c.Sources, " "), c.Dest, c.From, c.Chown, c.Chmod)
	}
	for i, e := range st.Env {
		line := 0
		if i < len(st.EnvLines) {
			line = st.EnvLines[i]
		}
		add(line, e.Value, e.Raw)
	}
	for i, a := range st.Args {
		if i == skipArg {
			continue
		}
		line := 0
		if i < len(st.ArgLines) {
			line = st.ArgLines[i]
		}
		add(line, a.Default, a.RawDefault)
	}
	for _, l := range st.Labels {
		add(0, l.Value, l.Raw)
	}
	add(0, st.WorkDir, st.User, st.StopSignal, strings.Join(st.Expose, " "), strings.Join(st.Volumes, " "))
	add(st.CmdLine, commandText(st.Cmd))
	add(st.EntrypointLine, commandText(st.Entrypoint))
	if h := st.Healthcheck; h != nil {
		add(st.HealthcheckLine, commandText(h.Test), strings.Join(h.Options, " "))
	}
	return out
}

// argIsRead tells whether the ARG at index i of the stage is read, after its
// declaration and before an ENV of the same name replaces it, in a way that
// needs a value. A reference with a default written in it, or no reference,
// does not need one, and neither does an instruction that has both a plain
// reference and one with a default. A heredoc is not read by the parser, so one after the
// declaration counts as a reference.
func argIsRead(st *dockerfile.Stage, i int) bool {
	if i >= 0 {
		return true
	}
	if i >= len(st.ArgLines) {
		return true
	}
	name, from := st.Args[i].Name, st.ArgLines[i]
	to := int(^uint(0) >> 1)
	for k, e := range st.Env {
		if e.Name == name && k < len(st.EnvLines) && st.EnvLines[k] > from && st.EnvLines[k] < to {
			to = st.EnvLines[k]
		}
	}
	for _, u := range st.Unknown {
		if !strings.Contains(u, "heredoc") {
			continue
		}
		var n int
		if rest, ok := strings.CutPrefix(u, "line "); ok {
			n, _ = strconv.Atoi(strings.SplitN(rest, ":", 2)[0])
		}
		if n > from && n <= to {
			return true
		}
	}
	for _, t := range stageTexts(st, i) {
		if t.line != 0 && (t.line <= from || t.line > to) {
			continue
		}
		// an instruction that gives the name its own default (U=${U:-x};
		// echo $U) does not need the value of the ARG
		if plain, def := refKinds(t.text, name); plain && !def {
			return true
		}
	}
	return false
}
