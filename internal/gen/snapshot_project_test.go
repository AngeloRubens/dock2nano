package gen

import (
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/goldentest"
)

// The same project as the snapshot of convert in cmd, given to Generate with one observation each.
func TestSnapshotThreeServices(t *testing.T) {
	p, err := compose.Parse([]byte(goldentest.ThreeServices))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{files: map[string]string{"/work/app/web.env": "FROM_FILE=1\nMODE=dev\n"}}
	in := newInput(f, p.Services...)
	in.Project = p
	snapGen(t, "project-three-services", in)
}

// Two services with environment and two env_file in conflict: the note of the environment (it needs two
// services) and the precedence of the files.
func TestSnapshotTwoServicesWithEnvironment(t *testing.T) {
	p, err := compose.Parse([]byte(goldentest.TwoServicesEnv))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{files: map[string]string{"/work/app/first.env": "KEY=from-first\nONLY_FIRST=1\nMODE=dev\n", "/work/app/second.env": "KEY=from-second\nONLY_SECOND=2\n"}}
	in := newInput(f, p.Services...)
	in.Project = p
	snapGen(t, "two-services-environment-and-two-env-files", in)
}
