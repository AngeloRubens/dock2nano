package twin

import (
	"fmt"
	"regexp"
	"sort"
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

// baseIndex gives the index of the earlier stage that stage i builds on, when
// base (the FROM of stage i, with the ARG values put in) is the name of that
// stage, or -1 when it is an image.
func baseIndex(stages []*dockerfile.Stage, i int, base string) int {
	for j := 0; j < i; j++ {
		if stages[j].Name != "" && strings.EqualFold(stages[j].Name, base) {
			return j
		}
	}
	return -1
}

// copiedFrom reports whether a COPY --from of some stage names the stage.
func copiedFrom(stages []*dockerfile.Stage, name string) bool {
	for _, s := range stages {
		for _, c := range s.Copies {
			if strings.EqualFold(c.From, name) {
				return true
			}
		}
	}
	return false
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
	// Kind says what the line is: "" for a FROM, "COPY --from" for a note
	// about a COPY that names an image outside the file.
	Kind string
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
	return PlanWithArgs(f, last, resolve, nil)
}

// PlanWithArgs is Plan with the build arguments of the build (those of the
// compose file and of --build-arg): they override the defaults of the ARG
// lines before the first FROM, as docker does for an ARG that the file declares.
func PlanWithArgs(f *dockerfile.File, last int, resolve Resolve, build map[string]string) ([]Decision, error) {
	vals := argValues(f, build)
	n := len(f.Stages)
	if last >= 0 && last+1 < n {
		n = last + 1
	}
	stages := f.Stages[:n]
	index := map[*dockerfile.Stage]int{}
	for i, s := range f.Stages {
		index[s] = i
	}
	// root[i] is the stage whose base is an image, which stage i starts from.
	// A FROM that names an earlier stage through an ARG (FROM ${BASE}, with
	// BASE=alias) inherits from it as well: the name is expanded first.
	root := make([]int, n)
	for i, s := range stages {
		root[i] = i
		if j := baseIndex(f.Stages, i, vals.expand(s.Base)); j >= 0 {
			root[i] = root[j]
		}
	}
	// bases are the images written in FROM with the ARG defaults put in
	bases := make([]string, n)
	for i, s := range stages {
		bases[i] = vals.expand(s.Base)
	}
	decide := map[int]*Decision{}
	for i, s := range stages {
		if root[i] != i {
			continue
		}
		if strings.Contains(s.Base, "$") {
			switch name := vals.alpineArg(s.Base); {
			case strings.Contains(strings.ToLower(s.Base), "alpine"):
				decide[i] = &Decision{Line: s.Line, Base: s.Base, Note: "alpine stage kept: the base image " + s.Base + " has a variable in its tag and Alpine in its text; no glibc twin is decided for it"}
			case name != "":
				decide[i] = &Decision{Line: s.Line, Base: s.Base, Note: "alpine stage kept: the base image " + s.Base + " is a variable, and its ARG " + name + " has Alpine in its default"}
			}
			continue
		}
		cands, ok := Candidates(s.Base)
		if !ok {
			if HasDigest(s.Base) && IsAlpine(s.Base) {
				decide[i] = &Decision{Line: s.Line, Base: s.Base, Note: "alpine stage kept: " + s.Base + " is pinned by a digest, which names that exact image, so it has no glibc twin"}
			}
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
	// a FROM with a variable that cannot be expanded may name an earlier
	// stage: the alias stages that were to be swapped are kept, and it is said
	for i, s := range stages {
		if root[i] != i || decide[i] != nil || !strings.Contains(bases[i], "$") {
			continue
		}
		for j := 0; j < i; j++ {
			// a stage that other stages copy from is a builder, not a base
			if d := decide[j]; d != nil && d.Twin != "" && stages[j].Name != "" && root[j] == j && !copiedFrom(stages, stages[j].Name) {
				d.Twin = ""
				d.Note = fmt.Sprintf("alpine stage kept: stage %s may be the base of the FROM %s at line %d, whose variable cannot be expanded (give its ARG a default or a --build-arg), so the RUN lines of that stage cannot be checked", stages[j].Name, s.Base, s.Line)
			}
		}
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
	// a swapped stage that feeds a stage that stays Alpine, or FROM scratch,
	// is kept: its output is linked against glibc and would not run there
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
				if sr == root[i] {
					continue
				}
				// a source that stays Alpine (musl) copied into a stage that would be
				// swapped to glibc: the destination is kept too
				if dd := decide[root[i]]; dd != nil && dd.Twin != "" && keepsImage(bases, decide, sr) == "alpine" {
					dd.Twin = ""
					dd.Note = "alpine stage kept: it copies files from stage " + c.From + ", which stays Alpine (musl)"
					changed = true
					continue
				}
				if sd == nil || sd.Twin == "" {
					continue
				}
				switch keepsImage(bases, decide, root[i]) {
				case "alpine":
					sd.Twin = ""
					sd.Note = "alpine stage kept: its output is copied into a stage that stays Alpine"
					changed = true
				case "scratch":
					sd.Twin = ""
					sd.Note = "alpine stage kept: the builder was kept because its output is copied into a stage FROM scratch, which has no libc to link against"
					changed = true
				case "distroless":
					sd.Twin = ""
					sd.Note = "alpine stage kept: the builder was kept because its output is copied into a stage FROM gcr.io/distroless/static (exact prefixes), which has no libc to link against"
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
	// a COPY --from that names an image outside the file, into a stage that
	// is swapped: no decision is made for that image, and it is said
	for i, s := range stages {
		if d := decide[root[i]]; d == nil || d.Twin == "" {
			continue
		}
		for _, c := range s.Copies {
			if c.From == "" || f.Stage(c.From) != nil || !IsAlpine(c.From) {
				continue
			}
			out = append(out, Decision{Line: c.Line, Base: c.From, Kind: "COPY --from", Note: "alpine image named by COPY --from, copied into a stage that is swapped to glibc: no glibc twin is decided for it, and files linked against musl may not run there"})
		}
	}
	// a destination stage whose image is a variable that cannot be expanded: what it is is not
	// known, and a stage that was swapped may feed it
	for i, s := range stages {
		if root[i] != i || decide[i] != nil || !strings.Contains(bases[i], "$") {
			continue
		}
		for j, o := range stages {
			if root[j] != i {
				continue
			}
			feeder := ""
			for _, c := range o.Copies {
				if src := f.Stage(c.From); c.From != "" && src != nil && index[src] < n {
					if sd := decide[root[index[src]]]; sd != nil && sd.Twin != "" && root[index[src]] != i {
						feeder = c.From
					}
				}
			}
			if feeder != "" {
				out = append(out, Decision{Line: s.Line, Base: s.Base, Note: "the image " + s.Base + " " + vals.unexpandedWhy(s.Base) + ": stage " + feeder + " was swapped to glibc, and its output may go into an image with no libc"})
				break
			}
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Line < out[b].Line })
	return out, nil
}

// argRef matches $NAME, ${NAME} and the forms ${NAME:-w}, ${NAME-w}, ${NAME:+w}
// and ${NAME+w}.
var argRef = regexp.MustCompile(`\$\{(\w+)(?:(:?[-+])([^}]*))?\}|\$(\w+)`)

// argVals are the values the ARG lines before the first FROM give to a name:
// the default of the last declaration that has one, replaced by a build
// argument of the build. A name that is declared and has no value is unset.
type argVals struct {
	declared map[string]bool
	val      map[string]string
}

func argValues(f *dockerfile.File, build map[string]string) argVals {
	v := argVals{declared: map[string]bool{}, val: map[string]string{}}
	for _, a := range f.Args {
		v.declared[a.Name] = true
		if a.HasDefault {
			v.val[a.Name] = a.Default
		}
	}
	for k, x := range build {
		if v.declared[k] {
			v.val[k] = x
		}
	}
	return v
}

// builtinPlatformArgs are the arguments BuildKit gives a value in FROM without an ARG. The value
// depends on the platform of the build, so they are never expanded and never read as unset.
var builtinPlatformArgs = map[string]bool{
	"BUILDPLATFORM": true, "BUILDOS": true, "BUILDARCH": true, "BUILDVARIANT": true,
	"TARGETPLATFORM": true, "TARGETOS": true, "TARGETARCH": true, "TARGETVARIANT": true,
}

// usesBuiltin says that base names a platform argument that no ARG declares.
func (v argVals) usesBuiltin(base string) bool {
	for _, m := range argRef.FindAllStringSubmatch(base, -1) {
		if n := m[1] + m[4]; builtinPlatformArgs[n] && !v.declared[n] {
			return true
		}
	}
	return false
}

// expand puts the values of the ARG variables in an image name, with the forms
// of docker for a default (:-, -) and for an alternative (:+, +); the word of a
// form is expanded too. A variable that has no ARG is unset for those forms
// (docker semantics); a plain reference to a variable with no ARG, or to an
// ARG with no value, stays as written. A platform argument of BuildKit that no
// ARG declares keeps the whole reference as written, for every form.
func (v argVals) expand(base string) string {
	var sb strings.Builder
	for i := 0; i < len(base); {
		if base[i] != '$' || i+1 >= len(base) {
			sb.WriteByte(base[i])
			i++
			continue
		}
		start := i
		i++
		if base[i] != '{' {
			j := i
			for j < len(base) && isWord(base[j]) {
				j++
			}
			if j == i {
				sb.WriteByte('$')
				continue
			}
			sb.WriteString(v.one(base[start:j], base[i:j], "", ""))
			i = j
			continue
		}
		j := i + 1
		for j < len(base) && isWord(base[j]) {
			j++
		}
		name := base[i+1 : j]
		if name == "" || j >= len(base) {
			sb.WriteString(base[start:])
			break
		}
		if base[j] == '}' {
			sb.WriteString(v.one(base[start:j+1], name, "", ""))
			i = j + 1
			continue
		}
		op := ""
		for _, o := range []string{":-", ":+", "-", "+"} {
			if strings.HasPrefix(base[j:], o) {
				op = o
				break
			}
		}
		if op == "" {
			sb.WriteString(base[start : j+1])
			i = j + 1
			continue
		}
		k, depth := j+len(op), 1
		for k < len(base) && depth > 0 {
			switch base[k] {
			case '{':
				depth++
			case '}':
				depth--
			}
			k++
		}
		if depth > 0 {
			sb.WriteString(base[start:])
			break
		}
		sb.WriteString(v.one(base[start:k], name, op, base[j+len(op):k-1]))
		i = k
	}
	return sb.String()
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// one expands a single reference m of the variable name with the operator op and its word.
func (v argVals) one(m, name, op, word string) string {
	if !v.declared[name] && (op == "" || builtinPlatformArgs[name]) {
		return m
	}
	// docker: a variable that no ARG declares is unset, for the forms with a word too
	val, set := v.val[name]
	if !v.declared[name] {
		val, set = "", false
	}
	switch op {
	case "":
		if !set {
			return m
		}
		return val
	case ":-":
		if set && val != "" {
			return val
		}
		return v.expand(word)
	case "-":
		if set {
			return val
		}
		return v.expand(word)
	case ":+":
		if set && val != "" {
			return v.expand(word)
		}
		return ""
	default: // "+"
		if set {
			return v.expand(word)
		}
		return ""
	}
}

// unexpandedWhy says why a FROM image with a variable was kept as written.
func (v argVals) unexpandedWhy(base string) string {
	if v.usesBuiltin(base) {
		return "names a platform argument of BuildKit (TARGETARCH and the like) whose value depends on the platform of the build, so it was not expanded (no ARG is needed for it)"
	}
	return "is a variable that could not be expanded (give it an ARG default or a build argument)"
}

// alpineArg gives the name of the first ARG that base uses and whose value has
// Alpine in it, or "".
func (v argVals) alpineArg(base string) string {
	for _, m := range argRef.FindAllStringSubmatch(base, -1) {
		name := m[1] + m[4]
		if strings.Contains(strings.ToLower(v.val[name]), "alpine") {
			return name
		}
	}
	return ""
}

// keepsImage says what the stage r, whose base is an image, is: "alpine" when
// it is Alpine and is not swapped (its decision has no twin, or it starts from
// the image alpine itself, which has no decision); "scratch" when it starts
// FROM scratch; "distroless" when it starts from gcr.io/distroless/static (the
// exact prefix, an image with no libc); "" otherwise. bases are the images with
// the ARG defaults put in, read without their digest.
func keepsImage(bases []string, decide map[int]*Decision, r int) string {
	if d := decide[r]; d != nil {
		if d.Twin == "" {
			return "alpine"
		}
		return ""
	}
	b := withoutDigest(bases[r])
	switch {
	case IsAlpineOS(b):
		return "alpine"
	case strings.EqualFold(b, "scratch"):
		return "scratch"
	case strings.HasPrefix(strings.ToLower(b), "gcr.io/distroless/static"):
		return "distroless"
	}
	return ""
}

// fromImage finds the image of the FROM that starts at line index at: the
// line, and the start and end of the image in it. The FROM may continue on
// the next lines with a backslash; a comment line inside it is skipped.
func fromImage(lines []string, at int) (line, start, end int, ok bool) {
	seenFrom := false
	for k := at; k < len(lines); k++ {
		l := lines[k]
		if k > at && strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		body := strings.TrimRight(l, " \t\r")
		cont := strings.HasSuffix(body, "\\")
		if cont {
			body = body[:len(body)-1]
		}
		for _, m := range word.FindAllStringIndex(body, -1) {
			tok := body[m[0]:m[1]]
			switch {
			case !seenFrom:
				if !strings.EqualFold(tok, "FROM") {
					return 0, 0, 0, false
				}
				seenFrom = true
			case strings.HasPrefix(tok, "--"):
			default:
				return k, m[0], m[1], true
			}
		}
		if !cont {
			return 0, 0, 0, false
		}
	}
	return 0, 0, 0, false
}

var word = regexp.MustCompile(`\S+`)

// Rewrite returns a copy of the Dockerfile text with the base image of each
// decision that has a twin replaced. Only the image after FROM changes; a FROM
// continued on the next lines with a backslash is followed. It fails when a
// FROM line is not as the parser saw it, so that a wrong line is never
// written.
func Rewrite(src string, ds []Decision) (string, error) {
	lines := strings.Split(src, "\n")
	for _, d := range ds {
		if d.Twin == "" {
			continue
		}
		if d.Line < 1 || d.Line > len(lines) {
			return "", fmt.Errorf("line %d is not in the Dockerfile", d.Line)
		}
		k, a, b, ok := fromImage(lines, d.Line-1)
		if !ok || strings.Trim(lines[k][a:b], `"'`) != d.Base {
			return "", fmt.Errorf("line %d is not a FROM of %s", d.Line, d.Base)
		}
		lines[k] = lines[k][:a] + d.Twin + lines[k][b:]
	}
	return strings.Join(lines, "\n"), nil
}
