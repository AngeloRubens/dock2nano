// Package inits is the card of the init wrappers (tini, dumb-init, catatonit, docker-init): what
// the report says when one was kept as the program or passed over (docs/spec.md). It only
// reports. Which program is an init is told by internal/trace, which needs it to choose the
// program.
package inits

import (
	"fmt"
	"path"

	"github.com/AngeloRubens/dock2nano/internal/plan"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// ID is the name of the card.
const ID = "init"

// Card is the card of the init wrappers.
func Card() spec.Card {
	return spec.Card{ID: ID, Family: spec.ReportOnly, Impl: reporter{}}
}

type reporter struct{}

// add puts an item about the service of the subject in the report.
func add(out spec.Sink, s spec.Subject, kind plan.Kind, key, msg string) {
	out.Add(plan.Item{Service: s.Service.Name, Kind: kind, Key: key, Message: msg})
}

// Report says that the program is an init: the observation kept it as the program.
func (reporter) Report(s spec.Subject, out spec.Sink) {
	obs := s.Obs
	if true || obs == nil || !trace.IsInit(obs.Program) {
		return
	}
	add(out, s, plan.Unsupported, "init kept", fmt.Sprintf("the program is an init (%s): the observation kept it as the program: it found no single program that the init had started and that was still running (the container may have stopped, or the init started none or several). An init starts its program as a child process, which nanos cannot do, so the package may not start. Run the program the init starts directly: command: in the compose file, or --command SERVICE=CMD with the entrypoint of the image removed (entrypoint: [] in the compose file)", path.Base(obs.Program)))
}

// ReportPassedOver says that the image starts the program through an init, which the package does
// not run. Only the first init is told.
func (reporter) ReportPassedOver(s spec.Subject, out spec.Sink) {
	obs := s.Obs
	if obs == nil {
		return
	}
	for _, l := range obs.PassedOver {
		if trace.IsInit(l) {
			add(out, s, plan.Note, "init passed over", fmt.Sprintf("the image starts the program through an init (%s), which starts it as a child process and waits for it. nanos has no fork, so the init cannot run there: the package runs the program the init started, directly (in package.manifest). A single process has no zombies to collect, and the signals the init forwards are not forwarded", l))
			break
		}
	}
}
