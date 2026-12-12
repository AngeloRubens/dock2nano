package cmd

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/gen"
)

// docs/limits.md: the tool stops only when the expansion leaves "a name docker cannot read".
// A tag may end in . - or _ (tag = [\w][\w.-]{0,127}); docker reads these names and docker
// compose pulls them.
func TestR16ValidTagEndingInSeparatorIsNotStopped(t *testing.T) {
	for _, c := range []struct{ image, want string }{
		{"app:build-${BUILD}", "app:build-"},
		{"nginx:1.${MINOR}", "nginx:1."},
		{"app:v_${N}", "app:v_"},
	} {
		h := newHarness(t)
		h.write("compose.yaml", "services:\n  web:\n    image: \""+c.image+"\"\n")
		h.run("convert", "--pull")
		if !pulled(h, c.want) {
			t.Errorf("%s: not pulled as %s: calls %q, stderr %q", c.image, c.want, h.dock.calls, h.stderr.String())
		}
	}
}

// an empty port leaves a reference docker cannot read (localhost:/app:1): it must stop with
// the "not set" message before any docker call, like the other malformed references.
func TestR16EmptyPortStopsWithNotSet(t *testing.T) {
	for _, img := range []string{"localhost:${PORT}/app:1", "${HOST}:5000/app:1", "myreg:${PORT}/app"} {
		h := newHarness(t)
		h.write("compose.yaml", "services:\n  web:\n    image: \""+img+"\"\n")
		code := h.run("convert", "--pull")
		if code == 0 || !strings.Contains(h.stderr.String(), "not set and has no default") || len(h.dock.calls) != 0 {
			t.Errorf("%s: exit %d, calls %q, stderr %q", img, code, h.dock.calls, h.stderr.String())
		}
	}
}

// docs/limits.md: "the expanded image name is printed and written as is (in the pulling and
// observing lines, the report and compose.yaml)".
func TestR16ExpandedNameInReportAndCompose(t *testing.T) {
	h := newHarness(t)
	h.env["IMG_ORG"] = "myorg-value"
	h.write("compose.yaml", "services:\n  web:\n    image: \"registry.example/${IMG_ORG}/web:3.9\"\n")
	h.mustRun(0, "convert", "--pull")
	if len(h.wrote) == 0 {
		t.Fatalf("nothing written")
	}
	if c := fmt.Sprintf("%+v", h.wrote[0].Compose); !strings.Contains(c, "myorg-value") {
		t.Errorf("compose.yaml lacks the expanded name: %s", c)
	}
	if r := gen.Render(h.wrote[0].Report); !strings.Contains(r, "myorg-value") {
		t.Errorf("the report lacks the expanded name: %s", r)
	}
}
