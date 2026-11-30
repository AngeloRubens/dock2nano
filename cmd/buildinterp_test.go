package cmd

import (
	"path/filepath"
	"strings"
	"testing"
)

// docker compose (compose-go dotenv) lets a .env entry use the entries above it.
func TestDotEnvEntrySeesEarlierEntry(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: ${CTX_DIR}\n")
	h.write(".env", "BASE=web\nCTX_DIR=${BASE}\n")
	h.write("web/Dockerfile", "FROM alpine\nEXPOSE 80\n")
	h.mustRun(0, "convert")
	if len(h.dock.builds) != 1 || h.dock.builds[0].Context != filepath.Join(h.dir, "web") {
		t.Fatalf("builds = %+v", h.dock.builds)
	}
}

// a variable that a .env entry uses and nothing sets becomes empty: it must be said.
func TestDotEnvUnsetVariableIsWarned(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: ${CTX_DIR}\n")
	h.write(".env", "CTX_DIR=${NOPE_REVIEW}web\n")
	h.write("web/Dockerfile", "FROM alpine\nEXPOSE 80\n")
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "NOPE_REVIEW") {
		t.Fatalf("no warning names NOPE_REVIEW: %q", h.stderr.String())
	}
}

// docker compose interpolates build.args with the .env values too
func TestBuildArgsSeeDotEnv(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: ${CTX_DIR}\n      args:\n        X: ${FOO_REVIEW}\n")
	h.write(".env", "CTX_DIR=web\nFOO_REVIEW=bar\n")
	h.write("web/Dockerfile", "FROM alpine\nARG X\nEXPOSE 80\n")
	h.mustRun(0, "convert")
	if len(h.dock.builds) != 1 || h.dock.builds[0].Args["X"] != "bar" {
		t.Fatalf("builds = %+v, stderr %q", h.dock.builds, h.stderr.String())
	}
}

// a bare name in args takes its value from the environment or the .env
func TestBuildArgsBareNameSeesDotEnv(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: web\n      args:\n        - BARE_REVIEW\n")
	h.write(".env", "BARE_REVIEW=baz\n")
	h.write("web/Dockerfile", "FROM alpine\nARG BARE_REVIEW\nEXPOSE 80\n")
	h.mustRun(0, "convert")
	if len(h.dock.builds) != 1 || h.dock.builds[0].Args["BARE_REVIEW"] != "baz" {
		t.Fatalf("builds = %+v, stderr %q", h.dock.builds, h.stderr.String())
	}
}

// a $ that starts nothing is an error in docker compose ("invalid interpolation format")
func TestBuildInterpolationInvalidDollar(t *testing.T) {
	for _, doc := range []string{
		"services:\n  web:\n    build:\n      context: web$1\n",
		"services:\n  web:\n    build:\n      context: web\n      args:\n        X: pa$5\n",
	} {
		h := newHarness(t)
		h.write("compose.yaml", doc)
		h.write("web/Dockerfile", "FROM alpine\nARG X\nEXPOSE 80\n")
		if got := h.run("convert"); got == 0 || !strings.Contains(h.stderr.String(), "invalid interpolation format") {
			t.Errorf("status %d, stderr %q", got, h.stderr.String())
		}
	}
	// $$ is a literal dollar sign
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: web\n      args:\n        X: pa$$5\n")
	h.write("web/Dockerfile", "FROM alpine\nARG X\nEXPOSE 80\n")
	h.mustRun(0, "convert")
	if h.dock.builds[0].Args["X"] != "pa$5" {
		t.Fatalf("args = %v", h.dock.builds[0].Args)
	}
}

// the .env is read once per run: a parse warning is printed once, even when
// several build fields use a variable
func TestDotEnvParseWarningOnce(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: web${A:-}\n      dockerfile: Dockerfile${B:-}\n      target: ${C:-}\n")
	h.write(".env", "this is not an entry\n")
	h.write("web/Dockerfile", "FROM alpine\nEXPOSE 80\n")
	h.mustRun(0, "convert")
	if n := strings.Count(h.stderr.String(), "the .env file beside the compose file is not read"); n != 1 {
		t.Fatalf("the warning was printed %d times: %q", n, h.stderr.String())
	}
}

// a .env that is not a regular file, or is larger than 1 MiB, is not read
func TestDotEnvIsBounded(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: web\n      dockerfile: ${DF:-Dockerfile}\n")
	h.write(".env", "DF=Other\n# "+strings.Repeat("x", maxDotEnv)+"\n")
	h.write("web/Dockerfile", "FROM alpine\nEXPOSE 80\n")
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "is not read") || h.dock.builds[0].Dockerfile != filepath.Join(h.dir, "web", "Dockerfile") {
		t.Fatalf("build %+v, stderr %q", h.dock.builds[0], h.stderr.String())
	}
	h = newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    build:\n      context: web\n      dockerfile: ${DF:-Dockerfile}\n")
	h.write(".env/x", "DF=Other\n")
	h.write("web/Dockerfile", "FROM alpine\nEXPOSE 80\n")
	h.mustRun(0, "convert")
	if !strings.Contains(h.stderr.String(), "is not read") {
		t.Fatalf("a directory named .env: stderr %q", h.stderr.String())
	}
}
