package trace

import (
	"strings"
	"testing"
)

func TestQuoteWords(t *testing.T) {
	tests := []struct {
		name  string
		words []string
		want  string
		ok    bool
	}{
		{"plain", []string{"python", "manage.py", "runserver", "0.0.0.0:8000", "--noreload"}, "python manage.py runserver 0.0.0.0:8000 --noreload", true},
		{"a space", []string{"uvicorn", "a b:app"}, `uvicorn "a b:app"`, true},
		{"a star and a semicolon", []string{"x", "a*;b"}, `x "a*;b"`, true},
		{"an empty word", []string{"x", ""}, `x ""`, true},
		{"a single quote", []string{"x", "it's"}, "", false},
		{"a double quote", []string{"x", `a"b`}, "", false},
		{"a dollar", []string{"x", "$HOME"}, "", false},
		{"a backslash", []string{"x", `a\b`}, "", false},
		{"a backtick", []string{"x", "`id`"}, "", false},
		{"a newline", []string{"x", "a\nb"}, "", false},
		{"a C1 control", []string{"x", "a\u009bb"}, "", false},
		{"a bidi override", []string{"x", "a\u202eb"}, "", false},
		{"a no-break space", []string{"x", "a\u00a0b"}, "", false},
		{"a non-ASCII word", []string{"x", "caf\u00e9"}, "x \"caf\u00e9\"", true},
	}
	for _, tt := range tests {
		got, ok := QuoteWords(tt.words)
		if ok != tt.ok || got != tt.want {
			t.Errorf("%s: QuoteWords = %q, %v; want %q, %v", tt.name, got, ok, tt.want, tt.ok)
		}
	}
	if got, _ := QuoteWords([]string{"a b"}); strings.Contains(got, "'") {
		t.Errorf("a single quote in %q", got)
	}
}
