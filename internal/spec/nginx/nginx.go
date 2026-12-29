// Package nginx is the card of nginx: what the recipe of the package of the hub is read for when
// nginx did not start as one process, and the least volume it needs (docs/spec.md).
//
// The card only gives the data of the row single_process.nginx of hints/hub-tables.yaml. Reading
// the recipe stays in cmd, and writing the directives of the row into the configuration of the
// user stays in internal/gen: both work on the row of any program.
package nginx

import (
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

// ID is the name of the card.
const ID = "nginx"

// Row is the key of the row of the catalog that the card reads.
const Row = "single_process.nginx"

// program is the name of the program, which is also the key of its row.
const program = "nginx"

// Card is the card of nginx.
func Card() spec.Card {
	return spec.Card{
		ID:      ID,
		Family:  spec.Server,
		Section: Row,
		Rows:    []string{Row},
		Applies: spec.Matcher{Programs: []string{program}},
		Impl:    hubber{},
	}
}

type hubber struct{}

// HubStep gives the configuration paths and the least volume of the row when the program of the
// case is nginx, in any mix of upper and lower case, as the table is read.
func (hubber) HubStep(_ spec.Subject, hc spec.HubCase) (spec.HubOutcome, bool) {
	if strings.TrimSpace(hc.Program) != program {
		return spec.HubOutcome{}, false
	}
	sp, ok := hub.SingleProcessFor(program)
	if !ok {
		return spec.HubOutcome{}, false
	}
	return spec.HubOutcome{ConfigFiles: sp.ConfigPaths, MinVolume: sp.BaseVolumeSize, MinVolumeEvidence: sp.BaseVolumeEvidence}, true
}
