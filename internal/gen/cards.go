package gen

import (
	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/spec/dotnet"
	"github.com/AngeloRubens/dock2nano/internal/spec/inits"
	"github.com/AngeloRubens/dock2nano/internal/spec/nodelaunchers"
	"github.com/AngeloRubens/dock2nano/internal/spec/supervisors"
)

// The report-only cards. Each is called at the place its items have in the report.
var (
	dotnetCard         = dotnet.Card().Impl.(spec.Reporter)
	launcherCard       = nodelaunchers.Card().Impl.(spec.Reporter)
	launcherPassedOver = nodelaunchers.Card().Impl.(spec.PassedOverReporter)
	launcherChildren   = nodelaunchers.Card().Impl.(spec.ChildReporter)
	supervisorCard     = supervisors.Card().Impl.(spec.Reporter)
	initCard           = inits.Card().Impl.(spec.Reporter)
	initPassedOver     = inits.Card().Impl.(spec.PassedOverReporter)
)

// subject is what a card is given after the observation of a service.
func subject(s *compose.Service, obs *observe.Result) spec.Subject {
	return spec.Subject{Service: s, Obs: obs}
}

// Add puts an item of a card in the report: the generator is a spec.Sink.
func (g *generator) Add(it plan.Item) { g.plan.Report = append(g.plan.Report, it) }

// report lets a card add its notes and tells whether it added one.
func (g *generator) report(c spec.Reporter, s *compose.Service, obs *observe.Result) bool {
	n := len(g.plan.Report)
	c.Report(subject(s, obs), g)
	return len(g.plan.Report) > n
}
