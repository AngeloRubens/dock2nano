package jvmswap

import (
	"errors"
	"strings"
)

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
	// Changed names the variables that were kept in part.
	Changed []string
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
//
// env holds NAME=value entries of an original whose JAVA_HOME is javaHome.
func EnvPlan(env []string, javaHome string) (EnvResult, error) {
	var r EnvResult
	for _, e := range env {
		name, v, ok := strings.Cut(e, "=")
		if !ok || name == "" {
			continue
		}
		if strings.ContainsAny(v, "\n\r\x00") {
			return r, errors.New("the value of " + name + " has a line break")
		}
		if strings.ContainsAny(name, " \t\"=$\\") {
			return r, errors.New("the name " + name + " cannot be written in an ENV line")
		}
		switch name {
		case "JAVA_HOME", "JAVA_VERSION":
			r.Keep = append(r.Keep, EnvVar{Name: name, Raw: escape(v)})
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
