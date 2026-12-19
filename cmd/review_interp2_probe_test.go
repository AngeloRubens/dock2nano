package cmd

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// probe: the key of a kept entry names its place in the file, also when an entry before it is left out
func TestProbeKeptEntryKeepsItsIndex(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - \"${NOPE_T}\"\n      - \"81:81\"\n    volumes:\n      - \"${NOPE_S}:/a\"\n      - \"keep:/keep\"\n")
	h.mustRun(0, "convert", "--pull")
	r := reportText(h)
	t.Logf("report:\n%s", r)
	if !strings.Contains(r, "web ports[1] ") {
		t.Errorf("the kept port is not ports[1]: %s", r)
	}
	if !strings.Contains(r, "web volumes[1] ") {
		t.Errorf("the kept volume is not volumes[1]: %s", r)
	}
}

// probe: a dependency that is not selected is not read
func TestProbeDependencyNotSelectedIsNotRead(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    depends_on: [db]\n  db:\n    image: nginx\n    ports:\n      - \"${NEED_DB:?set it}:80\"\n    volumes:\n      - \"${NOPE_DBV}:/x\"\n")
	if code := h.run("convert", "--pull", "--service", "web"); code != 0 {
		t.Errorf("exit %d stderr %q", code, h.stderr.String())
	}
	if strings.Contains(h.stderr.String(), "NOPE_DBV") {
		t.Errorf("stderr %q", h.stderr.String())
	}
}

// probe: working_dir and expose with a variable
func TestProbeWorkingDirAndExposeVariable(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    working_dir: ${W:-/app}\n    expose:\n      - \"${EP:-8080}\"\n")
	h.mustRun(0, "convert", "--pull")
	if h.observed[0].WorkingDir != "/app" {
		t.Errorf("working dir %q", h.observed[0].WorkingDir)
	}
	t.Logf("report:\n%s", reportText(h))
}

// probe: forms of short ports
func TestProbePortForms(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - \"${A}/${B}\"\n      - \"71/${PROTO:-tcp}\"\n      - \"${NA:-${B2}}:72\"\n      - \"$${X}:73\"\n      - \"[::1]:${P}:74\"\n      - \"${HOST:-127.0.0.1}:8082:75\"\n      - \"${HV6:-::1}:8083:76\"\n")
	h.write(".env", "A=70\nB=udp\nB2=9\nP=8081\n")
	h.mustRun(0, "convert", "--pull")
	m := h.wrote[0].Services[0].Manifest.RunConfig
	t.Logf("ports %q udp %q\nstderr %s\nreport:\n%s", m.Ports, m.UDPPorts, h.stderr.String(), reportText(h))
	if !slices.Equal(m.UDPPorts, []string{"70"}) {
		t.Errorf("udp %q", m.UDPPorts)
	}
	if !slices.Equal(m.Ports, []string{"71", "72", "74", "75", "76"}) {
		t.Errorf("ports %q", m.Ports)
	}
}

// probe: forms of the mode
func TestProbeModeForms(t *testing.T) {
	for _, c := range []struct{ mode, want string }{
		{"ro,z", "it was read-only"},
		{"rw,Z", "bind mount"},
		{"nocopy", "bind mount"},
		{"", "left out"},
		{"ro,", "left out"},
		{"RO", "left out"},
	} {
		h := newHarness(t)
		h.write("d/x", "x")
		h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"./d:/data:${MODE}\"\n")
		if c.mode != "" {
			h.write(".env", "MODE="+c.mode+"\n")
		}
		h.mustRun(0, "convert", "--pull")
		r := reportText(h) + h.stderr.String()
		t.Errorf("DUMP mode %q:\n%s", c.mode, r)
		if !strings.Contains(r, c.want) {
			t.Errorf("mode %q: lacks %q: %s", c.mode, c.want, r)
		}
	}
}

// probe: the $ and path cases of the source
func TestProbeSourceForms(t *testing.T) {
	h := newHarness(t)
	h.write("x/f", "x")
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${D1}:/a\"\n      - \"${D2}:/b\"\n      - \"${D3}:/c\"\n      - \"${D4}:/d\"\n      - \"${D5}:/e\"\n")
	h.write(".env", "D1=~/x\nD2=./x\nD3=C:\\x\nD4=/srv/a$$b\nD5='/h:ost'\n")
	h.mustRun(0, "convert", "--pull")
	r := reportText(h)
	t.Errorf("DUMP stderr %s\nreport:\n%s", h.stderr.String(), r)
	if !strings.Contains(r, "volumes[1] bind mount") {
		t.Errorf("./x is not a bind: %s", r)
	}
	if strings.Contains(r, "named volume C") {
		t.Errorf("C:\\x is a named volume: %s", r)
	}
}

// probe: --command words and the note
func TestProbeCommandNote(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n")
	h.mustRun(0, "convert", "--pull", "--command", "web=serve \"a b\" ${UNSET_X} 'c d'")
	t.Errorf("DUMP cmd %q\nstderr %s", h.observed[0].Cmd, h.stderr.String())
	want := len(h.observed[0].Cmd) - 1
	if !strings.Contains(h.stderr.String(), `"serve" with `) || !strings.Contains(h.stderr.String(), " "+string(rune('0'+want))+" argument") {
		t.Errorf("the note does not match the words %q: %s", h.observed[0].Cmd, h.stderr.String())
	}
}

// probe: cost of a long list of entries
func TestProbeCostOfManyVolumes(t *testing.T) {
	for _, n := range []int{10000, 20000, 40000} {
		var b strings.Builder
		b.WriteString("services:\n  web:\n    image: nginx\n    volumes:\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "      - \"${NOPE_%d}:/a%d\"\n", i%7, i)
		}
		h := newHarness(t)
		h.write("compose.yaml", b.String())
		start := time.Now()
		h.mustRun(0, "convert", "--pull")
		t.Errorf("DUMP %d volumes: %v", n, time.Since(start))
	}
}
