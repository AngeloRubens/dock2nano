// Package textclean removes from a text the characters that can change what a
// terminal shows, for text that comes from outside the tool: the output of a
// program, a file of the build context, a compose file.
package textclean

import (
	"strings"
	"unicode"
)

// Clean removes the control characters (C0, DEL and C1), the format characters
// (the bidirectional controls such as U+202E and U+2066 to U+2069, the zero
// width characters) and the line separators U+2028 and U+2029. A tab stays; a
// newline stays when keepNewline is true.
func Clean(s string, keepNewline bool) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || (r == '\n' && keepNewline) {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return -1
		}
		return r
	}, s)
}
