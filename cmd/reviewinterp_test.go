package cmd

import (
	"slices"
	"strings"
	"testing"
)

// probe: --command is read with the lookup of the other values (environment, then .env)
func TestProbeCommandFlagSeesDotEnv(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n")
	h.write(".env", "NEED_P=on\n")
	code := h.run("convert", "--pull", "--command", "web=serve ${NEED_P:?set it}")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, h.stderr.String())
	}
	if !slices.Equal(h.observed[0].Cmd, []string{"serve", "on"}) {
		t.Errorf("cmd = %q", h.observed[0].Cmd)
	}
}

// probe: a value of a variable must not reach the report or the messages
func TestProbeValuesNotInReport(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${VSECRET}:/data\"\n    ports:\n      - target: 80\n        published: 8080\n        host_ip: ${HIPSECRET}\n")
	h.write(".env", "VSECRET=vol-secret-y\nHIPSECRET=ip-secret-z\n")
	h.run("convert", "--pull")
	all := reportText(h) + h.stderr.String() + h.stdout.String()
	for _, s := range []string{"vol-secret-y", "ip-secret-z"} {
		if strings.Contains(all, s) {
			t.Errorf("the value %q is printed: %s", s, all)
		}
	}
}

// probe: a $ in the value of a variable is not a variable
func TestProbeDollarInValueIsNotAVariable(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${DIR}:/data\"\n      - \"lit$$x:/lit\"\n")
	h.write(".env", "DIR='/srv/a$b'\n")
	h.mustRun(0, "convert", "--pull")
	if strings.Contains(reportText(h), "holds a variable") {
		t.Errorf("report: %s", reportText(h))
	}
}

// probe: a variable that holds the mode of a short volume
func TestProbeVolumeModeVariable(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    volumes:\n      - \"${DIR}:/data:${MODE}\"\n")
	h.write(".env", "DIR=./d\nMODE=ro\n")
	if code := h.run("convert", "--pull"); code != 0 {
		t.Errorf("exit %d, stderr %q", code, h.stderr.String())
	}
}

// probe: an entry that is left out is said in the report too, not only on stderr
func TestProbeLeftOutEntryIsInTheReport(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - \"${NOPE_T}\"\n")
	h.mustRun(0, "convert", "--pull")
	if !strings.Contains(reportText(h), "ports[0]") {
		t.Errorf("report: %s", reportText(h))
	}
}

// probe: a service that is not converted (profile) does not stop the conversion by a required variable
func TestProbeUnconvertedServiceRequiredPort(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n  dbg:\n    image: nginx\n    profiles: [debug]\n    ports:\n      - \"${NEED_DBG:?set it}:80\"\n")
	if code := h.run("convert", "--pull"); code != 0 {
		t.Errorf("exit %d, stderr %q", code, h.stderr.String())
	}
}
