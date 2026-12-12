package cmd

import (
	"strings"
	"testing"
)

// R15a: a service that is not converted (profile, not selected) and whose image is only an unset
// variable must not stop the conversion of the others (docker compose skips disabled services).
func TestR15UnsetImageOfProfileServiceDoesNotStop(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx:1\n  tools:\n    profiles: [debug]\n    image: ${TOOLS_IMAGE}\n")
	if code := h.run("convert", "--pull"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, h.stderr.String())
	}
	if !pulled(h, "nginx:1") {
		t.Fatalf("calls = %q", h.dock.calls)
	}
}

func TestR15UnsetImageOfUnselectedServiceDoesNotStop(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx:1\n  tools:\n    image: ${TOOLS_IMAGE}\n")
	if code := h.run("convert", "--pull", "--service", "web"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, h.stderr.String())
	}
}

// R15b: an unset variable that leaves a reference docker cannot read must stop with the
// "not set" message (docs/limits.md), not reach docker.
func TestR15UnsetLeavesBadRefStops(t *testing.T) {
	for _, img := range []string{"${REGISTRY}/apisix:3.9", "myreg.io/${ORG}/app:1", "nginx:${TAG}-alpine", "nginx:${TAG}@sha256:0123456789012345678901234567890123456789012345678901234567890123"} {
		h := newHarness(t)
		h.write("compose.yaml", "services:\n  web:\n    image: \""+img+"\"\n")
		code := h.run("convert", "--pull")
		if code == 0 || !strings.Contains(h.stderr.String(), "not set and has no default") {
			t.Errorf("%s: exit %d, calls %q, stderr %q", img, code, h.dock.calls, h.stderr.String())
		}
	}
}

// R15c: docs/limits.md says "a value of a variable is never printed".
func TestR15ValueOfVariableNeverPrinted(t *testing.T) {
	h := newHarness(t)
	h.env["REGISTRY_USER_SECRET"] = "s3cr3t-value"
	h.write("compose.yaml", "services:\n  web:\n    image: \"registry.example/${REGISTRY_USER_SECRET}/apisix:3.9\"\n")
	h.run("convert", "--pull")
	if strings.Contains(h.stderr.String()+h.stdout.String(), "s3cr3t-value") {
		t.Fatalf("value printed: %q", h.stderr.String())
	}
}
