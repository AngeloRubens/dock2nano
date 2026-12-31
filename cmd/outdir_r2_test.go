package cmd

import (
	"context"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// with --strict the files that the tool left in the context make the second conversion fail
func TestR2StrictSecondConversion(t *testing.T) {
	for label, second := range map[string]bool{"first": false, "second": true} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t)
			h.write("docker-compose.yml", "services:\n  web:\n    build: .\n")
			h.write("Dockerfile", "FROM web:1\nCOPY . /app/\n")
			image := map[string]string{"/app": "/", "/app/x.txt": "x"}
			if second {
				h.write("nanos/compose.yaml", "packages:\n  - pkg: a\n")
				image["/app/nanos"] = "/"
				image["/app/nanos/compose.yaml"] = "tool"
			}
			h.haveAll("web:1")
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
			if code := h.run("convert", "--no-hub", "--no-libc-swap", "--carry-copied", "--force", "--strict"); code != 0 {
				t.Errorf("status %d\n%s\n%s", code, h.stdout, h.stderr)
			}
		})
	}
}
