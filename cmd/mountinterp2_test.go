package cmd

import (
	"slices"
	"strings"
	"testing"
)

// --command is read with the lookup of the other values (environment, then .env), and the note
// shows the words that run
func TestCommandFlagSeesDotEnv(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n")
	h.write(".env", "NEED_P=on\nEXTRA=a b\n")
	h.mustRun(0, "convert", "--pull", "--command", "web=serve ${NEED_P:?set it} ${EXTRA}")
	if !slices.Equal(h.observed[0].Cmd, []string{"serve", "on", "a", "b"}) {
		t.Errorf("cmd = %q", h.observed[0].Cmd)
	}
	if !strings.Contains(h.stderr.String(), `"serve" with 3 arguments`) {
		t.Errorf("the note does not show the words that run: %q", h.stderr.String())
	}
}

// the values of ports and volumes are printed in the report as expanded (as the image name is);
// the warnings and the errors on stderr name variables, never values
func TestMountValuesShowInTheReportNotInTheMessages(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${VSECRET}:/data\"\n      - \"${VSECRET2}${NOPE_A}:/gone\"\n      - \"${VSECRET}:/m:${BADMODE}\"\n    ports:\n      - target: 80\n        published: 8080\n        host_ip: ${HIPSECRET}\n      - \"${PSECRET}${NOPE_B}\"\n")
	h.write(".env", "VSECRET=vol-secret-y\nVSECRET2=vol-secret-q\nHIPSECRET=ip-secret-z\nPSECRET=port-secret-x\nBADMODE=mode-secret-w\n")
	h.mustRun(0, "convert", "--pull")
	r := reportText(h)
	for _, s := range []string{"vol-secret-y", "ip-secret-z"} {
		if !strings.Contains(r, s) {
			t.Errorf("the report does not show %q: %s", s, r)
		}
	}
	e := h.stderr.String()
	for _, s := range []string{"vol-secret-y", "vol-secret-q", "ip-secret-z", "port-secret-x", "mode-secret-w"} {
		if strings.Contains(e, s) || (s != "vol-secret-y" && s != "ip-secret-z" && strings.Contains(r, s)) {
			t.Errorf("the value %q is printed in a message: %s %s", s, e, r)
		}
	}
	for _, w := range []string{"NOPE_A", "NOPE_B", "volumes[1] is left out", "volumes[2] is left out", "ports[1] is left out"} {
		if !strings.Contains(e, w) {
			t.Errorf("stderr lacks %q: %s", w, e)
		}
	}
	h2 := newHarness(t)
	h2.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${VSECRET}${NEED_V:?need it}:/data\"\n")
	h2.write(".env", "VSECRET=vol-secret-y\n")
	if code := h2.run("convert", "--pull"); code == 0 || strings.Contains(h2.stderr.String(), "vol-secret-y") || !strings.Contains(h2.stderr.String(), "NEED_V") {
		t.Errorf("exit %d, stderr %q", code, h2.stderr.String())
	}
}

// a $ in the value of a variable is a character, not a variable
func TestDollarInAnExpandedValueIsNotAVariable(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${DIR}:/data\"\n      - \"lit$$x:/lit\"\n")
	h.write(".env", "DIR='/srv/a$b'\n")
	h.mustRun(0, "convert", "--pull")
	r := reportText(h)
	if strings.Contains(r, "holds a variable") || !strings.Contains(r, "volumes[1] named volume lit$x at /lit") {
		t.Errorf("report: %s", r)
	}
}

// a variable that holds the mode of a short volume
func TestVolumeModeVariable(t *testing.T) {
	h := newHarness(t)
	h.write("d/x", "x")
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${DIR}:/data:${MODE}\"\n")
	h.write(".env", "DIR=./d\nMODE=ro,z\n")
	h.mustRun(0, "convert", "--pull")
	if !strings.Contains(reportText(h), "it was read-only") {
		t.Errorf("report: %s", reportText(h))
	}
	h2 := newHarness(t)
	h2.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"data:/data:${MODE}\"\n")
	h2.write(".env", "MODE=bogus\n")
	h2.mustRun(0, "convert", "--pull")
	if !strings.Contains(h2.stderr.String(), "volumes[0] is left out: its mode") || strings.Contains(h2.stderr.String(), "bogus") || !strings.Contains(reportText(h2), "volumes[0] (left out: its mode") {
		t.Errorf("stderr %q report %s", h2.stderr.String(), reportText(h2))
	}
}

// the protocol of a short port may be a variable
func TestShortPortProtocolVariable(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - \"8053:53/${PROTO}\"\n      - \"8054:54/${BADPROTO}\"\n")
	h.write(".env", "PROTO=udp\nBADPROTO=icmp\n")
	h.mustRun(0, "convert", "--pull")
	m := h.wrote[0].Services[0].Manifest.RunConfig
	if !slices.Equal(m.UDPPorts, []string{"53"}) || len(m.Ports) != 0 || !strings.Contains(h.stderr.String(), "ports[1] is left out") {
		t.Errorf("ports %q udp %q stderr %q", m.Ports, m.UDPPorts, h.stderr.String())
	}
}

// an entry that is left out is said in the report too
func TestLeftOutEntryIsInTheReport(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - \"${NOPE_T}\"\n")
	h.mustRun(0, "convert", "--pull")
	if !strings.Contains(reportText(h), "ports[0] (left out: its target") {
		t.Errorf("report: %s", reportText(h))
	}
}

// a service that is not converted (profile, --service, replicas 0) does not stop the conversion
// by a required variable and is not warned about; the one that is converted does
func TestUnconvertedServiceMountsAreNotRead(t *testing.T) {
	yml := "services:\n  web:\n    image: nginx\n  dbg:\n    image: nginx\n    profiles: [debug]\n    ports:\n      - \"${NEED_DBG:?set it}:80\"\n    volumes:\n      - \"${NOPE_DBG}:/x\"\n  zero:\n    image: nginx\n    deploy:\n      replicas: 0\n    ports:\n      - \"${NEED_ZERO:?set it}:80\"\n"
	h := newHarness(t)
	h.write("compose.yaml", yml)
	h.mustRun(0, "convert", "--pull")
	if strings.Contains(h.stderr.String(), "NEED_DBG") || strings.Contains(h.stderr.String(), "NOPE_DBG") || strings.Contains(h.stderr.String(), "NEED_ZERO") {
		t.Errorf("stderr: %q", h.stderr.String())
	}
	h2 := newHarness(t)
	h2.write("compose.yaml", yml)
	h2.mustRun(0, "convert", "--pull", "--service", "web")
	h3 := newHarness(t)
	h3.write("compose.yaml", "services:\n  web:\n    image: nginx\n  other:\n    image: nginx\n    ports:\n      - \"${NEED_OTHER:?set it}:80\"\n")
	if code := h3.run("convert", "--pull", "--service", "web"); code != 0 {
		t.Errorf("--service web: exit %d, stderr %q", code, h3.stderr.String())
	}
	h4 := newHarness(t)
	h4.write("compose.yaml", "services:\n  web:\n    image: nginx\n  other:\n    image: nginx\n    ports:\n      - \"${NEED_OTHER:?set it}:80\"\n")
	if code := h4.run("convert", "--pull"); code == 0 || !strings.Contains(h4.stderr.String(), "NEED_OTHER") {
		t.Errorf("both converted: exit %d, stderr %q", code, h4.stderr.String())
	}
}
