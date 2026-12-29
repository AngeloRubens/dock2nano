package cmd

import (
	"context"
	"fmt"
	"os"
	"path"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/gen"
	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/spec/nginx"
	"github.com/AngeloRubens/dock2nano/internal/spec/postgres"
)

// hubCase is what the hub step knows about one observed service.
type hubCase struct {
	service *compose.Service

	// imageName is the name of the image, or "" for an image built here,
	// whose name is ours.
	imageName string

	// imageRef is the reference of the image, or "" for an image built here.
	imageRef string

	// env is the environment of the image, with the observed one after it.
	env []string

	// composeEnv is what the compose file gives the service (environment and
	// env_file), sorted by name; it wins over env in the note of a build used
	// whole. envUncertain says that reading it left something to report.
	composeEnv   []string
	envUncertain bool

	// wanted is the version the user runs, or "".
	wanted string

	// arch is amd64 or arm64.
	arch string
}

// hubStep consults the hub of ops packages for a service that was observed.
// The default is not to: the program is observed and started, and that is all.
// The hub is read only when the program did not start as one process (the
// container stopped, or the program started child processes), or when the
// program is in the table of builds that the hub holds and must be used whole.
// It never fails the conversion, except that the context ended: what the hub
// did or could not do is in si.HubItems, or in the skip reason of the service.
func (a *App) hubStep(ctx context.Context, o *options, rs *runState, s *compose.Service, image string, built bool, si *gen.ServiceInput) error {
	obs := si.Observed
	if obs == nil {
		return nil
	}
	// A stop with an error is not taken for a program that cannot run as one process when a
	// service it needs was not running: the stop may be that.
	miss := rs.missingDeps(s)
	held := len(miss) > 0
	if obs.StoppedEarly && obs.ExitCode != 0 {
		if held {
			msg := fmt.Sprintf("the container stopped with status %d while the services it needs (%s) were not running; the stop may be that", obs.ExitCode, strings.Join(miss, ", "))
			// said only when the hub would have been read for this stop
			stand := hub.ProgramName(obs.Program)
			if !built {
				stand = hub.ImageName(image)
			}
			if !o.noHub && a.Hub != nil && hubArch(si.Image) != "" && obs.Children == 0 && hub.MatchRequired(a.HubRequired, stand, obs.Program) == nil {
				msg += ", so the hub was not consulted for it"
			}
			obs.Warnings = append(obs.Warnings, msg)
		} else if up := rs.runningDeps(s); len(up) > 0 {
			obs.Warnings = append(obs.Warnings, fmt.Sprintf("the container stopped with status %d although the services it needs (%s) were running; the stop may be a problem of a dependency (credentials, a schema, a name) or of the configuration, not of the program", obs.ExitCode, strings.Join(up, ", ")))
		}
	}
	arch := hubArch(si.Image)
	if arch == "" {
		return nil
	}
	hc := hubCase{service: s, arch: arch}
	// the environment of the image first: the program may overwrite its own
	if si.Image != nil {
		hc.env = slices.Clone(si.Image.Env)
	}
	hc.env = append(hc.env, obs.Env...)
	if env, items := gen.ServiceEnv(s, rs.dir, a.valueLookup(), a.ReadFile); len(env) > 0 || len(items) > 0 {
		keys := make([]string, 0, len(env))
		for k := range env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			hc.composeEnv = append(hc.composeEnv, k+"="+env[k])
		}
		hc.envUncertain = len(items) > 0
	}
	stand := hub.ProgramName(obs.Program)
	if !built {
		hc.imageName, hc.imageRef = hub.ImageName(image), image
		stand = hc.imageName
	}
	hc.wanted = hc.wantedFor(stand)
	if row := hub.MatchRequired(a.HubRequired, stand, obs.Program); row != nil {
		return a.hubWhole(ctx, o, rs, hc, row, si)
	}
	why := hubTrigger(obs, held)
	if why == "" {
		return nil
	}
	return a.hubRecipe(ctx, o, rs, hc, why, si)
}

// wantedFor is the version the user runs, for a match by the name n. The tag
// of the image is the version of the program only when the match is by the
// name of the image; for a match by the name of the program (an image of the
// user, with a tag of its own) it is the variable of the environment.
func (hc hubCase) wantedFor(n string) string {
	if hc.imageName != "" && n == hc.imageName {
		return hub.ImageVersion(hc.imageRef, hc.env)
	}
	return hub.ImageVersion(n, hc.env)
}

// hubTrigger says why the program did not start as one process, or "" when
// it did. A stop with an error counts only when held is false, that is when no service the
// program needs was missing.
func hubTrigger(obs *observe.Result, held bool) string {
	switch {
	case obs.StoppedEarly && obs.ExitCode != 0 && !held:
		return fmt.Sprintf("the container stopped with status %d before the end of the observation", obs.ExitCode)
	case obs.Children > 0:
		return fmt.Sprintf("the program started %d %s (fork or clone) and nanos runs one process", obs.Children, plural(obs.Children))
	}
	return ""
}

func plural(n int) string {
	if n == 1 {
		return "child process"
	}
	return "child processes"
}

// hubArch is the architecture of the packages for the image, or "" when it is
// not one that ops knows.
func hubArch(img *docker.ImageConfig) string {
	if img == nil || img.Architecture == "" {
		if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
			return runtime.GOARCH
		}
		return ""
	}
	arch, err := packageArch(img.Architecture, img.Variant)
	if err != nil {
		return ""
	}
	return arch
}

func hubNote(service, key, msg string) plan.Item {
	return plan.Item{Service: service, Kind: plan.Note, Key: key, Message: msg}
}

// hubRecipe takes the recipe of the nearest package of the hub, for a program
// that did not start as one process.
func (a *App) hubRecipe(ctx context.Context, o *options, rs *runState, hc hubCase, why string, si *gen.ServiceInput) error {
	name := hc.service.Name
	if o.noHub {
		si.HubItems = append(si.HubItems, hubNote(name, "hub", "the hub of ops packages was not consulted because --no-hub is set, although "+why+"; nothing was taken from it"))
		return nil
	}
	if a.Hub == nil {
		return nil
	}
	obs := si.Observed
	pkgs, err := a.Hub.Manifest(ctx)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		si.HubItems = append(si.HubItems, hubNote(name, "hub", fmt.Sprintf("the hub of ops packages could not be read (%v) although %s; nothing was taken from it", err, why)))
		return nil
	}
	si.HubItems = append(si.HubItems, a.hubStale(rs, name)...)
	var pkg hub.Package
	level := hub.NotFound
	wanted := hc.wanted
	names := hub.Names(hc.imageName, obs.Program)
	for _, n := range names {
		w := hc.wantedFor(n)
		if p, l := hub.Select(pkgs, n, w, hc.arch); l != hub.NotFound {
			pkg, level, wanted = p, l, w
			break
		}
	}
	if level == hub.NotFound {
		si.HubItems = append(si.HubItems, hubNote(name, "hub", fmt.Sprintf("the hub of ops packages was consulted because %s, and has no package named %s for %s; nothing was taken from it", why, strings.Join(names, " or "), hc.arch)))
		return nil
	}
	subject := spec.Subject{Service: hc.service, Obs: obs}
	part, _ := hubPart(subject, spec.HubCase{Program: path.Base(obs.Program)})
	rec, err := a.Hub.FetchRecipe(ctx, pkg, part.ConfigFiles)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		si.HubItems = append(si.HubItems, hubNote(name, "hub", fmt.Sprintf("the package %s %s of the hub of ops packages could not be fetched or checked (%v) although %s; nothing was taken from it", pkg.Ref(), pkg.Version, err, why)))
		return nil
	}
	use := gen.HubUse{Service: name, Package: pkg, Level: level, Wanted: wanted, ImageEnv: hc.env, Why: why, Recipe: rec}
	si.HubItems = append(si.HubItems, gen.ApplyHubRecipe(use, obs)...)
	if part, ok := hubPart(subject, spec.HubCase{Program: path.Base(obs.Program)}); ok {
		si.MinVolume, si.MinVolumeEvidence = part.MinVolume, part.MinVolumeEvidence
	}
	return nil
}

// hubWhole uses a package of the hub whole, for a program of the table of
// required builds. Without the hub the service is not convertible, and the
// service is skipped with the reason.
func (a *App) hubWhole(ctx context.Context, o *options, rs *runState, hc hubCase, row *hub.Required, si *gen.ServiceInput) error {
	name := hc.service.Name
	obs := si.Observed
	program := path.Base(obs.Program)
	skip := func(why string) error {
		rs.late[name] = fmt.Sprintf("%s is in the table of builds that must be used whole (%s; %s); %s", program, strings.Join(row.Packages, ", "), row.Reason, why)
		return nil
	}
	if o.noHub {
		return skip("--no-hub turns the hub off, so it cannot be converted")
	}
	if a.Hub == nil {
		return skip("no hub client is available, so it cannot be converted")
	}
	pkgs, err := a.Hub.Manifest(ctx)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		return skip(fmt.Sprintf("the hub could not be read (%v), so it cannot be converted", err))
	}
	si.HubItems = append(si.HubItems, a.hubStale(rs, name)...)
	pkg, level := hub.SelectFrom(row.Candidates(pkgs, hc.arch), hc.wanted)
	if level == hub.NotFound {
		return skip("the hub has none of those packages for " + hc.arch + ", so it cannot be converted")
	}
	dest, err := a.mkdirTemp()
	if err != nil {
		return skip(fmt.Sprintf("a directory for the package could not be made (%v)", err))
	}
	rec, err := a.Hub.FetchWhole(ctx, pkg, dest)
	if err != nil {
		a.RemoveAll(dest)
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		return skip(fmt.Sprintf("the package %s %s could not be fetched or checked (%v), so it cannot be converted", pkg.Ref(), pkg.Version, err))
	}
	if err := a.RemoveAll(obs.Sysroot); err != nil {
		fmt.Fprintf(a.Stderr, "%s: warning: the directory of the observed files %s could not be removed (%v); it is tried again at the end\n", name, obs.Sysroot, err)
		rs.undeleted = append(rs.undeleted, obs.Sysroot)
	}
	obs.Sysroot = dest
	si.HubWhole = true
	if len(rs.cmdNotes[name]) > 0 {
		si.HubItems = append(si.HubItems, hubNote(name, "command", "the package of the hub does not run the command of --command"))
	}
	si.HubRestartNote = row.RestartNote
	part, _ := hubPart(spec.Subject{Service: hc.service, Obs: obs}, spec.HubCase{Program: program, PasswordFileEnv: row.PasswordFileEnv, ComposeEnv: append(slices.Clone(hc.env), hc.composeEnv...), Dir: rs.dir})
	use := gen.HubUse{Service: name, Package: pkg, Level: level, Wanted: hc.wanted, ImageEnv: hc.env, ComposeEnv: hc.composeEnv, EnvUncertain: hc.envUncertain, Why: row.Reason, EntrypointNote: row.EntrypointNote, Superuser: row.Superusers[pkg.Ref()], PackageFacts: row.PackageFacts[pkg.Ref()], PostUpScript: row.PostUpScript, PasswordEnv: row.PasswordEnv, PasswordFileEnv: row.PasswordFileEnv, PasswordFile: part.PasswordFile, Recipe: rec}
	si.HubItems = append(si.HubItems, gen.ApplyHubWhole(use, obs)...)
	si.PostUpUse = &use
	return nil
}

// mkdirTemp makes the directory that a package of the hub is written to.
func (a *App) mkdirTemp() (string, error) {
	if a.MkdirTemp != nil {
		return a.MkdirTemp("", ToolName+"-hub-")
	}
	return os.MkdirTemp("", ToolName+"-hub-")
}

// hubStale says, when the list of the hub is an old copy from disk, which copy
// and why.
func (a *App) hubStale(rs *runState, service string) []plan.Item {
	when, cause := a.Hub.Stale()
	if when.IsZero() || rs.staleSaid {
		return nil
	}
	rs.staleSaid = true
	return []plan.Item{hubNote(service, "hub", fmt.Sprintf("the list of the hub is a copy of %s, because the hub could not be read (%v)", when.UTC().Format("2006-01-02"), cause))}
}

// hubCards are the cards that have a part in the hub step: postgres for a build used whole whose
// row has a file of the password, nginx for the recipe of its own program.
var hubCards = []spec.Card{postgres.Card(), nginx.Card()}

// hubPart is what the first card of hubCards that the case belongs to gives the hub step.
func hubPart(s spec.Subject, hc spec.HubCase) (spec.HubOutcome, bool) {
	for _, h := range spec.Implementing[spec.Hubber](hubCards) {
		if out, ok := h.HubStep(s, hc); ok {
			return out, true
		}
	}
	return spec.HubOutcome{}, false
}
