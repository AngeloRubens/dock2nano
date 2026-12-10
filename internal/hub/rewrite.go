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
	for _, w := range r.Prefix {
		if !plainWord(w) {
			return fmt.Errorf("%s: the prefix word %q of start_rewrite must be a plain word", name, w)
		}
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
	set := map[string]bool{}
	for _, sv := range r.SetValues {
		set[sv.Name] = true
	}
	var kept []string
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
				return nil, false
			}
		case r.Rename[name] != "":
			v, found := takeValue()
			if !found {
				return nil, false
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
				return nil, false
			}
			kept = append(kept, a, v)
		case slices.Contains(r.Set, name) && !hasValue:
		case r.KeepPositional && !strings.HasPrefix(a, "-"):
			kept = append(kept, a)
		default:
			return nil, false
		}
	}
	for _, f := range r.Set {
		out = append(out, f)
	}
	out = append(out, kept...)
	for _, sv := range r.SetValues {
		out = append(out, sv.Name, sv.Value)
	}
	return out, true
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
	if len(argv) == 0 {
		return nil, false
	}
	out, ok := r.Apply(argv[1:])
	if !ok {
		return nil, false
	}
	words = append(slices.Clone(r.Prefix), argv[0])
	return append(words, out...), true
}
