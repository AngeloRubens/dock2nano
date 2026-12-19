package compose

import "testing"

// the protocol of a long port may hold a variable; it is checked after the expansion
func TestLongPortProtocolMayHoldAVariable(t *testing.T) {
	p := mustParse(t, `
services:
  a:
    image: x
    ports:
      - target: 80
        protocol: ${PROTO:-udp}
`)
	if got := p.Services[0].Ports[0].Protocol; got != "${PROTO:-udp}" {
		t.Errorf("protocol %q", got)
	}
}

func TestSourceType(t *testing.T) {
	for src, want := range map[string]string{"./a": "bind", "/a": "bind", "~/a": "bind", "../a": "bind", "data": "volume", "": "volume"} {
		if got := SourceType(src); got != want {
			t.Errorf("SourceType(%q) = %q, want %q", src, got, want)
		}
	}
}
