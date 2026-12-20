package twin

import (
	"strings"
	"testing"
)

// BuildKit gives TARGETARCH (and the other platform arguments) a value in FROM without an ARG:
// ${TARGETARCH:+-x} is never empty there.
func TestBuiltinPlatformArg(t *testing.T) {
	v := argValues(parse(t, "FROM scratch\n"), nil)
	if got := v.expand("img${TARGETARCH:+-x}"); got == "img" {
		t.Errorf("expand = %q: TARGETARCH read as unset", got)
	}
}

// docker expands the word of a default: ${N:-$A} with ARG A=x is x.
func TestNestedWord(t *testing.T) {
	v := argValues(parse(t, "ARG A=x\nFROM scratch\n"), nil)
	if got := v.expand("${N:-$A}"); got != "x" {
		t.Errorf("expand = %q, want x", got)
	}
}

// A platform argument of BuildKit needs no ARG: the note must not ask for an ARG default.
func TestBuiltinPlatformNote(t *testing.T) {
	v := argValues(parse(t, "FROM scratch\n"), nil)
	if got := v.expand("img:$TARGETARCH"); got != "img:$TARGETARCH" {
		t.Errorf("expand = %q, want the reference as written", got)
	}
	if got := v.unexpandedWhy("img:$TARGETARCH"); strings.Contains(got, "ARG default") {
		t.Errorf("note %q asks for an ARG default", got)
	}
}
