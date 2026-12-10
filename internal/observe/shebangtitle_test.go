package observe

import (
	"slices"
	"testing"
)

func TestShebangCommandLine(t *testing.T) {
	execve := []string{"puma", "-t", "2:4", "config.ru"}
	got, ok := shebangCommandLine("#!/usr/local/bin/ruby\nrequire 'x'\n", "/usr/local/bundle/bin/puma", execve)
	want := []string{"/usr/local/bin/ruby", "/usr/local/bundle/bin/puma", "-t", "2:4", "config.ru"}
	if !ok || !slices.Equal(got, want) {
		t.Errorf("got %q, %v; want %q", got, ok, want)
	}
	got, ok = shebangCommandLine("#! /usr/bin/ruby -W0\n", "/b/p", []string{"p", "x"})
	if !ok || !slices.Equal(got, []string{"/usr/bin/ruby", "-W0", "/b/p", "x"}) {
		t.Errorf("with an argument: %q, %v", got, ok)
	}
	for _, tt := range []struct{ name, head string }{
		{"env", "#!/usr/bin/env ruby\n"},
		{"not a script", "\x7fELF...."},
		{"relative", "#!ruby\n"},
		{"empty", "#!\n"},
	} {
		name, head := tt.name, tt.head
		if g, ok := shebangCommandLine(head, "/b/p", execve); ok {
			t.Errorf("%s: %q", name, g)
		}
	}
}
