package cmd

import "testing"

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

func pulled(h *harness, image string) bool {
	for _, c := range h.dock.calls {
		if c == "pull "+image {
			return true
		}
	}
	return false
}
