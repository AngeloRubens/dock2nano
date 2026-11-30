package textclean

import "testing"

func TestClean(t *testing.T) {
	for _, c := range []struct {
		in   string
		keep bool
		want string
	}{
		{"a\x1b[31mb", false, "a[31mb"},
		{"a\rb\x7f\u0085c", true, "abc"},
		{"a‮b⁦c​d﻿e", true, "abcde"},
		{"a b c", true, "abc"},
		{"a\tb\nc", true, "a\tb\nc"},
		{"a\tb\nc", false, "a\tbc"},
		{"plain text é", false, "plain text é"},
	} {
		if got := Clean(c.in, c.keep); got != c.want {
			t.Errorf("Clean(%q, %v) = %q, want %q", c.in, c.keep, got, c.want)
		}
	}
}
