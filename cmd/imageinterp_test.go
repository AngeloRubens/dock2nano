package cmd

import (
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
