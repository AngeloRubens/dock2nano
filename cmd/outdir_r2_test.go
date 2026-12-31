package cmd

import (
	"context"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
)

func r2run(t *testing.T, df, ignore string, image map[string]string) (string, string) {
	h := newHarness(t)
	h.write("docker-compose.yml", "services:\n  web:\n    build: .\n")
	h.write("Dockerfile", df)
	if ignore != "" {
		h.write(".dockerignore", ignore)
	}
	h.write("compose.override.txt", "x")
	h.write("nanos/compose.yaml", "packages:\n  - pkg: a\n")
	h.haveAll("web:1", "alpine")
	h.app.Files = carryFiles{files: image, opened: &[]string{}}
	sys := t.TempDir()
	f := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		r, err := f(ctx, o)
		if err == nil {
			r.Sysroot = sys
		}
		return r, err
	}
	h.mustRun(0, "convert", "--no-hub", "--no-libc-swap", "--carry-copied", "--force")
	return h.stdout.String(), sys
}

// nanos/ is excluded by .dockerignore: /app/compose.yaml of the image is the one of the user
func TestR2IgnoredFolderGlobKeepsUserFile(t *testing.T) {
	out, sys := r2run(t, "FROM web:1\nCOPY * /app/\n", "nanos/\n",
		map[string]string{"/app": "/", "/app/compose.yaml": "mine", "/app/x.txt": "x"})
	if !inSysroot(sys, "/app/x.txt") {
		t.Fatalf("control: x.txt is not carried\n%s", out)
	}
	if !inSysroot(sys, "/app/compose.yaml") {
		t.Errorf("the file of the user is left out:\n%s", out)
	}
}

// the files of the tool reach the last stage through COPY --from
func TestR2MultiStageCarriesToolFile(t *testing.T) {
	out, sys := r2run(t, "FROM web:1 AS build\nCOPY . /src\nFROM web:1\nCOPY --from=build /src /app\n", "",
		map[string]string{"/app": "/", "/app/x.txt": "x", "/app/nanos": "/", "/app/nanos/compose.yaml": "tool"})
	if !inSysroot(sys, "/app/x.txt") {
		t.Fatalf("control: x.txt is not carried\n%s", out)
	}
	if inSysroot(sys, "/app/nanos/compose.yaml") {
		t.Errorf("the compose.yaml of the tool is carried:\n%s", out)
	}
}

// only src/ is copied: what docker builds does not change
func TestR2NoteWhenNothingCopiesTheFolder(t *testing.T) {
	h := newHarness(t)
	h.write("docker-compose.yml", "services:\n  web:\n    build: .\n")
	h.write("Dockerfile", "FROM web:1\nCOPY src /app\n")
	h.write("src/a", "a")
	h.haveAll("web:1")
	h.mustRun(0, "convert", "--no-hub", "--no-libc-swap")
	t.Errorf("stderr:\n%s", h.stderr.String())
}
