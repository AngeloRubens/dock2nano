package cmd

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// A program that has a row of the table, observed with no command line at all (the observation could not
// read it): startModeStep must leave it alone, not index the empty command line.
func TestStartModeEmptyArgvOfAProgramWithARow(t *testing.T) {
	for _, program := range []string{"/usr/local/apache2/bin/httpd", "/usr/sbin/apache2", "/usr/local/sbin/haproxy", "/usr/local/bin/gunicorn"} {
		for name, argv := range map[string][]string{"empty": {}, "nil": nil} {
			t.Run(program+" "+name, func(t *testing.T) {
				img := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"x"}}
				h := replacedHarnessWith(t, img, program, argv, 3, "", nil)
				h.mustRun(0, "convert")
				if strings.Contains(h.stdout.String(), "start mode") {
					t.Errorf("the report has a start mode for a program with no command line:\n%s", h.stdout)
				}
				if len(h.observed) != 1 {
					t.Errorf("observations: %d, want 1", len(h.observed))
				}
			})
		}
	}
}
