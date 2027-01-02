package trace

import (
	"regexp"
	"strings"
	"unicode"
)

// What the report says when no command can be given for a program that starts more than one
// process, and how a command is written. The servers themselves have their own cards under
// internal/spec (django, uvicorn, gunicorn, apache).

// WithheldText is what the report says when Withheld is true.
const WithheldText = "no command is suggested: an option of the command line may hold a secret or is not known"

// WithheldWith is WithheldText that names the option or setting that is not known (the name only,
// never a value, which may be a secret).
func WithheldWith(unknown string) string {
	if unknown == "" {
		return WithheldText
	}
	return WithheldText + " (not known: " + unknown + ")"
}

// WithheldEnv is what the report says when the environment variable name (never its value) is read
// by the program as an option that the row does not know.
func WithheldEnv(name string) string {
	return "no command is suggested: the environment variable " + name + " is read by the program as an option that the row does not know"
}

// WithheldSubcommand is what the report says when the command line has a subcommand other than the
// one the row was measured for (cause comes from the row and never holds a word of the command line).
func WithheldSubcommand(cause string) string {
	return "no command is suggested: " + cause + "; the row rewrites one subcommand only"
}

// FileReader reads a file of the observed image by its path in the image (absolute); ok is false
// when there is none. A nil FileReader reads nothing. A file that exists and could not be read (too
// large, a link out of the copy, an error) is told from a missing one by data: ok is false and
// data is not nil.
type FileReader func(path string) (data []byte, ok bool)

// safeWord is a word of a command that needs no quote.
var safeWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// QuoteWords writes words as the text of a command line that reads back as the same words, both in
// a shell and in the compose file, and that sits inside single quotes: a word with no special
// character is written as it is, any other is put in double quotes. It gives false for a word that
// cannot be written so (one with a quote, a backslash, a $, a backtick, a control character or any rune that is not printable):
// no command is made of it.
func QuoteWords(words []string) (string, bool) {
	out := make([]string, len(words))
	for i, w := range words {
		switch {
		case safeWord.MatchString(w):
			out[i] = w
		case strings.IndexFunc(w, func(r rune) bool {
			return !unicode.IsPrint(r) || r == '\'' || r == '"' || r == '\\' || r == '$' || r == '`'
		}) >= 0:
			return "", false
		default:
			out[i] = `"` + w + `"`
		}
	}
	return strings.Join(out, " "), true
}
