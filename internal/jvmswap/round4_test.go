package jvmswap

import "testing"

// A system directory that holds JAVA_HOME (/usr/lib when JAVA_HOME is /usr/lib/jvm/java-17-openjdk, the JAVA_HOME
// of the openjdk images of Alpine, or the home found through the PATH) is never copied: naming it
// (-Djava.library.path=/usr/lib) must not stop the swap as "a directory of the application that holds the JVM".
func TestJvm4SystemDirThatHoldsJavaHomeDoesNotBlock(t *testing.T) {
	_, skip := Candidates("/app", nil, []string{"java", "-jar", "/app/a.jar"}, []string{"JAVA_OPTS=-Djava.library.path=/usr/lib"}, "/usr/lib/jvm/java-17-openjdk")
	for _, s := range skip {
		if s.Blocks {
			t.Errorf("%s blocks the swap (%s), it is a system directory that is never copied", s.Path, s.Reason)
		}
	}
}

// A system directory that the program of an image may use (/usr/local) and that holds JAVA_HOME still blocks.
func TestJvm4UsrLocalThatHoldsJavaHomeBlocks(t *testing.T) {
	_, skip := Candidates("/usr/local", nil, nil, nil, "/usr/local/jdk")
	if len(skip) != 1 || !skip[0].Blocks {
		t.Errorf("skipped %+v, want /usr/local to block", skip)
	}
}

func TestJvm4ShebangProgram(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"#!/usr/bin/env ash\n", "ash"},
		{"#!/usr/bin/env -S ash -e\n", "ash"},
		{"#!/usr/bin/env FOO=1 ash\n", "ash"},
		{"#!/usr/bin/env -u X ash\n", "ash"},
		{"#!/usr/bin/env -e\n", ""},
		{"#!/usr/bin/env\n", ""},
		{"#!/bin/sh ash\n", ""},
		{"echo\n", ""},
		{"#!/usr/bin/env -S\"ash -e\"\n", "ash"},
		{"#!/usr/bin/env --split-string=ash -e\n", "ash"},
		{"#!/usr/bin/env --split-string='ash -e'\n", "ash"},
		{"#!/usr/bin/env --split-string=FOO=1 ash\n", "ash"},
		{"#!/usr/bin/env --split-string ash\n", "ash"},
	} {
		if got := ShebangProgram([]byte(tc.in)); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestJvm4ExcludedTarget(t *testing.T) {
	for _, tc := range []struct{ p, home, want string }{
		{"/usr/local/app", "", ""},
		{"/usr/local/jdk/bin/run", "/usr/local/jdk", "JAVA_HOME"},
		{"/usr/lib/x", "", "a system directory (/usr)"},
		{"/", "", "the root"},
	} {
		if got := ExcludedTarget(tc.p, tc.home); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.p, got, tc.want)
		}
	}
}
