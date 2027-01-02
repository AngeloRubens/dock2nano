package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

const redisAlpineLine = "service cache: image redis:7-alpine (Alpine, musl) replaced by redis:7 (glibc), same tag without the Alpine part; check the result"

func noManifestCalls(t *testing.T, h *harness) {
	t.Helper()
	for _, c := range h.dock.calls {
		if strings.HasPrefix(c, "manifest") {
			t.Errorf("the registry was asked: %v", h.dock.calls)
			return
		}
	}
}

func TestLibcTwinImageSwapped(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  cache:\n    image: redis:7-alpine\n")
	h.dock.manifests = map[string]bool{"redis:7": true, "redis:7-slim": true}
	h.mustRun(0, "convert", "--pull")
	if got := h.names(); !reflect.DeepEqual(got, []string{"redis:7"}) {
		t.Fatalf("observed %v, want the twin", got)
	}
	want := []string{"has redis:7", "manifest redis:7", "has redis:7", "pull redis:7", "inspect redis:7"}
	if !reflect.DeepEqual(h.dock.calls, want) {
		t.Errorf("calls %v\nwant  %v", h.dock.calls, want)
	}
	if !strings.Contains(h.stderr.String(), redisAlpineLine) {
		t.Errorf("stderr lacks the swap line:\n%s", h.stderr)
	}
	if !strings.Contains(h.stdout.String(), redisAlpineLine) {
		t.Errorf("the report lacks the swap line:\n%s", h.stdout)
	}
}

func TestLibcTwinOff(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  cache:\n    image: redis:7-alpine\n")
	h.dock.manifests = map[string]bool{"redis:7": true}
	h.mustRun(0, "convert", "--pull", "--no-libc-swap")
	if got := h.names(); !reflect.DeepEqual(got, []string{"redis:7-alpine"}) {
		t.Fatalf("observed %v, want the Alpine image", got)
	}
	noManifestCalls(t, h)
	if strings.Contains(h.stderr.String(), "glibc") {
		t.Errorf("stderr: %s", h.stderr)
	}
}

func TestLibcTwinOrderOfCandidates(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: nginx:1.25-alpine\n")
	h.dock.manifests = map[string]bool{"nginx:1.25-slim": true, "nginx:1.25-bookworm-slim": true}
	h.mustRun(0, "convert", "--pull")
	if got := h.names(); !reflect.DeepEqual(got, []string{"nginx:1.25-slim"}) {
		t.Fatalf("observed %v", got)
	}
}

func TestLibcTwinLocalImageNeedsNoRegistry(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  cache:\n    image: redis:7-alpine\n")
	h.dock.have["redis:7"] = true
	h.mustRun(0, "convert")
	if got := h.names(); !reflect.DeepEqual(got, []string{"redis:7"}) {
		t.Fatalf("observed %v", got)
	}
	noManifestCalls(t, h)
}

func TestLibcTwinNoneExists(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  cache:\n    image: redis:6-alpine\n")
	h.mustRun(0, "convert", "--pull")
	if got := h.names(); !reflect.DeepEqual(got, []string{"redis:6-alpine"}) {
		t.Fatalf("observed %v, want the Alpine image kept", got)
	}
	for _, out := range []string{h.stderr.String(), h.stdout.String()} {
		if !strings.Contains(out, "image redis:6-alpine is Alpine and no glibc twin was found (tried redis:6, redis:6-bookworm, redis:6-slim, redis:6-bookworm-slim); the Alpine image is kept") {
			t.Errorf("missing the warning in:\n%s", out)
		}
	}
}

func TestLibcTwinLookupFails(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  cache:\n    image: redis:7-alpine\n")
	h.dock.manifestErr = os.ErrDeadlineExceeded
	h.mustRun(0, "convert", "--pull")
	if got := h.names(); !reflect.DeepEqual(got, []string{"redis:7-alpine"}) {
		t.Fatalf("observed %v", got)
	}
	if !strings.Contains(h.stderr.String(), "could not be looked up") {
		t.Errorf("stderr: %s", h.stderr)
	}
}

func TestLibcTwinLookupFailsAfterAttempts(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  cache:\n    image: redis:7-alpine\n")
	h.dock.manifestErr = &docker.LookupError{Attempts: 3, Err: errors.New("docker manifest inspect: context deadline exceeded")}
	h.mustRun(0, "convert", "--pull")
	if got := h.names(); !reflect.DeepEqual(got, []string{"redis:7-alpine"}) {
		t.Fatalf("observed %v", got)
	}
	for _, out := range []string{h.stderr.String(), h.stdout.String()} {
		for _, want := range []string{
			"3 attempts, last error: docker manifest inspect: context deadline exceeded",
			"the Alpine (musl) image is kept, so the program may not start on nanos",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in:\n%s", want, out)
			}
		}
	}
}

func TestLibcTwinDockerfileLookupFailsAfterAttempts(t *testing.T) {
	h := newHarness(t)
	h.dock.manifestErr = &docker.LookupError{Attempts: 3, Err: errors.New("deadline exceeded")}
	text := "FROM php:8.3-cli-alpine\nCMD [\"php\", \"-S\", \"0.0.0.0:80\"]\n"
	if built, _ := buildSwap(t, h, text); built != text {
		t.Errorf("built:\n%s", built)
	}
	for _, want := range []string{"3 attempts, last error: deadline exceeded", "built as it is, with its Alpine (musl) images, so the program may not start on nanos"} {
		if !strings.Contains(h.stderr.String(), want) {
			t.Errorf("missing %q in:\n%s", want, h.stderr)
		}
	}
}

func TestLibcTwinNotPulledSaysSo(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  cache:\n    image: redis:7-alpine\n")
	h.dock.manifests = map[string]bool{"redis:7": true}
	h.mustRun(1, "convert")
	if !strings.Contains(h.stderr.String(), "redis:7 is the glibc twin of redis:7-alpine; --no-libc-swap keeps the original") {
		t.Errorf("stderr: %s", h.stderr)
	}
}

func TestLibcTwinNotForOtherImages(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  a:\n    image: alpine:3.19\n  b:\n    image: redis:6\n  c:\n    image: redis:7-alpine\n")
	h.dock.manifests = map[string]bool{"redis:7": true}
	h.mustRun(0, "convert", "--pull")
	var asked []string
	for _, c := range h.dock.calls {
		if strings.HasPrefix(c, "manifest") {
			asked = append(asked, c)
		}
	}
	if !reflect.DeepEqual(asked, []string{"manifest redis:7"}) {
		t.Errorf("the registry was asked %v, want only the twin of the Alpine tag of c", asked)
	}
	got := h.names()
	slices.Sort(got)
	if !reflect.DeepEqual(got, []string{"alpine:3.19", "redis:6", "redis:7"}) {
		t.Errorf("observed %v", got)
	}
}

// buildSwap runs convert --dockerfile on the text and returns the Dockerfile text that docker built
// and the path it was built from.
func buildSwap(t *testing.T, h *harness, text string, args ...string) (built, path string) {
	t.Helper()
	orig := h.write("app/Dockerfile", text)
	h.write("app/Dockerfile.dockerignore", "secret\n")
	h.dock.onBuild = func(o docker.BuildOptions) {
		b, err := os.ReadFile(o.Dockerfile)
		if err != nil {
			t.Errorf("the Dockerfile of the build is not readable during it: %v", err)
		}
		built = string(b)
		path = o.Dockerfile
		ign, err := os.ReadFile(o.Dockerfile + ".dockerignore")
		if o.Dockerfile != orig && (err != nil || string(ign) != "secret\n") {
			t.Errorf("the .dockerignore of the Dockerfile is not beside the copy: %v %q", err, ign)
		}
	}
	h.mustRun(0, append([]string{"convert", "--dockerfile", "app/Dockerfile", "--name", "app"}, args...)...)
	if len(h.dock.builds) != 1 {
		t.Fatalf("builds: %v", h.dock.builds)
	}
	if got, _ := os.ReadFile(orig); string(got) != text {
		t.Errorf("the Dockerfile of the user was changed:\n%s", got)
	}
	return built, path
}

func TestLibcTwinDockerfileSwapped(t *testing.T) {
	h := newHarness(t)
	h.dock.manifests = map[string]bool{"python:3.12": true}
	text := "FROM python:3.12-alpine\nCOPY . /app\nCMD [\"python\", \"/app/x.py\"]\n"
	built, path := buildSwap(t, h, text)
	want := "FROM python:3.12\nCOPY . /app\nCMD [\"python\", \"/app/x.py\"]\n"
	if built != want {
		t.Errorf("built:\n%s\nwant:\n%s", built, want)
	}
	if path == filepath.Join(h.dir, "app", "Dockerfile") {
		t.Error("the build used the Dockerfile of the user")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the copy of the Dockerfile was not removed")
	}
	line := "service app: image python:3.12-alpine (Alpine, musl) replaced by python:3.12 (glibc), same tag without the Alpine part; check the result (FROM at line 1 of the Dockerfile, built from a copy; the file is not changed)"
	for _, out := range []string{h.stderr.String(), h.stdout.String()} {
		if !strings.Contains(out, line) {
			t.Errorf("missing %q in:\n%s", line, out)
		}
	}
}

func TestLibcTwinDockerfileApkKept(t *testing.T) {
	h := newHarness(t)
	h.dock.manifests = map[string]bool{"python:3.12": true}
	text := "FROM python:3.12-alpine\nRUN apk add --no-cache gcc\nCMD [\"python\"]\n"
	_, path := buildSwap(t, h, text)
	if path != filepath.Join(h.dir, "app", "Dockerfile") {
		t.Errorf("the build used %s, not the Dockerfile of the user", path)
	}
	for _, out := range []string{h.stderr.String(), h.stdout.String()} {
		if !strings.Contains(out, "alpine stage kept: RUN uses apk") {
			t.Errorf("missing the kept line in:\n%s", out)
		}
	}
}

func TestLibcTwinDockerfileOff(t *testing.T) {
	h := newHarness(t)
	h.dock.manifests = map[string]bool{"python:3.12": true}
	_, path := buildSwap(t, h, "FROM python:3.12-alpine\nCMD [\"python\"]\n", "--no-libc-swap")
	if path != filepath.Join(h.dir, "app", "Dockerfile") {
		t.Errorf("the build used %s", path)
	}
	noManifestCalls(t, h)
}

func TestLibcTwinDockerfileTargetStopsAtTarget(t *testing.T) {
	h := newHarness(t)
	h.dock.manifests = map[string]bool{"golang:1.22": true, "node:20": true}
	text := "FROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM node:20-alpine AS later\nCMD [\"x\"]\n"
	h.write("compose.yaml", "services:\n  app:\n    build:\n      context: app\n      target: build\n")
	h.write("app/Dockerfile", text)
	var built string
	h.dock.onBuild = func(o docker.BuildOptions) {
		b, _ := os.ReadFile(o.Dockerfile)
		built = string(b)
	}
	h.mustRun(0, "convert")
	want := "FROM golang:1.22 AS build\nRUN go build -o /app .\nFROM node:20-alpine AS later\nCMD [\"x\"]\n"
	if built != want {
		t.Errorf("built:\n%s", built)
	}
}

func TestLibcTwinBuildFailureHint(t *testing.T) {
	h := newHarness(t)
	h.dock.manifests = map[string]bool{"python:3.12": true}
	h.dock.buildErr = os.ErrInvalid
	h.write("app/Dockerfile", "FROM python:3.12-alpine\n")
	h.mustRun(1, "convert", "--dockerfile", "app/Dockerfile", "--name", "app")
	if !strings.Contains(h.stderr.String(), "run again with --no-libc-swap") {
		t.Errorf("stderr: %s", h.stderr)
	}
	// the hint names the swap as a possible cause and says which one
	if !strings.Contains(h.stderr.String(), "the swap may be the cause of this failure (python:3.12-alpine to python:3.12 (line 1))") {
		t.Errorf("stderr: %s", h.stderr)
	}
}

func TestLibcSwapFlag(t *testing.T) {
	h := newHarness(t)
	o, err := h.app.parseConvert([]string{"--no-libc-swap"})
	if err != nil || !o.noLibcSwap {
		t.Fatalf("%+v, %v", o, err)
	}
	o, err = h.app.parseConvert(nil)
	if err != nil || o.noLibcSwap {
		t.Fatalf("%+v, %v", o, err)
	}
}
