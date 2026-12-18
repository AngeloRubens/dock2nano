// Package jvmswap holds the rules of the second strategy for a Java image on
// Alpine (musl) that has no glibc twin: the JVM of the image is replaced by the
// glibc Eclipse Temurin JVM of the same major version, and the files of the
// application are copied onto it. The package is pure: it works on text and on
// bytes and never calls docker. The caller reads the image and builds.
package jvmswap

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// BaseRepo is the repository of the glibc JVM that takes the place of the
// JVM of the image.
const BaseRepo = "eclipse-temurin"

// JavaHomeOfBase is the JAVA_HOME of the images of BaseRepo.
const JavaHomeOfBase = "/opt/java/openjdk"

// versionPrefix is what a JAVA_VERSION may have before the number.
var versionPrefix = regexp.MustCompile(`^(?:jdk-|jre-|jdk|jre|java-|java)`)

var oldStyle = regexp.MustCompile(`^1\.([0-9]+)(?:[._-]|$)`)
var leading = regexp.MustCompile(`^([0-9]+)`)

// Major reads the major version of Java from a JAVA_VERSION or a line of the
// release file: jdk-21.0.13.1+2 (21), 17.0.2 (17), 1.8.0_402 (8), jdk8u402-b06
// (8), 11.0.x (11). ok is false when no version below 100 and above 7 is read.
func Major(v string) (int, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.Trim(v, `"'`)
	v = versionPrefix.ReplaceAllString(v, "")
	var digits string
	if m := oldStyle.FindStringSubmatch(v); m != nil {
		digits = m[1]
	} else if m := leading.FindStringSubmatch(v); m != nil {
		digits = m[1]
	} else {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 8 || n > 99 {
		return 0, false
	}
	return n, true
}

// javaWord matches the command java (also a path ending in /bin/java) as a
// word of a shell line or as a whole element of an exec form.
var javaWord = regexp.MustCompile(`(?:^|[\s;&|(` + "`" + `])(?:[^\s;&|()]*/bin/)?java(?:\s|$|;|&|\|)`)

// IsJava reports whether an image is a Java program: JAVA_HOME or JAVA_VERSION
// is in its environment, or its entrypoint or command runs java.
func IsJava(env, entrypoint, cmd []string) bool {
	for _, e := range env {
		name, _, _ := strings.Cut(e, "=")
		if name == "JAVA_HOME" || name == "JAVA_VERSION" {
			return true
		}
	}
	for _, list := range [][]string{entrypoint, cmd} {
		for _, w := range list {
			if javaWord.MatchString(w) {
				return true
			}
		}
	}
	return false
}

// EnvValue returns the value of NAME in a list of NAME=value entries.
func EnvValue(env []string, name string) (string, bool) {
	for i := len(env) - 1; i >= 0; i-- {
		n, v, ok := strings.Cut(env[i], "=")
		if ok && n == name {
			return v, true
		}
	}
	return "", false
}

// BaseImage names the glibc image that takes the place of the JVM: the JRE of
// the major version, or the JDK when the original has javac.
func BaseImage(major int, jdk bool) string {
	kind := "jre"
	if jdk {
		kind = "jdk"
	}
	return fmt.Sprintf("%s:%d-%s", BaseRepo, major, kind)
}

// systemDirs are the directories that are never copied from the original:
// they hold the system of Alpine, which the base replaces.
var systemDirs = []string{"/usr", "/lib", "/lib32", "/lib64", "/bin", "/sbin", "/etc", "/proc", "/sys", "/dev"}

// under reports whether p is dir or a path below it.
func under(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

// HoldsJavaHome is the reason that Excluded gives for a path that contains
// JAVA_HOME without being it: copying it would put the musl JVM of the original
// over the glibc JVM of the base.
const HoldsJavaHome = "it holds JAVA_HOME, the JVM of the original, which must not be copied over the JVM of the base"

// isSystem reports whether p is in a system directory.
func isSystem(p string) bool {
	for _, d := range systemDirs {
		if under(p, d) {
			return true
		}
	}
	return false
}

// ExcludedTarget is Excluded for a path that the start of the image names or that a link leads to: the
// directories of the program of an image (/usr/local, /usr/share) are not excluded as system directories.
// The java program of a JVM stays excluded there too (/usr/local/jdk/bin/java).
func ExcludedTarget(p string, javaHomes ...string) string {
	why := Excluded(p, javaHomes...)
	if strings.HasPrefix(why, "a system directory") && CopyableSystem(p) {
		if strings.HasSuffix(p, "/bin/java") {
			return javaProgramWhy
		}
		return ""
	}
	return why
}

// javaProgramWhy is the reason of a java program that is not in JAVA_HOME as said.
const javaProgramWhy = "the java program of the JVM"

// Excluded says why a path is not copied, or "" when it may be. javaHomes are the places of JAVA_HOME, as written
// and as the links resolve it (JAVA_HOME=/opt/java, a link to /opt/jdk-21, is both): a path in any of them is the JVM.
func Excluded(p string, javaHomes ...string) string {
	if p == "/" {
		return "the root"
	}
	for _, javaHome := range javaHomes {
		if javaHome == "" || javaHome == "/" {
			continue
		}
		jh := path.Clean(javaHome)
		if under(p, jh) {
			return "JAVA_HOME"
		}
		if under(jh, p) {
			// a system directory that holds JAVA_HOME (/usr/lib above /usr/lib/jvm/java-17-openjdk) is never copied: that is its reason,
			// not an obstacle. The directories of the program of an image (/usr/local, /usr/share) may be copied, so they do block.
			if !(isSystem(p) && !CopyableSystem(p)) {
				return HoldsJavaHome
			}
		}
	}
	for _, d := range systemDirs {
		if under(p, d) {
			return "a system directory (" + d + ")"
		}
	}
	if strings.HasSuffix(p, "/bin/java") {
		// the JVM of the original, where JAVA_HOME does not say it: the base has its own
		return javaProgramWhy
	}
	return ""
}

// absPath finds the absolute paths in a text: the path starts the text or
// follows a blank, '=', ':', ',', a quote or '('.
var absPath = regexp.MustCompile(`(?:^|[\s=:,"'(])(/[A-Za-z0-9_.@%+~-]+(?:/[A-Za-z0-9_.@%+~-]+)*)`)

// Source says where a candidate path was found.
type Source string

// Candidate is a path of the original image that may be copied.
type Candidate struct {
	Path   string
	Source Source
}

// Skipped is a path that was found and is not copied.
type Skipped struct {
	Path   string
	Reason string
	// Blocks is true when the path cannot be left out: it holds the files of
	// the application and the JVM (an ancestor of JAVA_HOME, as /opt), so the
	// swap is not done.
	Blocks bool
}

// pathOK is the character class of absPath for a whole path.
var pathOK = regexp.MustCompile(`^/(?:[A-Za-z0-9_.@%+~-]+(?:/[A-Za-z0-9_.@%+~-]+)*)?$`)

// CopyableSystem reports whether a path is in a system directory where an
// image keeps files of its own program (/usr/local, /usr/share): it is copied
// when the start of the image names it as the program or as a jar or class
// path, and not otherwise.
func CopyableSystem(p string) bool {
	return under(p, "/usr/local") || under(p, "/usr/share")
}

// StartTargets returns the absolute paths that the start of the image names as
// the program (the first word of the entrypoint, or of the command when there
// is no entrypoint) and as the jar or the class path of java (-jar, -cp,
// -classpath, --class-path, -p, --module-path, in the words and in the words of
// a sh -c line). A relative program is not returned: the caller finds it.
func StartTargets(entrypoint, cmd []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" || !path.IsAbs(p) {
			return
		}
		p = path.Clean(p)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	words := append(append([]string(nil), entrypoint...), cmd...)
	if len(words) > 0 {
		add(words[0])
	}
	var toks []string
	for _, w := range words {
		toks = append(toks, w)
		if f := strings.Fields(w); len(f) > 1 {
			toks = append(toks, f...)
		}
	}
	for i := 0; i+1 < len(toks); i++ {
		switch toks[i] {
		case "-jar", "-cp", "-classpath", "--class-path", "-p", "--module-path":
			for _, e := range strings.Split(strings.Trim(toks[i+1], `"'`), ":") {
				add(globDir(e))
			}
		}
	}
	return out
}

// globDir turns a class path entry with a wildcard (/app/lib/*, /app/lib/a*.jar)
// into the directory that holds what it matches, so that the directory is
// copied; an entry without a wildcard is returned as it is.
func globDir(e string) string {
	i := strings.IndexAny(e, "*?[")
	if i < 0 {
		return e
	}
	j := strings.LastIndex(e[:i], "/")
	if j <= 0 {
		return ""
	}
	return e[:j]
}

// Program returns the program of the start, the first word of the entrypoint or
// of the command, "" when there is none.
func Program(entrypoint, cmd []string) string {
	if len(entrypoint) > 0 {
		return entrypoint[0]
	}
	if len(cmd) > 0 {
		return cmd[0]
	}
	return ""
}

// Under reports whether p is dir or a path below it.
func Under(p, dir string) bool { return under(p, dir) }

// Interpreters of the musl libc, as the loader of a musl program.
func isMuslLoader(interp string) bool { return strings.Contains(interp, "ld-musl") }

// LoaderOf returns the interpreter of an ELF file ("" when it is not an ELF or has none).
func LoaderOf(head []byte) string {
	if !IsELF(head) {
		return ""
	}
	return Interpreter(head)
}

// JVMHomeOfJava gives the home of the JVM of a java file that was found in a
// directory of the PATH (home/bin/java). system is true when the file lies in a
// directory of the system (/usr/bin, /bin, /usr/local/bin and the like): there is
// no home to name, the JVM is in a system directory that is never copied. ok is
// false when the file is not in a bin directory, so its home cannot be told.
func JVMHomeOfJava(javaPath string) (home string, system, ok bool) {
	dir := path.Dir(javaPath)
	switch dir {
	case "/bin", "/sbin", "/usr/bin", "/usr/sbin", "/usr/local/bin", "/usr/local/sbin":
		return "", true, true
	}
	if path.Base(dir) != "bin" {
		return "", false, false
	}
	return path.Dir(dir), false, true
}

// ShebangProgram returns the program that a script runs through env ("#!/usr/bin/env ash" gives ash,
// "#!/usr/bin/env -S ash -e" gives ash, "#!/usr/bin/env FOO=1 ash" gives ash): the first word that is
// not an option and not NAME=value. It is "" when the interpreter is not env or no program is named.
func ShebangProgram(head []byte) string {
	s := string(head)
	if !strings.HasPrefix(s, "#!") {
		return ""
	}
	line, _, _ := strings.Cut(s[2:], "\n")
	f := strings.Fields(line)
	if len(f) == 0 || path.Base(f[0]) != "env" {
		return ""
	}
	for i := 1; i < len(f); i++ {
		w := f[i]
		switch {
		case w == "-u" || w == "-C" || w == "-P" || w == "--unset" || w == "--chdir":
			i++
		case strings.HasPrefix(w, "--split-string=") || (strings.HasPrefix(w, "-S") && len(w) > 2):
			// -SPROGRAM and --split-string=PROGRAM: the value is the start of the line that env splits
			v := strings.TrimPrefix(w, "--split-string=")
			if v == w {
				v = w[2:]
			}
			if v = strings.Trim(v, `"'`); v != "" && !strings.Contains(v, "=") {
				return v
			}
		case strings.HasPrefix(w, "-"):
		case strings.Contains(w, "="):
		default:
			return strings.Trim(w, `"'`)
		}
	}
	return ""
}

// ShebangInterpreter returns the interpreter that the first line of a script
// names ("#!/bin/ash" gives /bin/ash, "#!/usr/bin/env sh" gives /usr/bin/env), ""
// when the bytes do not start with #! or the interpreter is not an absolute path.
func ShebangInterpreter(head []byte) string {
	s := string(head)
	if !strings.HasPrefix(s, "#!") {
		return ""
	}
	line, _, _ := strings.Cut(s[2:], "\n")
	f := strings.Fields(line)
	if len(f) == 0 || !path.IsAbs(f[0]) {
		return ""
	}
	return path.Clean(f[0])
}

// MuslJava says whether the start of a java file is a program of musl: it is an
// ELF whose interpreter is a musl loader. known is false when the bytes are not
// an ELF (a link, a script, an empty read): nothing can be said.
func MuslJava(head []byte) (musl, known bool) {
	if !IsELF(head) {
		return false, false
	}
	return isMuslLoader(Interpreter(head)), true
}

// Candidates lists, in order and without repeats, the WORKDIR and every
// absolute path in the entrypoint, the command and the values of the
// environment, with the paths that the rules exclude apart (those of PATH,
// LD_LIBRARY_PATH and JAVA_HOME are not listed: they are the system by design). A path with ".."
// is cleaned first.
func Candidates(workdir string, entrypoint, cmd, env []string, javaHomes ...string) (take []Candidate, skip []Skipped) {
	seen := map[string]bool{}
	quiet := false
	add := func(p string, src Source) {
		p = path.Clean(p)
		if !path.IsAbs(p) || seen[p] {
			return
		}
		seen[p] = true
		if !pathOK.MatchString(p) {
			skip = append(skip, Skipped{Path: p, Reason: "it has a character that is not allowed in a copied path"})
			return
		}
		if why := Excluded(p, javaHomes...); why != "" {
			if !quiet {
				skip = append(skip, Skipped{Path: p, Reason: why, Blocks: why == HoldsJavaHome})
			}
			return
		}
		take = append(take, Candidate{Path: p, Source: src})
	}
	if workdir != "" {
		add(workdir, "WORKDIR")
	}
	scan := func(text string, src Source) {
		for _, m := range absPath.FindAllStringSubmatch(text, -1) {
			add(m[1], src)
		}
	}
	for _, w := range entrypoint {
		scan(w, "ENTRYPOINT")
	}
	for _, w := range cmd {
		scan(w, "CMD")
	}
	for _, e := range env {
		name, v, _ := strings.Cut(e, "=")
		// the variables of the java and of the system name system paths by design: they are not listed
		quiet = name == "PATH" || name == "LD_LIBRARY_PATH" || name == "JAVA_HOME"
		scan(v, Source("ENV "+name))
	}
	return take, skip
}

// Outermost drops every path that is below another one of the list: copying
// the directory copies what is below it.
func Outermost(paths []string) []string {
	var out []string
	for _, p := range paths {
		covered := false
		for _, q := range paths {
			if q != p && under(p, q) {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, p)
		}
	}
	return out
}
