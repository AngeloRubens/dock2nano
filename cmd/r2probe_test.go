package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
)

func TestR2IsOpsFile(t *testing.T) {
	for label, c := range map[string]struct {
		text string
		want bool
	}{
		"output":         {"packages:\n  - pkg: a\n    name: a\n    local: true\n", true},
		"no packages":    {"packages: []\n", true},
		"bom and crlf":   {"\ufeffpackages:\r\n  - pkg: a\r\n", true},
		"both":           {"services:\n  a:\n    image: a\npackages: []\n", false},
		"null services":  {"services:\npackages: []\n", false},
		"merged":         {"x-a: &a\n  services:\n    a:\n      image: a\n<<: *a\npackages: []\n", false},
		"extension":      {"x-packages: []\nname: a\n", false},
		"include":        {"include:\n  - b.yaml\n", false},
		"nested":         {"services:\n  packages:\n    image: a\n", false},
		"duplicate key":  {"packages: []\npackages: []\n", false},
		"not yaml":       {"packages: [\n", false},
		"empty":          {"", false},
		"a list":         {"- packages\n", false},
		"reset services": {"packages: []\nservices: !reset null\n", false},
	} {
		p := filepath.Join(t.TempDir(), "compose.yaml")
		os.WriteFile(p, []byte(c.text), 0o644)
		if got := compose.IsOpsFile(p); got != c.want {
			t.Errorf("%s: got %v, want %v", label, got, c.want)
		}
	}
}

func TestR2OutputPaths(t *testing.T) {
	const input = "services:\n  web:\n    image: web:1\n"
	for label, args := range map[string][]string{
		"dotted":        {"-f", "sub/compose.yaml", "-o", "./x/../sub"},
		"linked folder": {"-f", "sub/compose.yaml", "-o", "ln"},
		"hard link":     {"-f", "hard.yaml", "-o", "sub"},
	} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t)
			p := h.write("sub/compose.yaml", input)
			if err := os.Symlink("sub", filepath.Join(h.dir, "ln")); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(p, filepath.Join(h.dir, "hard.yaml")); err != nil {
				t.Fatal(err)
			}
			h.haveAll("web:1")
			realWriter(h)
			code := h.run(append([]string{"convert", "--force"}, args...)...)
			got, _ := os.ReadFile(p)
			if code != 1 || string(got) != input {
				t.Errorf("status %d, input %q\n%s", code, got, h.stderr)
			}
		})
	}
}

// the override file still refuses the volumes when an ops file is skipped
func TestR2SkippedKeepsRefusal(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "packages: []\n")
	h.write("docker-compose.yml", oneVolume)
	h.write("compose.override.yaml", "services: {}\n")
	h.haveAll("db:1")
	h.mustRun(0, "convert", "--volumes")
	if !strings.Contains(h.stderr.String(), "no volume is kept") {
		t.Errorf("stderr:\n%s", h.stderr)
	}
	t.Logf("stderr:\n%s", h.stderr)
}
