package cmd

import (
	"fmt"
	"strings"
	"testing"
)

// an entry that is kept keeps its index in the file, so the keys of the report do not collide
// with those of the entries that were left out
func TestKeptEntryKeepsItsIndex(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    ports:\n      - \"${NOPE_T}\"\n      - \"81:81\"\n    volumes:\n      - \"${NOPE_S}:/a\"\n      - \"keep:/keep\"\n")
	h.mustRun(0, "convert", "--pull")
	r := reportText(h)
	for _, w := range []string{"web ports[0] (left out", "web ports[1] reachable", "web volumes[0] (left out", "web volumes[1] named volume keep"} {
		if !strings.Contains(r, w) {
			t.Errorf("report lacks %q: %s", w, r)
		}
	}
	if strings.Contains(r, "web ports[0] reachable") || strings.Contains(r, "web volumes[0] named") {
		t.Errorf("a kept entry took the index of one left out: %s", r)
	}
}

// working_dir, expose and user are expanded in the same step
func TestWorkingDirExposeAndUserVariables(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    working_dir: ${W:-/app}\n    user: \"${UID_X}\"\n    expose:\n      - \"${EP:-8080}\"\n      - \"${EPR}/udp\"\n")
	h.write(".env", "UID_X=1000\nEPR=9000-9002\n")
	h.mustRun(0, "convert", "--pull")
	if o := h.observed[0]; o.WorkingDir != "/app" || o.User != "1000" {
		t.Errorf("working dir %q user %q", o.WorkingDir, o.User)
	}
	r := reportText(h)
	if !strings.Contains(r, "8080") || !strings.Contains(r, "9000-9002/udp") || strings.Contains(r, "${EP") {
		t.Errorf("report: %s", r)
	}
}

func TestMalformedWorkingDirAndExposeAreLeftOut(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n    working_dir: ${BADW}\n    expose:\n      - \"${BADE}\"\n      - \"80\"\n")
	h.write(".env", "BADW=rel-secret-w\nBADE=exp-secret-e\n")
	h.mustRun(0, "convert", "--pull")
	e := h.stderr.String()
	r := reportText(h)
	for _, w := range []string{"working_dir is left out", "expose[0] is left out"} {
		if !strings.Contains(e, w) {
			t.Errorf("stderr lacks %q: %s", w, e)
		}
	}
	for _, w := range []string{"web working_dir (left out", "web expose[0] (left out"} {
		if !strings.Contains(r, w) {
			t.Errorf("report lacks %q: %s", w, r)
		}
	}
	if strings.Contains(e+r, "rel-secret-w") || strings.Contains(e+r, "exp-secret-e") {
		t.Errorf("a value is printed: %s %s", e, r)
	}
	if h.observed[0].WorkingDir != "" {
		t.Errorf("working dir %q", h.observed[0].WorkingDir)
	}
}

func TestUnconvertedServiceStringsAreNotRead(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx\n  dbg:\n    image: nginx\n    profiles: [debug]\n    working_dir: ${NEED_W:?set it}\n    expose: [\"${NEED_E:?set it}\"]\n")
	h.mustRun(0, "convert", "--pull")
}

// one warning for a variable that is not set, and a limit on the entries left out
func TestRepeatedWarningsAreCollapsed(t *testing.T) {
	var b strings.Builder
	b.WriteString("services:\n  web:\n    image: nginx\n    volumes:\n")
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&b, "      - \"${NOPE_C}:/a%d\"\n", i)
	}
	h := newHarness(t)
	h.write("compose.yaml", b.String())
	h.mustRun(0, "convert", "--pull")
	e := h.stderr.String()
	named, left := 0, 0
	for _, l := range strings.Split(e, "\n") {
		if strings.Contains(l, "NOPE_C") {
			named++
		}
		if strings.Contains(l, "is left out") {
			left++
		}
	}
	if named != 2 || left != 20 || !strings.Contains(e, "99 more fields") || !strings.Contains(e, "80 more entries were left out") {
		t.Errorf("named %d left %d stderr %q", named, left, e)
	}
	if n := strings.Count(reportText(h), "(left out"); n != 100 {
		t.Errorf("%d entries in the report, want 100", n)
	}
}
