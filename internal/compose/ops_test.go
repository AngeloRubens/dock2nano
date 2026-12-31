package compose

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsOpsFile(t *testing.T) {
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
		if err := os.WriteFile(p, []byte(c.text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := IsOpsFile(p); got != c.want {
			t.Errorf("%s: got %v, want %v", label, got, c.want)
		}
	}
}
