package jvmswap

import (
	"reflect"
	"strings"
	"testing"
)

// Round JVM 3 of the review: the pure parts.

func TestStartTargetsClasspathWildcardIsItsDirectory(t *testing.T) {
	for _, tc := range []struct {
		words []string
		want  []string
	}{
		{[]string{"java", "-cp", "/usr/local/app/lib/*", "Main"}, []string{"/usr/local/app/lib"}},
		{[]string{"java", "-cp", "/usr/local/app/lib/*:/usr/share/x/y.jar", "Main"}, []string{"/usr/local/app/lib", "/usr/share/x/y.jar"}},
		{[]string{"java", "-cp", `"/usr/share/app/lib/a*.jar"`, "Main"}, []string{"/usr/share/app/lib"}},
		{[]string{"sh", "-c", "exec java -cp /usr/local/app/lib/* Main"}, []string{"/usr/local/app/lib"}},
		{[]string{"java", "-cp", "/*", "Main"}, nil},
		{[]string{"java", "-cp", "*", "Main"}, nil},
	} {
		if got := StartTargets(tc.words, nil); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%v: got %v, want %v", tc.words, got, tc.want)
		}
	}
}

func TestJVMHomeOfJava(t *testing.T) {
	for _, tc := range []struct {
		java       string
		home       string
		system, ok bool
	}{
		{"/opt/jdk/bin/java", "/opt/jdk", false, true},
		{"/usr/lib/jvm/java-17-openjdk/bin/java", "/usr/lib/jvm/java-17-openjdk", false, true},
		{"/usr/bin/java", "", true, true},
		{"/usr/local/bin/java", "", true, true},
		{"/bin/java", "", true, true},
		{"/opt/jdk/java", "", false, false},
	} {
		home, system, ok := JVMHomeOfJava(tc.java)
		if home != tc.home || system != tc.system || ok != tc.ok {
			t.Errorf("%s: got %q %v %v, want %q %v %v", tc.java, home, system, ok, tc.home, tc.system, tc.ok)
		}
	}
}

func TestShebangInterpreter(t *testing.T) {
	for in, want := range map[string]string{
		"#!/bin/ash\nexec x":     "/bin/ash",
		"#!/bin/sh -e\n":         "/bin/sh",
		"#! /usr/bin/env sh\n":   "/usr/bin/env",
		"#!env sh\n":             "",
		"echo hi\n":              "",
		"":                       "",
		"#!/usr/bin/../bin/dash": "/usr/bin/dash",
	} {
		if got := ShebangInterpreter([]byte(in)); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestLoaderOf(t *testing.T) {
	if LoaderOf([]byte("PK")) != "" || LoaderOf(nil) != "" {
		t.Error("a file that is not an ELF has a loader")
	}
}

func TestDroppedHomeIsInTheNote(t *testing.T) {
	r, err := ResolveUser("app", "app:x:1000:1000::/srv/my home:/bin/sh\n", "app:x:1000:\n")
	if err != nil || r.Create == nil || r.Create.Home != "" {
		t.Fatalf("%+v %v", r.Create, err)
	}
	if !strings.Contains(r.Note, "the home /srv/my home of the original cannot be written in a RUN line, so the user is created without a home") {
		t.Errorf("note %q", r.Note)
	}
	// a home that is none ("/") is not a drop
	r, _ = ResolveUser("app", "app:x:1000:1000::/:/bin/sh\n", "app:x:1000:\n")
	if strings.Contains(r.Note, "home") {
		t.Errorf("note %q", r.Note)
	}
}

func TestGroupOfTheBaseWithTheGidIsRenamedNotHidden(t *testing.T) {
	s := camelSpec()
	s.Account = &Account{User: "app", Group: "app", UID: 10001, GID: 1000, Home: "/home/app", Shell: "/bin/sh"}
	text, err := Dockerfile(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `groupmod -n app "$n"`) {
		t.Errorf("the group of the base that holds the gid is not renamed:\n%s", text)
	}
	if strings.Contains(text, "|| true") {
		t.Errorf("a failure is hidden:\n%s", text)
	}
}
