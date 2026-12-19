package cmd

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// report is the text of every item of the report of the first plan written.
func reportText(h *harness) string {
	var b strings.Builder
	if len(h.wrote) == 0 {
		return ""
	}
	for _, it := range h.wrote[0].Report {
		b.WriteString(it.Service + " " + it.Key + " " + it.Message + "\n")
	}
	return b.String()
}

func TestEnvironmentValueSeesDotEnv(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    environment:\n      GREETING: hi-${WHO}\n      PLAIN: ${KEPT:-dflt}\n      COST: a$$b\n")
	h.write(".env", "WHO=dotenv\n")
	h.mustRun(0, "convert", "--pull")
	for _, w := range []string{"GREETING=hi-dotenv", "PLAIN=dflt", "COST=a$b"} {
		if !slices.Contains(h.observed[0].Env, w) {
			t.Errorf("env lacks %q: %q", w, h.observed[0].Env)
		}
	}
	if strings.Contains(reportText(h), "WHO") {
		t.Errorf("the report says WHO is not set: %s", reportText(h))
	}
}

func TestEnvironmentValueEnvironmentWinsOverDotEnv(t *testing.T) {
	h := newHarness(t)
	h.env["WHO"] = "shell"
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    environment:\n      GREETING: hi-${WHO}\n")
	h.write(".env", "WHO=dotenv\n")
	h.mustRun(0, "convert", "--pull")
	if !slices.Contains(h.observed[0].Env, "GREETING=hi-shell") {
		t.Errorf("env = %q", h.observed[0].Env)
	}
}

func TestEnvironmentNamedWithoutValueSeesDotEnv(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    environment:\n      - FROM_DOTENV\n")
	h.write(".env", "FROM_DOTENV=yes\n")
	h.mustRun(0, "convert", "--pull")
	if !slices.Contains(h.observed[0].Env, "FROM_DOTENV=yes") {
		t.Errorf("env = %q", h.observed[0].Env)
	}
}

func TestEnvironmentUnsetVariableIsNamedNotShown(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    environment:\n      A: ${SECRET_ONE}${NOPE_ENVVAR}\n")
	h.write(".env", "SECRET_ONE=top-secret-value\n")
	h.mustRun(0, "convert", "--pull")
	if !strings.Contains(reportText(h), "NOPE_ENVVAR") {
		t.Errorf("the report does not name NOPE_ENVVAR: %s", reportText(h))
	}
	if strings.Contains(reportText(h)+h.stderr.String(), "top-secret-value") {
		t.Errorf("a value is printed: %s %s", reportText(h), h.stderr.String())
	}
}

func TestCommandAndEntrypointSeeDotEnv(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    entrypoint: ${BIN}/run --x\n    command: serve --mode ${MODE:-dev} --home ${HOME_DIR-none} cost$$\n")
	h.write(".env", "BIN=/opt\nMODE=prod\n")
	h.mustRun(0, "convert", "--pull")
	o := h.observed[0]
	if o.Entrypoint == nil || !slices.Equal(*o.Entrypoint, []string{"/opt/run", "--x"}) {
		t.Errorf("entrypoint = %v", o.Entrypoint)
	}
	if !slices.Equal(o.Cmd, []string{"serve", "--mode", "prod", "--home", "none", "cost$"}) {
		t.Errorf("cmd = %q", o.Cmd)
	}
}

func TestCommandEnvironmentWinsOverDotEnv(t *testing.T) {
	h := newHarness(t)
	h.env["MODE"] = "shell"
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    command: [\"serve\", \"${MODE}\"]\n")
	h.write(".env", "MODE=prod\n")
	h.mustRun(0, "convert", "--pull")
	if !slices.Equal(h.observed[0].Cmd, []string{"serve", "shell"}) {
		t.Errorf("cmd = %q", h.observed[0].Cmd)
	}
}

func TestCommandRequiredVariableFromDotEnv(t *testing.T) {
	yml := "services:\n  web:\n    image: nginx\n    command: serve ${NEED_MODE:?set NEED_MODE}\n"
	h := newHarness(t)
	h.write("compose.yaml", yml)
	if code := h.run("convert", "--pull"); code == 0 || !strings.Contains(h.stderr.String(), "NEED_MODE") {
		t.Errorf("without .env: exit %d, stderr %q", code, h.stderr.String())
	}
	h2 := newHarness(t)
	h2.write("compose.yaml", yml)
	h2.write(".env", "NEED_MODE=on\n")
	h2.mustRun(0, "convert", "--pull")
	if !slices.Equal(h2.observed[0].Cmd, []string{"serve", "on"}) {
		t.Errorf("cmd = %q", h2.observed[0].Cmd)
	}
}

func TestPortsAreExpanded(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - \"${PORT}:80\"\n      - \"${BIND:-127.0.0.1}:${UDP_PORT:-9090}:90/udp\"\n")
	h.write(".env", "PORT=8080\n")
	h.mustRun(0, "convert", "--pull")
	m := h.wrote[0].Services[0].Manifest.RunConfig
	if !slices.Equal(m.Ports, []string{"80"}) || !slices.Equal(m.UDPPorts, []string{"90"}) {
		t.Errorf("ports %q udp %q", m.Ports, m.UDPPorts)
	}
	r := reportText(h)
	for _, w := range []string{"8080:80 is not applied", "127.0.0.1"} {
		if !strings.Contains(r, w) {
			t.Errorf("report lacks %q: %s", w, r)
		}
	}
	if strings.Contains(r, "not interpolated") {
		t.Errorf("report: %s", r)
	}
}

func TestPortsLongFormIsExpanded(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - target: ${T:-81}\n        published: \"${PORT}\"\n        protocol: ${PROTO:-udp}\n        host_ip: ${IP}\n")
	h.write(".env", "PORT=5353\nIP=10.0.0.1\n")
	h.mustRun(0, "convert", "--pull")
	m := h.wrote[0].Services[0].Manifest.RunConfig
	if !slices.Equal(m.UDPPorts, []string{"81"}) || len(m.Ports) != 0 {
		t.Errorf("ports %q udp %q", m.Ports, m.UDPPorts)
	}
	r := reportText(h)
	if !strings.Contains(r, "5353:81 is not applied") || !strings.Contains(r, "10.0.0.1") {
		t.Errorf("report: %s", r)
	}
}

func TestPortsEnvironmentWinsOverDotEnv(t *testing.T) {
	h := newHarness(t)
	h.env["PORT"] = "9000"
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - \"${PORT}:80\"\n")
	h.write(".env", "PORT=8080\n")
	h.mustRun(0, "convert", "--pull")
	if !strings.Contains(reportText(h), "9000:80 is not applied") {
		t.Errorf("report: %s", reportText(h))
	}
}

func TestPortLeftEmptyByAnUnsetVariableIsNotPublishedAndWarned(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - \"${NOPE_PUB}:80\"\n")
	h.mustRun(0, "convert", "--pull")
	if !strings.Contains(h.stderr.String(), "NOPE_PUB") || !strings.Contains(reportText(h), "port 80/tcp is not published") {
		t.Errorf("stderr %q report %s", h.stderr.String(), reportText(h))
	}
}

func TestMalformedPortIsLeftOutWithAWarning(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - \"${NOPE_TARGET}\"\n      - \"8080:${BADP}\"\n      - \"8081:81\"\n      - target: 82\n        protocol: ${BADPROTO}\n")
	h.write(".env", "BADP=abc\nBADPROTO=icmp\n")
	h.mustRun(0, "convert", "--pull")
	e := h.stderr.String()
	for _, w := range []string{"NOPE_TARGET", "ports[0] is left out", "ports[1] is left out", "ports[3] is left out"} {
		if !strings.Contains(e, w) {
			t.Errorf("stderr lacks %q: %q", w, e)
		}
	}
	if strings.Contains(e, "abc") || strings.Contains(e, "icmp") {
		t.Errorf("a value is printed: %q", e)
	}
	if m := h.wrote[0].Services[0].Manifest.RunConfig; !slices.Equal(m.Ports, []string{"81"}) {
		t.Errorf("ports %q", m.Ports)
	}
}

func TestRequiredPortVariableIsAnError(t *testing.T) {
	yml := "services:\n  web:\n    image: nginx\n    ports:\n      - \"${NEED_PORT:?set NEED_PORT}:80\"\n"
	h := newHarness(t)
	h.write("compose.yaml", yml)
	if code := h.run("convert", "--pull"); code == 0 || !strings.Contains(h.stderr.String(), "NEED_PORT") {
		t.Errorf("exit %d, stderr %q", code, h.stderr.String())
	}
	h2 := newHarness(t)
	h2.write("compose.yaml", yml)
	h2.write(".env", "NEED_PORT=8080\n")
	h2.mustRun(0, "convert", "--pull")
}

func TestVolumesAreExpanded(t *testing.T) {
	h := newHarness(t)
	h.write("store/x", "x")
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${DATA:-./data}:/data\"\n      - \"${VOL}:/var/lib/x\"\n      - type: volume\n        source: ${VOL2}\n        target: ${TGT:-/long}\n")
	h.write(".env", "DATA=./store\nVOL=pgdata\nVOL2=cache\n")
	h.mustRun(0, "convert", "--pull")
	r := reportText(h)
	for _, w := range []string{"bind mount " + filepath.Join(h.dir, "store") + " at /data", "named volume pgdata at /var/lib/x", "named volume cache at /long"} {
		if !strings.Contains(r, w) {
			t.Errorf("report lacks %q: %s", w, r)
		}
	}
	if strings.Contains(r, "holds a variable") {
		t.Errorf("report: %s", r)
	}
	if !slices.ContainsFunc(h.observed[0].Binds, func(b string) bool { return strings.HasSuffix(b, "store:/data") }) {
		t.Errorf("binds %q", h.observed[0].Binds)
	}
}

func TestVolumeDefaultAndEnvironmentOrder(t *testing.T) {
	h := newHarness(t)
	h.env["VOL"] = "fromshell"
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${VOL}:/a\"\n      - \"${OTHER_VOL:-dflt}:/b\"\n")
	h.write(".env", "VOL=fromdotenv\n")
	h.mustRun(0, "convert", "--pull")
	r := reportText(h)
	if !strings.Contains(r, "named volume fromshell at /a") || !strings.Contains(r, "named volume dflt at /b") {
		t.Errorf("report: %s", r)
	}
}

func TestMalformedVolumeIsLeftOutWithAWarning(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${NOPE_SRC}:/data\"\n      - \"data:${NOPE_TGT}\"\n      - \"keep:/keep\"\n      - type: bind\n        source: ${NOPE_LONG}\n        target: /x\n")
	h.mustRun(0, "convert", "--pull")
	e := h.stderr.String()
	for _, w := range []string{"NOPE_SRC", "volumes[0] is left out", "volumes[1] is left out", "volumes[3] is left out"} {
		if !strings.Contains(e, w) {
			t.Errorf("stderr lacks %q: %q", w, e)
		}
	}
	r := reportText(h)
	if !strings.Contains(r, "named volume keep at /keep") || strings.Contains(r, "holds a variable") || strings.Contains(r, "/data") {
		t.Errorf("report: %s", r)
	}
}

func TestRequiredVolumeVariableIsAnError(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${NEED_VOL:?set NEED_VOL}:/data\"\n")
	if code := h.run("convert", "--pull"); code == 0 || !strings.Contains(h.stderr.String(), "NEED_VOL") {
		t.Errorf("exit %d, stderr %q", code, h.stderr.String())
	}
}

func TestMountWarningsNameVariablesNotValues(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - \"${PSECRET}${NOPE_P2}\"\n    volumes:\n      - \"${VSECRET}${NOPE_V2}:${NOPE_T2}\"\n")
	h.write(".env", "PSECRET=port-secret-x\nVSECRET=vol-secret-y\n")
	h.mustRun(0, "convert", "--pull")
	e := h.stderr.String()
	if strings.Contains(e, "port-secret-x") || strings.Contains(e, "vol-secret-y") || !strings.Contains(e, "NOPE_P2") || !strings.Contains(e, "NOPE_V2") {
		t.Errorf("stderr = %q", e)
	}
}
