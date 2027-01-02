package cmd

import (
	"fmt"
	"strings"
	"testing"
)

func pulled(h *harness, image string) bool {
	for _, c := range h.dock.calls {
		if c == "pull "+image {
			return true
		}
	}
	return false
}

// ditto-compose of docs/corpus-results-v4.md: the default of ${DITTO_VERSION:-latest}
func TestImageDefaultIsExpanded(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  policies:\n    image: docker.io/eclipse/ditto-policies:${DITTO_VERSION:-latest}\n")
	h.mustRun(0, "convert", "--pull")
	if !pulled(h, "docker.io/eclipse/ditto-policies:latest") {
		t.Fatalf("calls = %q, stderr %q", h.dock.calls, h.stderr.String())
	}
}

// the process environment wins over the .env, and the .env over the default
func TestImageEnvironmentWinsOverDotEnv(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  policies:\n    image: docker.io/eclipse/ditto-policies:${DITTO_VERSION:-latest}\n")
	h.write(".env", "DITTO_VERSION=3.5.0\n")
	h.mustRun(0, "convert", "--pull")
	if !pulled(h, "docker.io/eclipse/ditto-policies:3.5.0") {
		t.Fatalf("with .env: calls = %q", h.dock.calls)
	}
	h2 := newHarness(t)
	h2.write("compose.yaml", "services:\n  policies:\n    image: docker.io/eclipse/ditto-policies:${DITTO_VERSION:-latest}\n")
	h2.write(".env", "DITTO_VERSION=3.5.0\n")
	h2.env["DITTO_VERSION"] = "3.6.1"
	h2.mustRun(0, "convert", "--pull")
	if !pulled(h2, "docker.io/eclipse/ditto-policies:3.6.1") {
		t.Fatalf("with environment: calls = %q", h2.dock.calls)
	}
}

// a .env entry sees the entries above it
func TestImageDotEnvEntrySeesEarlierEntry(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  policies:\n    image: ${REPO}/ditto-policies:${TAG}\n")
	h.write(".env", "ORG=eclipse\nREPO=docker.io/${ORG}\nTAG=3.5.0\n")
	h.mustRun(0, "convert", "--pull")
	if !pulled(h, "docker.io/eclipse/ditto-policies:3.5.0") {
		t.Fatalf("calls = %q, stderr %q", h.dock.calls, h.stderr.String())
	}
}

// ${V-d}, ${V:+w} and $$
func TestImageOtherForms(t *testing.T) {
	cases := []struct{ image, want string }{
		{"nginx:${NGX_TAG-1}", "nginx:1"},
		{"nginx${NGX_SET:+:1}", "nginx:1"},
		{"nginx${NGX_UNSET:+:1}", "nginx"},
		{"nginx:1$$", "nginx:1$"},
		{"nginx:1$", "nginx:1$"},
	}
	for _, c := range cases {
		h := newHarness(t)
		h.env["NGX_SET"] = "x"
		h.write("compose.yaml", "services:\n  web:\n    image: \""+c.image+"\"\n")
		h.run("convert", "--pull")
		if !pulled(h, c.want) {
			t.Errorf("%s: calls = %q, stderr %q", c.image, h.dock.calls, h.stderr.String())
		}
	}
}

// apisix-compose of docs/corpus-results-v4.md: the tag is not set and there is no .env
func TestImageUnsetVariableIsNamed(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  apisix:\n    image: \"apache/apisix:${APISIX_DOCKER_TAG}\"\n")
	if code := h.run("convert", "--pull"); code == 0 {
		t.Fatalf("exit 0, stderr %q", h.stderr.String())
	}
	e := h.stderr.String()
	for _, w := range []string{"APISIX_DOCKER_TAG", "not set", "docker compose would leave it empty too", ".env", "environment"} {
		if !strings.Contains(e, w) {
			t.Errorf("stderr lacks %q: %q", w, e)
		}
	}
	if strings.Contains(e, "service apisix: service apisix") {
		t.Errorf("the service is named twice: %q", e)
	}
	for _, c := range h.dock.calls {
		if strings.Contains(c, "apache/apisix") {
			t.Errorf("docker was called with the bad name: %q", c)
		}
	}
}

// the message never holds the value of a variable that is set
func TestImageUnsetMessageHidesSetValues(t *testing.T) {
	h := newHarness(t)
	h.env["REGISTRY_USER_SECRET"] = "s3cr3t-value"
	h.write("compose.yaml", "services:\n  apisix:\n    image: \"${REGISTRY_USER_SECRET}/apisix:${APISIX_DOCKER_TAG}\"\n")
	h.run("convert", "--pull")
	if strings.Contains(h.stderr.String(), "s3cr3t-value") || strings.Contains(h.stdout.String(), "s3cr3t-value") {
		t.Fatalf("the value of a set variable is printed: %q", h.stderr.String())
	}
	if !strings.Contains(h.stderr.String(), "variable APISIX_DOCKER_TAG, which is not set") {
		t.Fatalf("stderr = %q", h.stderr.String())
	}
}

// an unset variable that leaves a valid name is a warning, as in docker compose
func TestImageUnsetVariableValidNameIsWarned(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx${NGX_SUFFIX}\n")
	h.mustRun(0, "convert", "--pull")
	if !strings.Contains(h.stderr.String(), "NGX_SUFFIX") || !pulled(h, "nginx") {
		t.Fatalf("calls = %q, stderr %q", h.dock.calls, h.stderr.String())
	}
}

// ${V:?msg} fails with the message, as docker compose does
func TestImageRequiredVariableFailsWithMessage(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  apisix:\n    image: \"apache/apisix:${APISIX_DOCKER_TAG:?set APISIX_DOCKER_TAG in .env}\"\n")
	if code := h.run("convert", "--pull"); code == 0 {
		t.Fatalf("exit 0")
	}
	e := h.stderr.String()
	if !strings.Contains(e, "APISIX_DOCKER_TAG") || !strings.Contains(e, "set APISIX_DOCKER_TAG in .env") {
		t.Fatalf("stderr = %q", e)
	}
	if len(h.dock.calls) != 0 {
		t.Fatalf("calls = %q", h.dock.calls)
	}
}

// a service that is not converted (profile) and whose image is only an unset variable does not
// stop the conversion of the others (docker compose skips disabled services)
func TestUnsetImageOfProfileServiceDoesNotStop(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx:1\n  tools:\n    profiles: [debug]\n    image: ${TOOLS_IMAGE}\n")
	if code := h.run("convert", "--pull"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, h.stderr.String())
	}
	if !pulled(h, "nginx:1") {
		t.Fatalf("calls = %q", h.dock.calls)
	}
	if !strings.Contains(h.stderr.String(), "TOOLS_IMAGE") {
		t.Fatalf("no warning: %q", h.stderr.String())
	}
}

func TestUnsetImageOfUnselectedServiceDoesNotStop(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx:1\n  tools:\n    image: ${TOOLS_IMAGE}\n")
	if code := h.run("convert", "--pull", "--service", "web"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, h.stderr.String())
	}
}

// the same service, when it is converted, stops with the message
func TestUnsetImageOfConvertedServiceStops(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx:1\n  tools:\n    image: ${TOOLS_IMAGE}\n")
	code := h.run("convert", "--pull")
	if code == 0 || !strings.Contains(h.stderr.String(), "not set and has no default") || !strings.Contains(h.stderr.String(), "TOOLS_IMAGE") {
		t.Fatalf("exit %d, stderr %q", code, h.stderr.String())
	}
}

// an unset variable that leaves a reference docker cannot read stops with the "not set" message,
// before any docker call
func TestUnsetLeavesBadRefStops(t *testing.T) {
	for _, img := range []string{"${REGISTRY}/apisix:3.9", "myreg.io/${ORG}/app:1", "nginx:${TAG}-alpine", "nginx:${TAG}@sha256:0123456789012345678901234567890123456789012345678901234567890123"} {
		h := newHarness(t)
		h.write("compose.yaml", "services:\n  web:\n    image: \""+img+"\"\n")
		code := h.run("convert", "--pull")
		if code == 0 || !strings.Contains(h.stderr.String(), "not set and has no default") {
			t.Errorf("%s: exit %d, calls %q, stderr %q", img, code, h.dock.calls, h.stderr.String())
		}
		if len(h.dock.calls) != 0 {
			t.Errorf("%s: docker was called: %q", img, h.dock.calls)
		}
	}
}

// the expanded name of the image is printed as it is (as docker compose does); the warnings and
// errors about unset variables name variables, not values
func TestExpandedImageNameIsPrinted(t *testing.T) {
	h := newHarness(t)
	h.env["IMG_ORG"] = "myorg-value"
	h.write("compose.yaml", "services:\n  web:\n    image: \"registry.example/${IMG_ORG}/web:3.9\"\n")
	h.mustRun(0, "convert", "--pull")
	if !pulled(h, "registry.example/myorg-value/web:3.9") {
		t.Fatalf("calls = %q", h.dock.calls)
	}
}

// a tag may end in . - or _ (tag = [\w][\w.-]{0,127}); docker reads these names, so an unset
// variable that leaves such a tag does not stop the tool.
func TestValidTagEndingInSeparatorIsNotStopped(t *testing.T) {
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

// an empty port leaves a reference docker cannot read (localhost:/app:1): stop with the
// "not set" message before any docker call.
func TestEmptyPortStopsWithNotSet(t *testing.T) {
	for _, img := range []string{"localhost:${PORT}/app:1", "${HOST}:5000/app:1", "myreg:${PORT}/app"} {
		h := newHarness(t)
		h.write("compose.yaml", "services:\n  web:\n    image: \""+img+"\"\n")
		code := h.run("convert", "--pull")
		if code == 0 || !strings.Contains(h.stderr.String(), "not set and has no default") || len(h.dock.calls) != 0 {
			t.Errorf("%s: exit %d, calls %q, stderr %q", img, code, h.dock.calls, h.stderr.String())
		}
	}
}

// with the port set the same reference passes.
func TestPortSetPasses(t *testing.T) {
	h := newHarness(t)
	h.env["HOST"] = "localhost"
	h.write("compose.yaml", "services:\n  web:\n    image: \"${HOST}:5000/app:1\"\n")
	h.run("convert", "--pull")
	if !pulled(h, "localhost:5000/app:1") {
		t.Errorf("calls %q, stderr %q", h.dock.calls, h.stderr.String())
	}
}

// the expanded name is printed in the pulling line; compose.yaml does not hold the image.
func TestExpandedNameNotInComposeYaml(t *testing.T) {
	h := newHarness(t)
	h.env["IMG_ORG"] = "myorg-value"
	h.write("compose.yaml", "services:\n  web:\n    image: \"registry.example/${IMG_ORG}/web:3.9\"\n")
	h.mustRun(0, "convert", "--pull")
	if !strings.Contains(h.stderr.String()+h.stdout.String(), "registry.example/myorg-value/web:3.9") {
		t.Errorf("the expanded name is not printed: %q %q", h.stderr.String(), h.stdout.String())
	}
	if len(h.wrote) == 0 {
		t.Fatalf("nothing written")
	}
	if c := fmt.Sprintf("%+v", h.wrote[0].Compose); strings.Contains(c, "myorg-value") {
		t.Errorf("compose.yaml holds the image name: %s", c)
	}
}
