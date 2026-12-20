package spec

import (
	"path"
	"slices"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// StartDeps are the two functions that ApplyStart needs and that live where spec cannot import:
// the quoting of a command (internal/trace) and the judgement of an entrypoint script, which reads
// the files observed in the container and the rules of the hub (internal/hub). The caller gives them.
type StartDeps struct {
	// Quote writes words as one line for a shell, and says false when that cannot be done safely.
	Quote func(words []string) (string, bool)
	// Replaceable says why the entrypoint of the image, whose name the row lists, may not be
	// replaced by the plan of program, or "" when it may. It is called only when the policy has to
	// decide that.
	Replaceable func(program string) string
}

// ApplyStart is the policy of the entrypoint and of the command of the start mode. It takes the
// plan that a row of the catalog gave for the service sv (whose image has the configuration img),
// decides what becomes of the entrypoint of the image, and sets the command or the entrypoint of
// sv. It returns true when sv was changed: the service is to be observed again.
//
// Quote and Replaceable of d are both required; when one is nil nothing is applied and Skipped
// says so (no panic).
//
// children is the number of child processes the observation saw. The plan is changed in place:
//
//   - Skipped is set when the plan cannot be applied (a command or an entrypoint of the user, an
//     entrypoint that was not measured, a command that cannot be written safely, or the reason
//     that Replaceable gives); a plan that came with Skipped set keeps its reason;
//   - EntrypointWas is set when the plan REPLACES the entrypoint of the image;
//   - ByOption is true on return only when no child process was seen (on entry it says that the
//     options of the observed command line themselves show several processes).
//
// Words is never changed: the report tells the whole command, also when the entrypoint of the
// image stays and receives only the part of it that follows.
//
// The rules, as they were written in cmd/convert.go:
//
//  1. The policy of the entrypoint runs only for a plan not skipped, with no command and no
//     entrypoint of the user, an entrypoint in the image, and a command of the kind Rewrite or
//     Replace (a plan that Added arguments has no measurement with an entrypoint).
//  2. If the words start with the words of the entrypoint (the base name of the first one
//     compared), the entrypoint stays and the command is what follows it.
//  3. Else if the base name of the entrypoint is in Entry.Stay, the entrypoint stays and receives
//     all the words.
//  4. Else if it is in Entry.Replace, the entrypoint is replaced by the words when Replaceable
//     allows it, and is skipped with its reason when not.
//  5. Else the plan is skipped.
//  6. At the end, in this order: a plan skipped stays skipped; a command of the user; an
//     entrypoint of the user or of the image that was not measured; a command that cannot be
//     quoted.
func ApplyStart(sv *compose.Service, img *docker.ImageConfig, p *StartPlan, children int, d StartDeps) bool {
	if d.Quote == nil || d.Replaceable == nil {
		// both are required: a missing one is a mistake of the caller, which the report shows
		p.Skipped = "internal error: ApplyStart was given no Quote or no Replaceable in StartDeps, so the plan was not applied"
		return false
	}
	var imgEntry []string
	if img != nil {
		imgEntry = img.Entrypoint
	}
	words := p.Words
	entryOK, replaceEntry := false, false
	if p.Skipped == "" && !sv.Command.IsSet() && !sv.Entrypoint.IsSet() && len(imgEntry) > 0 && p.Kind != Added && len(p.Words) > 0 {
		switch {
		case len(words) >= len(imgEntry) && path.Base(words[0]) == path.Base(imgEntry[0]) && slices.Equal(words[1:len(imgEntry)], imgEntry[1:]):
			words, entryOK = words[len(imgEntry):], true
		case slices.Contains(p.Entry.Stay, path.Base(imgEntry[0])):
			// the entrypoint of the image runs "$@": it stays and receives the whole command
			entryOK = true
		case slices.Contains(p.Entry.Replace, path.Base(imgEntry[0])):
			if why := d.Replaceable(p.Program); why != "" {
				p.Skipped = why
				break
			}
			replaceEntry = true
			p.EntrypointWas = slices.Clone(imgEntry)
		default:
			p.Skipped = "the service has an entrypoint in its image (" + strings.Join(imgEntry, " ") + ") and the observed command line does not start with it, so the command that follows it cannot be told, and the entrypoint is not one that the row replaces (" + strings.Join(p.Entry.Replace, ", ") + ") or keeps (" + strings.Join(p.Entry.Stay, ", ") + ")"
		}
	}
	quoted, quotable := d.Quote(words)
	switch {
	case p.Skipped != "":
	case sv.Command.IsSet():
		p.Skipped = "the service has a command (--command or command: of the file)"
	case sv.Entrypoint.IsSet() || (len(imgEntry) > 0 && !entryOK && !replaceEntry):
		p.Skipped = "the service has an entrypoint, which would receive the command, and that was not measured"
	case !quotable:
		p.Skipped = "the command cannot be written safely"
	}
	p.ByOption = p.ByOption && children == 0
	if p.Skipped != "" {
		return false
	}
	if replaceEntry {
		sv.Entrypoint = compose.Command{Shell: quoted, Set: true}
		return true
	}
	sv.Command = compose.Command{Shell: quoted, Set: true}
	return true
}
