package jvmswap

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// envName is what the name of a variable may be: the names of the shell, plus
// the dot and the dash that some images use. A name with anything else (a line
// break, a vertical tab, which the Dockerfile parser takes as a blank, a quote)
// could write instructions of its own in the Dockerfile.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// ValidEnvName reports whether a variable name may be written in an ENV line.
func ValidEnvName(name string) bool { return envName.MatchString(name) }

// CheckEnvValue refuses a value with a control character or a unicode space
// other than the plain space (a tab, a line break, a vertical tab, a form feed,
// the next-line and no-break spaces): it is written between double quotes in an
// ENV line, and the parser of the Dockerfile must not see a blank or a line end
// in it.
func CheckEnvValue(v string) error {
	for _, r := range v {
		if r == ' ' {
			continue
		}
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return fmt.Errorf("the value has the character %U (a control character or a space other than the plain space)", r)
		}
	}
	return nil
}

// EnvVar is one ENV line of the derived image. Raw is the text between the
// double quotes, already escaped.
type EnvVar struct {
	Name string
	Raw  string
}

// escape makes a value safe between the double quotes of an ENV line: the
// backslash, the double quote and the dollar sign are escaped, so that docker
// does not expand anything of the original.
func escape(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`)
	return r.Replace(v)
}

// stdPath are the entries of PATH that the base has by itself.
var stdPath = []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"}

// EnvResult is what EnvPlan decided.
type EnvResult struct {
	Keep    []EnvVar
	Dropped []string
	// Refused names the variables that cannot be written in an ENV line, each
	// with the reason; they are not in the derived image.
	Refused []string
	// Changed names the variables that were kept in part.
	Changed []string
	// PathFront are the entries of PATH that the derived image puts in front of the PATH of the base.
	PathFront []string
}

// EnvPlan splits the environment of the original into the lines the derived
// image gets and the names it leaves out:
//   - JAVA_HOME and JAVA_VERSION are left out: the base sets them.
//   - PATH is left out when it holds only the java directory and the system
//     directories; the entries that are neither are put in front of the PATH of
//     the base.
//   - LD_LIBRARY_PATH is left out when it holds only directories of the old
//     JAVA_HOME and system directories (those of Alpine); the other entries are
//     kept.
//   - the other variables, JAVA_OPTS among them, are kept as they are.
//   - a variable whose name is not a plain name, or whose value has a control
//     character or a unicode space other than the plain space, is refused: it
//     is left out and named in Refused.
//
// env holds NAME=value entries of an original whose JAVA_HOME is javaHome.
func EnvPlan(env []string, javaHome string) (EnvResult, error) {
	var r EnvResult
	for _, e := range env {
		name, v, ok := strings.Cut(e, "=")
		if !ok || name == "" {
			continue
		}
		if !ValidEnvName(name) {
			r.Refused = append(r.Refused, fmt.Sprintf("%q (the name has a character that cannot be written in an ENV line)", name))
			continue
		}
		if err := CheckEnvValue(v); err != nil {
			r.Refused = append(r.Refused, fmt.Sprintf("%s (%v)", name, err))
			continue
		}
		switch name {
		case "JAVA_HOME", "JAVA_VERSION":
			r.Dropped = append(r.Dropped, name)
		case "PATH":
			var extra []string
			for _, p := range strings.Split(v, ":") {
				if p == "" || isStd(p) || (javaHome != "" && under(p, javaHome)) {
					continue
				}
				extra = append(extra, p)
			}
			if len(extra) == 0 {
				r.Dropped = append(r.Dropped, name)
				continue
			}
			r.PathFront = extra
			r.Keep = append(r.Keep, EnvVar{Name: name, Raw: escape(strings.Join(extra, ":")) + ":${PATH}"})
			r.Changed = append(r.Changed, "PATH (entries "+strings.Join(extra, ":")+" put in front of the PATH of the base)")
		case "LD_LIBRARY_PATH":
			var keep []string
			for _, p := range strings.Split(v, ":") {
				if p == "" || (javaHome != "" && under(p, javaHome)) || isSystemLib(p) {
					continue
				}
				keep = append(keep, p)
			}
			if len(keep) == 0 {
				r.Dropped = append(r.Dropped, name)
				continue
			}
			r.Keep = append(r.Keep, EnvVar{Name: name, Raw: escape(strings.Join(keep, ":"))})
			r.Changed = append(r.Changed, "LD_LIBRARY_PATH (kept "+strings.Join(keep, ":")+")")
		default:
			r.Keep = append(r.Keep, EnvVar{Name: name, Raw: escape(v)})
		}
	}
	return r, nil
}

func isStd(p string) bool {
	for _, s := range stdPath {
		if p == s {
			return true
		}
	}
	return false
}

func isSystemLib(p string) bool {
	for _, d := range []string{"/usr", "/lib", "/lib32", "/lib64"} {
		if under(p, d) {
			return true
		}
	}
	return false
}
