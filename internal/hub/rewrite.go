package hub

import (
	"fmt"
	"slices"
	"strings"
)

// Rewrite is the rule of a start mode that rewrites the observed command line (start_command:
// rewrite) so that the program runs in one process. It is the one mechanism for the programs whose
// single-process form is a change of options: an option dropped (haproxy -W), renamed (uwsgi --http
// becomes --http-socket), or set to a value (uwsgi --processes 1). Every option of the observed
// command line must be named by the rule; one that is not makes the result withheld, so that no
// option that may hold a secret, or whose meaning is not known, is carried by guess.
type Rewrite struct {
	// Prefix are words written before the program ("env", "NAME=value" words that the start script
	// of the image would have set: apache2-foreground sets the APACHE_* variables). Plain words.
	Prefix []string `yaml:"prefix"`
	// PrefixFile is a shell file of the image (/etc/apache2/envvars) that sets the variables of the
	// prefix words NAME=value (export NAME=value, or : ${NAME:=value}). A variable found there as a
	// plain value takes it; the value of the table is used for the others and when the file cannot
	// be read, and the report says which.
	PrefixFile string `yaml:"prefix_file"`
	// WhenAny are options which, when observed, show that the program starts several processes
	// even if the observation saw no child process (haproxy -W: the worker is exec'd).
	WhenAny []string `yaml:"when_any"`
	// Drop are options without a value that are left out.
	Drop []string `yaml:"drop"`
	// DropValues are options with a value that are left out together with the value.
	DropValues []string `yaml:"drop_values"`
	// Rename maps an option with a value to another option; the value is kept.
	Rename map[string]string `yaml:"rename"`
	// Keep are options without a value that are carried as they are.
	Keep []string `yaml:"keep"`
	// KeepValues are options with a value that are carried as they are.
	KeepValues []string `yaml:"keep_values"`
	// KeepPositional carries the words that do not start with - (the application, the rackup file)
	// as they are. Without it such a word withholds the command.
	KeepPositional bool `yaml:"keep_positional"`
	// Subcommand, with KeepPositional, is the word that the first positional word must be (celery:
	// worker): the row was measured for that subcommand only, and another one (celery multi, which
	// detaches by fork) is withheld with its name.
	Subcommand string `yaml:"subcommand"`
	// EnvPrefix is the prefix of the environment variables the program reads as options (celery:
	// CELERY_WORKER_, which click reads as auto_envvar_prefix; CELERY_WORKER_BEAT=1 is -B). A
	// variable with that prefix that has a value, and is not in EnvIgnore, withholds the command
	// (its name is told, never its value).
	EnvPrefix string `yaml:"env_prefix"`
	// EnvIgnore are the variables of EnvPrefix that the rule overrides or that change nothing
	// that matters (the pool and the concurrency are set by the rule).
	EnvIgnore []string `yaml:"env_ignore"`
	// Notes maps a carried option to a sentence for the report, written when the observed command
	// line has the option (puma -C: the file is carried and not read).
	Notes map[string]string `yaml:"notes"`
	// Set are options without a value that the command always has (written after the program
	// name, once).
	Set []string `yaml:"set"`
	// SetValues are options with a value that the command always has, with that value: an
	// observed one is dropped, and the option is written at the end.
	SetValues []Setting `yaml:"set_values"`
}

func (r *Rewrite) check(name string) error {
	if len(r.Drop)+len(r.DropValues)+len(r.Rename)+len(r.Set)+len(r.SetValues)+len(r.Prefix) == 0 {
		return fmt.Errorf("%s: start_rewrite changes nothing", name)
	}
	if r.Subcommand != "" && (!r.KeepPositional || !plainWord(r.Subcommand) || strings.HasPrefix(r.Subcommand, "-")) {
		return fmt.Errorf("%s: subcommand %q of start_rewrite must be a plain word that does not start with - and needs keep_positional", name, r.Subcommand)
	}
	if r.EnvPrefix == "" && len(r.EnvIgnore) > 0 {
		return fmt.Errorf("%s: env_ignore of start_rewrite needs env_prefix", name)
	}
	if r.EnvPrefix != "" && (!plainWord(r.EnvPrefix) || strings.Contains(r.EnvPrefix, "=")) {
		return fmt.Errorf("%s: env_prefix %q of start_rewrite must be a plain word without =", name, r.EnvPrefix)
	}
	for _, e := range r.EnvIgnore {
		if !strings.HasPrefix(e, r.EnvPrefix) || !plainWord(e) || strings.Contains(e, "=") {
			return fmt.Errorf("%s: env_ignore %q of start_rewrite must be a plain name that starts with env_prefix", name, e)
		}
	}
	for k, v := range r.Notes {
		if !strings.HasPrefix(k, "-") || !plainWord(k) || strings.Contains(k, "=") || !slices.Contains(slices.Concat(r.Keep, r.KeepValues), k) || strings.TrimSpace(v) == "" {
			return fmt.Errorf("%s: the note of %q in start_rewrite must be for an option of keep or keep_values and not empty", name, k)
		}
	}
	for _, w := range r.Prefix {
		if !plainWord(w) {
			return fmt.Errorf("%s: the prefix word %q of start_rewrite must be a plain word", name, w)
		}
	}
	if r.PrefixFile != "" && (!strings.HasPrefix(r.PrefixFile, "/") || strings.Contains(r.PrefixFile, "..") || !plainWord(r.PrefixFile) || len(r.Prefix) == 0) {
		return fmt.Errorf("%s: prefix_file %q must be an absolute path without .. and needs prefix", name, r.PrefixFile)
	}
	var words []string
	words = append(words, r.WhenAny...)
	words = append(words, r.Drop...)
	words = append(words, r.DropValues...)
	words = append(words, r.Keep...)
	words = append(words, r.KeepValues...)
	words = append(words, r.Set...)
	for k, v := range r.Rename {
		words = append(words, k, v)
	}
	for _, sv := range r.SetValues {
		words = append(words, sv.Name)
		if !plainWord(sv.Value) {
			return fmt.Errorf("%s: the value %q of start_rewrite must be a plain word", name, sv.Value)
		}
	}
	for _, w := range words {
		if !strings.HasPrefix(w, "-") || !plainWord(w) || strings.Contains(w, "=") {
			return fmt.Errorf("%s: the option %q of start_rewrite must be a plain word that starts with - and has no =", name, w)
		}
	}
	// an option is named by one list only: Apply takes the first list that has it, so a second
	// mention would be ignored without a word
	count := map[string]int{}
	handled := slices.Concat(r.Drop, r.DropValues, r.Keep, r.KeepValues, r.Set)
	for k := range r.Rename {
		handled = append(handled, k)
	}
	for _, sv := range r.SetValues {
		handled = append(handled, sv.Name)
	}
	for _, w := range handled {
		count[w]++
		if count[w] == 2 {
			return fmt.Errorf("%s: the option %q is named twice in start_rewrite (drop, drop_values, rename, keep, keep_values, set and set_values name an option once)", name, w)
		}
	}
	for k, v := range r.Rename {
		if slices.Contains(r.Drop, v) || slices.Contains(r.DropValues, v) || slices.Contains(r.Set, v) || slices.ContainsFunc(r.SetValues, func(sv Setting) bool { return sv.Name == v }) {
			return fmt.Errorf("%s: %q is renamed to %q, which the rule drops or sets", name, k, v)
		}
	}
	return nil
}

// Shows reports whether args hold an option of WhenAny.
func (r *Rewrite) Shows(args []string) bool {
	for _, a := range args {
		n, _, _ := strings.Cut(a, "=")
		if slices.Contains(r.WhenAny, n) {
			return true
		}
	}
	return false
}

// Apply rewrites the arguments of the observed command line (without the program). ok is false when
// an option is not named by the rule: nothing is then carried.
func (r *Rewrite) Apply(args []string) (out []string, ok bool) {
	out, _, ok = r.ApplyUnknown(args)
	return out, ok
}

// ApplyUnknown is Apply that also names the first option that made it fail (its name, never its
// value): one the rule does not know, or one of the rule that is the last word and has no value;
// a word that is not an option is named as such.
func (r *Rewrite) ApplyUnknown(args []string) (out []string, unknown string, ok bool) {
	set := map[string]bool{}
	for _, sv := range r.SetValues {
		set[sv.Name] = true
	}
	var kept []string
	positional := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, hasValue := a, "", false
		if strings.HasPrefix(a, "--") {
			name, value, hasValue = strings.Cut(a, "=")
		}
		takeValue := func() (string, bool) {
			if hasValue {
				return value, true
			}
			if i+1 >= len(args) {
				return "", false
			}
			i++
			return args[i], true
		}
		switch {
		case slices.Contains(r.Drop, name) && !hasValue:
		case slices.Contains(r.DropValues, name) || set[name]:
			if _, found := takeValue(); !found {
				return nil, name, false
			}
		case r.Rename[name] != "":
			v, found := takeValue()
			if !found {
				return nil, name, false
			}
			kept = append(kept, r.Rename[name], v)
		case slices.Contains(r.Keep, name) && !hasValue:
			kept = append(kept, a)
		case slices.Contains(r.KeepValues, name):
			if hasValue {
				kept = append(kept, a)
				break
			}
			v, found := takeValue()
			if !found {
				return nil, name, false
			}
			kept = append(kept, a, v)
		case slices.Contains(r.Set, name) && !hasValue:
		case r.KeepPositional && !strings.HasPrefix(a, "-"):
			if r.Subcommand != "" && !positional && a != r.Subcommand {
				// the word may be a secret (celery -A tasks tok-...): never told
				return nil, "a subcommand other than " + r.Subcommand, false
			}
			positional = true
			kept = append(kept, a)
		default:
			switch {
			case !strings.HasPrefix(a, "-"):
				name = "an argument that is not an option"
			case len(a) > 2 && !strings.HasPrefix(a, "--"):
				// -pVALUE: the value may be a secret
				name = a[:2] + "..."
			}
			return nil, name, false
		}
	}
	if r.Subcommand != "" && !positional {
		return nil, "no subcommand, and the row is for " + r.Subcommand, false
	}
	for _, f := range r.Set {
		out = append(out, f)
	}
	out = append(out, kept...)
	for _, sv := range r.SetValues {
		out = append(out, sv.Name, sv.Value)
	}
	return out, "", true
}

// NotesFor gives the notes of the options of args, in the order of args, each once.
func (r *Rewrite) NotesFor(args []string) []string {
	var out []string
	for _, a := range args {
		n, _, _ := strings.Cut(a, "=")
		if note, ok := r.Notes[n]; ok && !slices.Contains(out, note) {
			out = append(out, note)
		}
	}
	return out
}

// UnknownEnv names the first variable of env (NAME=VALUE entries) that has EnvPrefix, is not in
// EnvIgnore and has a value that is not empty (the first value when it is given twice), or "".
func (r *Rewrite) UnknownEnv(env []string) string {
	if r.EnvPrefix == "" {
		return ""
	}
	seen := map[string]bool{}
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !strings.HasPrefix(k, r.EnvPrefix) || seen[k] {
			continue
		}
		seen[k] = true
		if v != "" && !slices.Contains(r.EnvIgnore, k) {
			return k
		}
	}
	return ""
}

// Describe says in words what the rule changes, for the report.
func (r *Rewrite) Describe() string {
	var parts []string
	if len(r.Prefix) > 0 {
		parts = append(parts, "written before the program: "+strings.Join(r.Prefix, " "))
	}
	if len(r.Drop)+len(r.DropValues) > 0 {
		parts = append(parts, "dropped: "+strings.Join(append(slices.Clone(r.Drop), r.DropValues...), " "))
	}
	if len(r.Rename) > 0 {
		var ps []string
		for k, v := range r.Rename {
			ps = append(ps, k+" becomes "+v)
		}
		slices.Sort(ps)
		parts = append(parts, strings.Join(ps, ", "))
	}
	if len(r.Set) > 0 {
		parts = append(parts, "added: "+strings.Join(r.Set, " "))
	}
	for _, sv := range r.SetValues {
		parts = append(parts, "set: "+sv.Name+" "+sv.Value)
	}
	return strings.Join(parts, "; ")
}

// Words is the new command for an observed command line (the program as it was started first):
// the prefix, the program and the rewritten arguments. ok is false as for Apply.
func (r *Rewrite) Words(argv []string) (words []string, ok bool) {
	words, _, ok = r.WordsUnknown(argv)
	return words, ok
}

// WordsUnknown is Words that also names the first option the rule does not know, as ApplyUnknown.
func (r *Rewrite) WordsUnknown(argv []string) (words []string, unknown string, ok bool) {
	if len(argv) == 0 {
		return nil, "", false
	}
	out, unknown, ok := r.ApplyUnknown(argv[1:])
	if !ok {
		return nil, unknown, false
	}
	words = append(slices.Clone(r.Prefix), argv[0])
	return append(words, out...), "", true
}

// PrefixFrom is the prefix of the rule with the values of the variables read from PrefixFile of the
// image through read (nil: no image), and a sentence for the report that says where the values
// came from: "" when the rule has no PrefixFile.
func (r *Rewrite) PrefixFrom(read func(path string) ([]byte, bool)) (prefix []string, from string) {
	if r.PrefixFile == "" {
		return r.Prefix, ""
	}
	var data []byte
	ok := false
	if read != nil {
		data, ok = read(r.PrefixFile)
	}
	if !ok {
		return r.Prefix, "the values of the environment are those of the table (the Debian images), assumed: " + r.PrefixFile + " could not be read from the observed container"
	}
	prefix = slices.Clone(r.Prefix)
	vars, total := 0, 0
	for i, w := range prefix {
		n, _, found := strings.Cut(w, "=")
		if !found {
			continue
		}
		total++
		if v, ok := shellVariable(string(data), n); ok {
			prefix[i] = n + "=" + v
			vars++
		}
	}
	if vars == total {
		return prefix, fmt.Sprintf("the %d values of the environment were read from %s of the image", total, r.PrefixFile)
	}
	return prefix, fmt.Sprintf("%d of %d values of the environment were read from %s of the image; the others are those of the table (the Debian images), assumed", vars, total, r.PrefixFile)
}

// shellVariable finds the plain value of NAME in a shell file written as export NAME=value or
// : ${NAME:=value}; $SUFFIX (empty for the default instance of apache2) is left out. Any value
// with another $, a quote inside, or a space is not read.
func shellVariable(src, name string) (string, bool) {
	value, found := "", false
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		var v string
		switch {
		case strings.HasPrefix(line, "export "+name+"="):
			v = strings.TrimPrefix(line, "export "+name+"=")
		case strings.HasPrefix(line, ": ${"+name+":="):
			v, _, _ = strings.Cut(strings.TrimPrefix(line, ": ${"+name+":="), "}")
		case strings.HasPrefix(line, ": \"${"+name+":="):
			v, _, _ = strings.Cut(strings.TrimPrefix(line, ": \"${"+name+":="), "}")
		default:
			continue
		}
		v = strings.ReplaceAll(strings.ReplaceAll(v, "${SUFFIX}", ""), "$SUFFIX", "")
		if n := len(v); n >= 2 && (v[0] == '"' || v[0] == '\'') && v[n-1] == v[0] {
			v = v[1 : n-1]
		}
		if !plainWord(v) || strings.ContainsAny(v, "$`=") {
			value, found = "", false
			continue
		}
		value, found = v, true
	}
	return value, found
}
