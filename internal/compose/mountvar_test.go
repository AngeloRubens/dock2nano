package compose

import (
	"strings"
	"testing"
)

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
	for src, want := range map[string]string{"./a": "bind", "/a": "bind", "~/a": "bind", "../a": "bind", "data": "volume", "": "volume", `C:\x`: "bind", "c:/x": "bind", "a:b": "volume"} {
		if got := SourceType(src); got != want {
			t.Errorf("SourceType(%q) = %q, want %q", src, got, want)
		}
	}
}

// the mode of a short volume and the protocol of a short port may hold a variable
func TestShortEntriesWithAVariableInModeAndProtocol(t *testing.T) {
	v, err := parseShortVolume("./d:/data:${MODE}")
	if err != nil || v.Mode != "${MODE}" || v.ReadOnly || v.Type != "bind" {
		t.Errorf("volume %+v, %v", v, err)
	}
	p, err := parseShortPort("8053:53/${PROTO}")
	if err != nil || p.Protocol != "${PROTO}" || p.Target != "53" || p.Published != "8053" {
		t.Errorf("port %+v, %v", p, err)
	}
	p, err = parseShortPort("${PORT:-8080/tcp}:80")
	if err != nil || p.Target != "80" || p.Protocol != "tcp" {
		t.Errorf("port %+v, %v", p, err)
	}
	if _, err := parseShortVolume("./d:/data:bogus"); err == nil {
		t.Errorf("a literal bad mode is accepted")
	}
}

func TestParseVolumeMode(t *testing.T) {
	ro, opts, err := ParseVolumeMode("ro,z")
	if err != nil || !ro || opts != "z" {
		t.Errorf("%v %q %v", ro, opts, err)
	}
	if _, _, err := ParseVolumeMode(""); err == nil {
		t.Errorf("an empty mode is accepted")
	}
	if _, _, err := ParseVolumeMode("rx"); err == nil {
		t.Errorf("rx is accepted")
	}
}

// "$$" is a literal dollar sign: the scanners of the short forms skip it as interp does
func TestScannersSkipDoubleDollar(t *testing.T) {
	if openVar("$${X") {
		t.Errorf("$${X is read as an open variable")
	}
	if !openVar("${X") || !openVar("$${a}${X") {
		t.Errorf("an open variable is not seen")
	}
	if got := splitOutsideVars("$${a:b}:80", ':'); len(got) != 3 {
		t.Errorf("parts %q", got)
	}
	if got := splitOutsideVars("${A:-x}:80", ':'); len(got) != 2 {
		t.Errorf("parts %q", got)
	}
	s := "a$${b/c}"
	if got := lastOutsideVars(s, '/'); got != strings.Index(s, "/") {
		t.Errorf("last slash %d in %q", got, s)
	}
	p, err := parseShortPort("$${X:80")
	if err != nil || p.Published != "$${X" || p.Target != "80" {
		t.Errorf("port %+v, %v", p, err)
	}
}
