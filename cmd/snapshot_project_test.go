package cmd

import (
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/goldentest"
)

// The project of three services (goldentest.ThreeServices). The scenarios with one service cannot see the
// order of the items of the report, the order of the packages or the way in which the ports are told apart.

func TestSnapshotThreeServices(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"default", nil},
		{"only web", []string{"--service", "web"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.write("compose.yaml", goldentest.ThreeServices)
			h.write("web.env", "FROM_FILE=1\nMODE=dev\n")
			h.haveAll("web:1", "cache:1", "db:1")
			h.snapshot(t, "project-three-services-"+slug(tc.name), 0, append([]string{"convert"}, tc.args...), nil)
		})
	}
}
