package jvmswap

import (
	"strings"
	"testing"
)

// Tests of round JVM 5 (the fourth review). The long form of -S is read (TestJvm4ShebangProgram has the rows too).
func TestJvm5ShebangProgramLongSplitString(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"#!/usr/bin/env --split-string=ash -e\n", "ash"},
		{"#!/usr/bin/env --split-string ash\n", "ash"},
		{"#!/usr/bin/env --split-string=\n", ""},
	} {
		if got := ShebangProgram([]byte(tc.in)); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Forms that were already read and must stay read (guards).
func TestJvm5ShebangProgramForms(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"#!/usr/bin/env -S 'ash -e'\n", "ash"},
		{"#!/usr/bin/env -i ash\n", "ash"},
		{"#!/usr/bin/env -- ash\n", "ash"},
		{"#!/usr/bin/env -S FOO=1 ash\n", "ash"},
		{"#!/usr/bin/env ash\r\n", "ash"},
		{"#! /usr/bin/env -u A -C /x ash\n", "ash"},
	} {
		if got := ShebangProgram([]byte(tc.in)); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.in, got, tc.want)
		}
	}
}

// n3: a java program under /usr/local that is not JAVA_HOME as said is still the JVM of the original: ExcludedTarget
// cleared the system directory of /usr/local and let it through.
func TestJvm5ExcludedTargetKeepsTheJavaProgram(t *testing.T) {
	for _, p := range []string{"/usr/local/jdk/bin/java", "/usr/share/java/bin/java", "/opt/x/bin/java"} {
		if got := ExcludedTarget(p, ""); got != "the java program of the JVM" {
			t.Errorf("%s: got %q", p, got)
		}
	}
	for _, p := range []string{"/usr/local/app/bin/run", "/usr/local/bin/javac", "/usr/local/jdk/bin/javax"} {
		if got := ExcludedTarget(p, ""); got != "" {
			t.Errorf("%s: got %q, want it copyable", p, got)
		}
	}
}

// m1: a path in the real place of JAVA_HOME is the JVM, as the path in the written place is.
func TestJvm5ExcludedWithTheRealPlaceOfJavaHome(t *testing.T) {
	for _, tc := range []struct{ p, want string }{
		{"/opt/java/bin/x", "JAVA_HOME"},
		{"/opt/jdk-21/bin/x", "JAVA_HOME"},
		{"/opt/jdk-21", "JAVA_HOME"},
		{"/opt/app", ""},
	} {
		if got := Excluded(tc.p, "/opt/java", "/opt/jdk-21"); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.p, got, tc.want)
		}
		if got := ExcludedTarget(tc.p, "/opt/java", "/opt/jdk-21"); got != tc.want {
			t.Errorf("target %s: got %q, want %q", tc.p, got, tc.want)
		}
	}
	_, skip := Candidates("/app", nil, nil, []string{"JDK=/opt/jdk-21"}, "/opt/java", "/opt/jdk-21")
	if len(skip) != 1 || skip[0].Reason != "JAVA_HOME" {
		t.Errorf("skipped %+v, want /opt/jdk-21 left out as JAVA_HOME", skip)
	}
}

// m5: the PATH entries that the derived image puts in front are named by EnvPlan.
func TestJvm5EnvPlanPathFront(t *testing.T) {
	r, err := EnvPlan([]string{"PATH=/opt/app/bin:/opt/java/openjdk/bin:/usr/bin:/bin"}, "/opt/java/openjdk")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.PathFront) != 1 || r.PathFront[0] != "/opt/app/bin" {
		t.Errorf("PathFront %v", r.PathFront)
	}
}

// m7: the links of the spec are made after the copies.
func TestJvm5DockerfileLinks(t *testing.T) {
	text, err := Dockerfile(Spec{Base: "b:1", Original: "o:1", Copies: []string{"/app"}, Links: []Link{{Path: "/usr/bin/start", Target: "/app/run.sh"}}})
	if err != nil {
		t.Fatal(err)
	}
	want := "COPY --from=o:1 /app /app\nRUN mkdir -p /usr/bin && ln -sfn /app/run.sh /usr/bin/start\n"
	if !strings.Contains(text, want) {
		t.Errorf("got:\n%s", text)
	}
	if _, err := Dockerfile(Spec{Base: "b:1", Original: "o:1", Copies: []string{"/app"}, Links: []Link{{Path: "/usr/bin/s t", Target: "/app/run.sh"}}}); err == nil {
		t.Error("a link path with a blank is written")
	}
}
