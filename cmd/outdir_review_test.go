package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/output"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

const reviewInput = "services:\n  web:\n    image: web:1\n"

// a docker compose file of the user in nanos/, not named on the command line
func TestReviewForceKeepsUserComposeInNanos(t *testing.T) {
	const mine = "services:\n  mine:\n    image: mine:1\n"
	h := newHarness(t)
	h.write("docker-compose.yml", reviewInput)
	p := h.write("nanos/compose.yaml", mine)
	h.haveAll("web:1")
	realWriter(h)
	code := h.run("convert", "--force")
	got, _ := os.ReadFile(p)
	t.Logf("status %d stderr:\n%s", code, h.stderr)
	if string(got) != mine {
		t.Errorf("docker compose file of the user replaced by:\n%s", got)
	}
}

// docs/usage.md: files kept in nanos/ are left alone, except compose.yaml with --force
func TestReviewForceKeepsUserPostUp(t *testing.T) {
	h := newHarness(t)
	h.write("docker-compose.yml", reviewInput)
	h.haveAll("web:1")
	realWriter(h)
	w := h.app.Write
	var path string
	h.app.Write = func(p *plan.Plan, o output.Options) ([]string, error) {
		s := &p.Services[0]
		s.PostUpFile = plan.PostUpName(s.PackageName)
		s.PostUp = "#!/bin/sh\n" + plan.PostUpHeader + "\n"
		path = h.write("nanos/"+s.PostUpFile, "#!/bin/sh\n# mine\n")
		return w(p, o)
	}
	code := h.run("convert", "--force")
	got, err := os.ReadFile(path)
	t.Logf("status %d stderr:\n%s", code, h.stderr)
	if err != nil || !strings.Contains(string(got), "# mine") {
		t.Errorf("script of the user replaced by %q %v", got, err)
	}
}

// the refusal must come before the observation for a parent that is a file too
func TestReviewParentIsAFile(t *testing.T) {
	h := newHarness(t)
	h.write("docker-compose.yml", reviewInput)
	h.write("nanos", "a file")
	h.haveAll("web:1")
	realWriter(h)
	code := h.run("convert", "-o", "nanos/x")
	if code != 1 || len(h.observed) != 0 {
		t.Errorf("status %d observed %d\n%s", code, len(h.observed), h.stderr)
	}
}

func TestReviewDanglingLink(t *testing.T) {
	h := newHarness(t)
	h.write("docker-compose.yml", reviewInput)
	if err := os.Symlink("missing", h.dir+"/nanos"); err != nil {
		t.Fatal(err)
	}
	h.haveAll("web:1")
	realWriter(h)
	code := h.run("convert")
	if code == 0 || len(h.observed) != 0 {
		t.Errorf("status %d observed %d\n%s", code, len(h.observed), h.stderr)
	}
}
