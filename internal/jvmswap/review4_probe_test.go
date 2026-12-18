package jvmswap

import "testing"

// Probes of the fourth review: the forms of an env line that ShebangProgram must read.
func TestProbe4ShebangProgramLongSplitString(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"#!/usr/bin/env --split-string=ash -e\n", "ash"},
		{"#!/usr/bin/env --split-string ash\n", "ash"},
	} {
		if got := ShebangProgram([]byte(tc.in)); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Falsification attempts, expected green.
func TestProbe4ShebangProgramForms(t *testing.T) {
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
