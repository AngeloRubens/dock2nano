package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// The compose file sets the build argument that names the final image: RUNTIME=scratch. The
// Dockerfile default (debian:12) is not what docker builds, so the golang builder, whose output
// goes into scratch, must not be swapped to glibc without a word.
func TestReview3ComposeBuildArgMakesTheFinalStageScratch(t *testing.T) {
	h := newHarness(t)
	h.dock.manifests = map[string]bool{"golang:1.22": true}
	h.write("compose.yaml", "services:\n  app:\n    build:\n      context: app\n      args:\n        RUNTIME: scratch\n")
	h.write("app/Dockerfile", "ARG RUNTIME=debian:12\nFROM golang:1.22-alpine AS build\nRUN go build -o /app .\nFROM ${RUNTIME}\nCOPY --from=build /app /app\nCMD [\"/app\"]\n")
	var built string
	h.dock.onBuild = func(o docker.BuildOptions) {
		b, _ := os.ReadFile(o.Dockerfile)
		built = string(b)
	}
	h.run("convert")
	if strings.Contains(built, "FROM golang:1.22 AS build") && !strings.Contains(h.stderr.String(), "RUNTIME") {
		t.Errorf("the builder was swapped to glibc while the final stage is scratch (compose build arg), nothing said:\n%s\nstderr:\n%s", built, h.stderr)
	}
}
