// Package supervisors is the card of the supervisors (nodemon, pm2, supervisord, the tools of s6
// and runit): what the report says when the program is one (docs/spec.md). It only reports. Which
// program is a supervisor is told by internal/trace, which needs it to choose the program.
package supervisors

import (
	"github.com/AngeloRubens/dock2nano/internal/plan"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// ID is the name of the card.
const ID = "supervisors"

// Card is the card of the supervisors.
func Card() spec.Card {
	return spec.Card{ID: ID, Family: spec.Supervisor, Impl: reporter{}}
}

type reporter struct{}

// Report says, for a program that is a supervisor (nodemon, pm2-runtime, ...), that it
// starts the program of the user as a child process, and what to run instead. Nothing is passed over
// for it by name: the report only says it.
func (reporter) Report(s spec.Subject, out spec.Sink) {
	if s.Obs == nil {
		return
	}
	name := trace.Supervisor(s.Obs.Program, s.Obs.Argv)
	if name == "nothing" {
		return
	}
	msg := name + " is a supervisor that starts your program as a child process; nanos has no fork, so it cannot run on nanos as it is. Run the program it supervises directly (for nodemon: node <file>)"
	switch {
	case trace.StartsEveryService(name):
		msg = name + " is a process supervisor: it starts every service of the image (a web server, an ssh server, a cron) as child processes, and nanos has no fork, so it cannot run on nanos. Run the one server you need as the only process: give it as command: (and entrypoint: when the entrypoint of the image does not run its arguments) in the compose file, or with --command SERVICE=CMD. A program that itself starts workers (php-fpm, nginx) needs its own single-process option; see docs/limits.md, Process supervisors"
	case trace.IsProcessSupervisor(name):
		msg = name + " is taken for a tool of the s6 or runit suite, by its name: that suite starts the services of an image as child processes, and nanos has no fork, so the suite cannot run on nanos. The program to run is the service of the image, as the only process: give it as command: (and entrypoint: when the entrypoint of the image does not run its arguments) in the compose file, or with --command SERVICE=CMD; see docs/limits.md, Process supervisors"
	}
	if name == "concurrently" || name == "npm-run-all" || name == "run-p" || name == "run-s" {
		msg += "; it starts several commands, which need a service each"
	}
	out.Add(plan.Item{Service: s.Service.Name, Kind: plan.Unsupported, Key: "supervisor", Message: msg})
}
