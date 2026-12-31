package cmd

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/output"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// the quick start of the README, run twice: the first run writes compose.yaml (of ops) beside
// docker-compose.yml, the second must still convert docker-compose.yml
func TestReviewSecondRunInTheSameFolder(t *testing.T) {
	h := newHarness(t)
	home := t.TempDir()
	h.write("docker-compose.yml", "services:\n  web:\n    image: web:1\n")
	h.haveAll("web:1")
	h.app.Write = func(p *plan.Plan, o output.Options) ([]string, error) {
		for i := range p.Services {
			h.write("sys/f", "x")
			p.Services[i].Sysroot = filepath.Join(h.dir, "sys")
		}
		o.OpsHome = home
		return output.Write(p, o)
	}
	h.mustRun(0, "convert")
	h.stderr.Reset()
	code := h.run("convert", "--force")
	t.Logf("second run: status %d, stderr:\n%s", code, h.stderr)
	if code != 0 || len(h.observed) != 2 {
		t.Errorf("status %d, observed %v", code, h.names())
	}
}

// with COMPOSE_FILE docker compose does not take the first default file
func TestReviewSameOneWithComposeFile(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: web:1\n")
	h.write("docker-compose.yml", "services:\n  web:\n    image: web:1\n")
	h.env["COMPOSE_FILE"] = "docker-compose.yml"
	h.haveAll("web:1")
	h.mustRun(0, "convert")
	t.Logf("stderr:\n%s", h.stderr)
	if strings.Contains(h.stderr.String(), "docker compose takes the same one") {
		t.Error("false: docker compose takes docker-compose.yml")
	}
}

func TestReviewLastFEmpty(t *testing.T) {
	h := newHarness(t)
	h.write("compose.yaml", "services:\n  web:\n    image: web:1\n")
	h.write("base.yaml", "services:\n  web:\n    image: web:1\n")
	h.haveAll("web:1")
	t.Logf("status %d stderr:\n%s", h.run("convert", "-f", "base.yaml", "-f", ""), h.stderr)
}
