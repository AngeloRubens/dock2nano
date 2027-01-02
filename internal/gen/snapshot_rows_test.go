package gen

import (
	"fmt"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// Which programs have directives that the configuration of the user is given: the name is read in
// any mix of upper and lower case, and a row that only has a start mode is not one.
func TestSnapshotHubConfigRows(t *testing.T) {
	for i, program := range []string{"nginx", "NGINX", "httpd", "apache2", "gunicorn", "postgres", "server"} {
		u := hubWholeUse(hub.Exact, "1.0", "1.0")
		items, state := hubConfig(u, &observe.Result{Program: "/usr/sbin/" + program, Argv: []string{program}})
		if state != cfgNone {
			t.Errorf("%s: state %v", program, state)
		}
		snapItems(t, fmt.Sprintf("hubconf-row-%02d-%s", i, slug(program)), items)
	}
}
