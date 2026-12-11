package twin

import "testing"

// BuildKit gives TARGETARCH (and the other platform arguments) a value in FROM without an ARG:
// ${TARGETARCH:+-x} is never empty there.
func TestReview14BuiltinPlatformArg(t *testing.T) {
	v := argValues(parse(t, "FROM scratch\n"), nil)
	if got := v.expand("img${TARGETARCH:+-x}"); got == "img" {
		t.Errorf("expand = %q: TARGETARCH read as unset", got)
	}
}

// docker expands the word of a default: ${N:-$A} with ARG A=x is x.
func TestReview14NestedWord(t *testing.T) {
	v := argValues(parse(t, "ARG A=x\nFROM scratch\n"), nil)
	if got := v.expand("${N:-$A}"); got != "x" {
		t.Errorf("expand = %q, want x", got)
	}
}
