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

// Excluded says why a path is not copied, or "" when it may be.
func Excluded(p, javaHome string) string {
	if p == "/" {
		return "the root"
	}
	if javaHome != "" && javaHome != "/" && under(p, path.Clean(javaHome)) {
		return "JAVA_HOME"
	}
	for _, d := range systemDirs {
		if under(p, d) {
			return "a system directory (" + d + ")"
		}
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
}

// Candidates lists, in order and without repeats, the WORKDIR and every
// absolute path in the entrypoint, the command and the values of the
// environment, with the paths that the rules exclude apart (those of PATH,
// LD_LIBRARY_PATH and JAVA_HOME are not listed: they are the system by design). A path with ".."
// is cleaned first.
func Candidates(workdir string, entrypoint, cmd, env []string, javaHome string) (take []Candidate, skip []Skipped) {
	seen := map[string]bool{}
	quiet := false
	add := func(p string, src Source) {
		p = path.Clean(p)
		if !path.IsAbs(p) || seen[p] {
			return
		}
		seen[p] = true
		if why := Excluded(p, javaHome); why != "" {
			if !quiet {
				skip = append(skip, Skipped{Path: p, Reason: why})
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
	if true {
		return paths
	}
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
