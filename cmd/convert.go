package cmd

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/catalog"
	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
	"github.com/AngeloRubens/dock2nano/internal/gen"
	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/interp"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/output"
	"github.com/AngeloRubens/dock2nano/internal/plan"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// opsDNSPackage is the package that "ops compose" needs once on the machine.
const opsDNSPackage = "eyberg/ops-dns:0.0.1"

// convert runs the whole conversion. It returns the exit status for a run
// that finished, and an error for one that did not.
func (a *App) convert(ctx context.Context, o *options) (int, error) {
	wd, err := a.Getwd()
	if err != nil {
		return 0, err
	}
	if !filepath.IsAbs(wd) {
		return 0, fmt.Errorf("the current directory %q is not an absolute path", wd)
	}
	project, dir, err := a.load(o, wd)
	if err != nil {
		return 0, err
	}
	only, err := selection(project, o.services)
	if err != nil {
		return 0, err
	}
	if err := a.interpolateMounts(project, only); err != nil {
		return 0, err
	}
	hostNotes, err := checkExerciseHosts(project, o.exerciseHosts, only, o.exercise)
	if err != nil {
		return 0, err
	}
	extra, err := applyWith(project, o.with, only)
	if err != nil {
		return 0, err
	}
	for _, m := range extra {
		fmt.Fprintln(a.Stderr, m)
	}
	cmdNotes, err := applyCommands(project, o.commands, only, a.valueLookup())
	if err != nil {
		return 0, err
	}
	for _, c := range o.commands {
		for _, m := range cmdNotes[c.service] {
			fmt.Fprintf(a.Stderr, "%s: %s\n", c.service, m)
		}
	}
	hostNotesByService := map[string][]string{}
	for _, n := range hostNotes {
		fmt.Fprintln(a.Stderr, n.text)
		hostNotesByService[n.service] = append(hostNotesByService[n.service], n.text)
	}
	ordered, err := dependencyOrder(project)
	if err != nil {
		return 0, err
	}

	if project.Name == "" {
		project.Name = projectNameOf(dir)
	}

	// The package names are checked before anything is built or run.
	var converted []string
	skipped := map[string]string{}
	for _, s := range ordered {
		if reason := notConverted(s, only); reason != "" {
			if reason == "has no image and no build" && len(a.imageUnset[s.Name]) > 0 {
				return 0, fmt.Errorf("service %s: %w", s.Name, a.imageUnsetError(s.Name))
			}
			skipped[s.Name] = reason
			continue
		}
		converted = append(converted, s.Name)
	}
	var taken []string
	pkgOf := map[string]string{}
	if len(converted) > 0 {
		pkgOf, _, err = gen.PackageNames(project, converted)
		if err != nil {
			return 0, err
		}
		// a service that is not converted (not selected, a profile, no replicas, no image) is a name
		// a peer may still use: its package name is the one the generator would give
		all := make([]string, 0, len(ordered))
		for _, s := range ordered {
			all = append(all, s.Name)
			if _, ok := pkgOf[s.Name]; !ok {
				pkgOf[s.Name] = gen.PackageName(s.Name)
			}
		}
		taken = takenNames(all, pkgOf)
	}

	// One network for the whole run: the service under observation and the
	// services it depends on reach each other by the names of the file, as they
	// do with docker compose. It is removed however the run ends.
	rs := &runState{effImg: map[string]*docker.ImageConfig{}, startMode: map[string]*gen.StartMode{}, twinNotes: map[string][]string{}, dir: dir, noWith: o.noWith, cmdNotes: cmdNotes, hostNotes: hostNotesByService, retried: map[string]bool{}, hubArgs: map[string]hubArgs{}, extra: map[string][]string{}, firstUp: map[string][]string{}, crashed: map[string]bool{}, firstImg: map[string]builtImage{}, stopped: map[string]bool{}, ordered: ordered, skipped: skipped, starts: map[string]observe.StartOptions{}, running: map[string]Stopper{}, noted: map[string][]string{}, served: map[string][]string{}, failed: map[string]string{}, late: map[string]string{}}
	rs.taken = taken
	rs.pkgOf = pkgOf
	// The copies of the binds are removed however the run ends, after the
	// containers that use them are stopped.
	defer rs.removeCopies(a)
	rs.rwSources = rwSources(ordered, skipped, dir)
	if len(converted) > 0 {
		name, err := networkName()
		if err != nil {
			return 0, err
		}
		if err := a.Docker.NetworkCreate(ctx, name, "dock2nano=1"); err != nil {
			// Docker may have made the network even though the call failed (a
			// cancelled context): remove it, best effort.
			cctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
			defer cancel()
			a.Docker.NetworkRemove(cctx, name)
			return 0, fmt.Errorf("creating the docker network %s: %w", name, err)
		}
		rs.network = name
		defer func() {
			cctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
			defer cancel()
			if err := a.Docker.NetworkRemove(cctx, name); err != nil {
				fmt.Fprintf(a.Stderr, "%s: warning: the docker network %s is not removed: %v\n", ToolName, name, err)
			}
		}()
		// registered after the removal of the network, so it runs before it
		defer rs.stopAll(a)
	}

	inputs := map[string]gen.ServiceInput{}
	var sysroots []string
	defer func() {
		for _, s := range append(sysroots, rs.undeleted...) {
			if err := a.RemoveAll(s); err != nil {
				fmt.Fprintf(a.Stderr, "%s: warning: the directory %s could not be removed (%v)\n", ToolName, s, err)
			}
		}
	}()
	arch, archOwner := "", ""
	checkArch := func(name string, si gen.ServiceInput) error {
		if si.Image == nil || si.Image.Architecture == "" {
			return nil
		}
		ia, err := packageArch(si.Image.Architecture, si.Image.Variant)
		if err != nil {
			return fmt.Errorf("service %s: %w", name, err)
		}
		if arch == "" {
			arch, archOwner = ia, name
		} else if ia != arch {
			return fmt.Errorf("the images of the services %s (%s) and %s (%s) have different architectures; one run converts one architecture", archOwner, arch, name, ia)
		}
		return nil
	}
	for _, s := range ordered {
		if _, no := skipped[s.Name]; no {
			continue
		}
		si, err := a.prepare(ctx, o, project, dir, s, rs)
		if si.Observed != nil && si.Observed.Sysroot != "" {
			sysroots = append(sysroots, si.Observed.Sysroot)
		}
		if err != nil {
			return 0, fmt.Errorf("service %s: %w", s.Name, err)
		}
		if err := checkArch(s.Name, si); err != nil {
			return 0, err
		}
		inputs[s.Name] = si
	}

	// A service that stopped with an error while none of the others ran with it, and that the file
	// does not make depend on any, is observed once more with some of the others running. The file
	// and the compose.yaml are not changed by it: when the second observation does not stop, the
	// report suggests the depends_on to write.
	// hubKeep is the hub step for a service whose first observation stands. A package of the hub
	// that replaces the directory of the observation (a build that must be used whole) is a new
	// directory: it is tracked, so that it is removed with the others.
	hubKeep := func(s *compose.Service, image string, built bool, first *gen.ServiceInput) error {
		old := ""
		if first.Observed != nil {
			old = first.Observed.Sysroot
		}
		err := a.hubStep(ctx, o, rs, s, image, built, first)
		if first.Observed != nil && first.Observed.Sysroot != old {
			sysroots = slices.DeleteFunc(sysroots, func(p string) bool { return p == old })
			if first.Observed.Sysroot != "" {
				sysroots = append(sysroots, first.Observed.Sysroot)
			}
		}
		return err
	}
	for _, name := range rs.retry {
		s := project.Service(name)
		first := inputs[name]
		ha := rs.hubArgs[name]
		// a container of this service that was started for a dependent, or that has stopped since,
		// is stopped: a second container of the same name would share its name on the network
		stoppedOwn := rs.running[name] != nil
		cands := rs.pickCandidates(rs.candidates(s, true))
		if len(cands) == 0 {
			// none of the others could run with it: the stop stands, and the hub is read as it
			// is for a service that needs nobody
			if err := hubKeep(s, ha.image, ha.built, &first); err != nil {
				return 0, fmt.Errorf("service %s: %w", name, err)
			}
			inputs[name] = first
			continue
		}
		status := first.Observed.ExitCode
		if stoppedOwn && !rs.stopOne(a, name) {
			// the old container may still hold the name of the service on the network
			msg := fmt.Sprintf("it stopped with status %d; it is not observed again because its container, started for another service, could not be stopped and may still hold the name %s on the network", status, name)
			fmt.Fprintf(a.Stderr, "%s: warning: %s\n", name, msg)
			first.Observed.Warnings = append(first.Observed.Warnings, msg)
			if err := hubKeep(s, ha.image, ha.built, &first); err != nil {
				return 0, fmt.Errorf("service %s: %w", name, err)
			}
			inputs[name] = first
			continue
		}
		rs.extra[name] = cands
		rs.retried[name] = true
		with := "them"
		if len(cands) == 1 {
			with = "it"
		}
		fmt.Fprintf(a.Stderr, "%s: it stopped with status %d while %s did not run; observing it again with %s running (--no-with turns this off)\n", name, status, strings.Join(cands, ", "), with)
		binds := rs.resetBinds(a, project, dir, s)
		before := rs.firstUp[name]
		si, err := a.prepare(ctx, o, project, dir, s, rs)
		if si.Observed != nil && si.Observed.Sysroot != "" {
			sysroots = append(sysroots, si.Observed.Sysroot)
		}
		all := rs.extraList(s)
		delete(rs.extra, name)
		if err != nil {
			if ctx.Err() != nil {
				return 0, fmt.Errorf("service %s: %w", name, err)
			}
			// the first observation stands
			msg := fmt.Sprintf("it was observed once more with %s running, which failed (%v); this is the first observation, which stopped with status %d", strings.Join(cands, ", "), err, status)
			fmt.Fprintf(a.Stderr, "%s: warning: %s\n", name, msg)
			first.Observed.Warnings = append(first.Observed.Warnings, msg)
			if err := hubKeep(s, ha.image, ha.built, &first); err != nil {
				return 0, fmt.Errorf("service %s: %w", name, err)
			}
			inputs[name] = first
			continue
		}
		if first.Observed.Sysroot != "" {
			a.RemoveAll(first.Observed.Sysroot)
			sysroots = slices.DeleteFunc(sysroots, func(p string) bool { return p == first.Observed.Sysroot })
		}
		if err := checkArch(name, si); err != nil {
			return 0, err
		}
		file := project.File
		if file == "" {
			file = "the compose file"
		}
		var ran, notRan []string
		for _, c := range all {
			if rs.up(c) {
				// what was up already is no new evidence
				if !slices.Contains(before, c) {
					ran = append(ran, c)
				}
			} else {
				why := rs.whyNotStarted(c)
				if why == "" {
					why = "it stopped while the observation ran"
				}
				notRan = append(notRan, fmt.Sprintf("%s (%s)", c, why))
			}
		}
		// what else ran during the second observation: started for the others since the first one
		var also []string
		for _, n := range rs.upNames() {
			if n != name && !slices.Contains(before, n) && !slices.Contains(all, n) && !slices.Contains(rs.closure(s), n) {
				also = append(also, n)
			}
		}
		if si.Observed != nil {
			w := &si.Observed.Warnings
			*w = append(*w, retryBindNotes(si, binds)...)
			if len(notRan) > 0 {
				*w = append(*w, "these services were meant to run beside it for the second observation and did not: "+strings.Join(notRan, "; "))
			}
			if len(also) > 0 {
				*w = append(*w, "also running during the second observation, started for the observation of other services: "+strings.Join(also, ", "))
			}
			// what the first observation had beside it
			phrase := "observed alone"
			if len(before) > 0 {
				phrase = "observed with no new service beside it"
			}
			still := si.Observed.StoppedEarly && si.Observed.ExitCode != 0
			switch {
			case len(ran) == 0 && !still:
				*w = append(*w, fmt.Sprintf("it stopped with status %d the first time and did not stop the second time, although none of the other services could run beside it; nothing is concluded from it", status))
			case len(ran) == 0:
				*w = append(*w, fmt.Sprintf("%s, it stopped with status %d; none of the other services could run beside it, so the second observation shows nothing new", phrase, status))
			case still:
				*w = append(*w, fmt.Sprintf("%s, it stopped with status %d; with %s running it stopped with status %d as well; nothing is concluded from it", phrase, status, strings.Join(ran, ", "), si.Observed.ExitCode))
			default:
				list := strings.Join(ran, ", ")
				var msg string
				if len(ran) == 1 {
					msg = fmt.Sprintf("%s, it stopped with status %d; with %s running it did not stop with an error in %d seconds; if %s needs it, add it to depends_on of %s in %s (nothing was changed in the output for it)", phrase, status, list, o.seconds, name, name, file)
				} else {
					msg = fmt.Sprintf("%s, it stopped with status %d; with %s running it did not stop with an error in %d seconds; one or more of them may be needed: if so, add them to depends_on of %s in %s; the tool did not tell which one (nothing was changed in the output for it)", phrase, status, list, o.seconds, name, file)
				}
				si.HubItems = append(si.HubItems, plan.Item{Service: name, Kind: plan.Note, Key: "depends_on", Message: msg})
			}
		}
		// what was observed before the second observation of this service did not have it
		for other, osi := range inputs {
			if other == name || osi.Observed == nil {
				continue
			}
			if x := project.Service(other); x != nil && slices.Contains(rs.closure(x), name) {
				if slices.Contains(rs.served[name], other) {
					osi.Observed.Warnings = append(osi.Observed.Warnings, fmt.Sprintf("it was observed with the container of %s started from the file; %s was observed once more later, with other services running", name, name))
				} else {
					osi.Observed.Warnings = append(osi.Observed.Warnings, fmt.Sprintf("it was observed without %s (%s did not start); %s was observed once more later, with other services running", name, name, name))
				}
			}
		}
		inputs[name] = si
	}

	// The package of a service holds its files as they were at the end of its own observation. What
	// the services observed beside it did to it afterwards (a schema, rows, files) is not in it.
	for name, by := range rs.served {
		if si, ok := inputs[name]; ok && si.Observed != nil && !si.HubWhole {
			si.Observed.Warnings = append(si.Observed.Warnings, fmt.Sprintf("%s"+observe.NoteObservedBeside+"what %s wrote into it (tables, rows, files) is not in this package, which holds the files as they were at the end of its own observation", strings.Join(by, ", "), strings.Join(by, ", ")))
		}
	}

	for name, why := range rs.late {
		if len(cmdNotes[name]) > 0 {
			why += "; its command was replaced by --command for the observation, and the package of the hub does not run it"
		}
		skipped[name] = why
	}
	in := gen.Input{Project: project, Dir: dir, Services: inputs, Skipped: skipped, Arch: arch, ShortNames: o.shortNames, ToolName: ToolName}
	in.HostEnv = a.valueLookup()
	in.ReadFile = a.ReadFile
	in.Stat = a.Stat
	p, err := a.Generate(in)
	if err != nil {
		if p != nil {
			fmt.Fprint(a.Stdout, gen.Render(p.Report))
		}
		return 0, err
	}
	composePath := o.out
	if !filepath.IsAbs(composePath) {
		composePath = filepath.Join(wd, composePath)
	}
	composePath = filepath.Join(composePath, "compose.yaml")
	home := a.opsHome(o, wd)
	written, err := a.Write(p, output.Options{OpsHome: home, ComposePath: composePath, Force: o.force})
	if err != nil {
		fmt.Fprint(a.Stdout, gen.Render(p.Report))
		return 0, err
	}

	fmt.Fprint(a.Stdout, gen.Render(p.Report))
	fmt.Fprintln(a.Stdout)
	fmt.Fprintln(a.Stdout, "Written:")
	var olds []string
	for _, w := range written {
		if strings.HasPrefix(w, output.RemovedPrefix) || strings.HasPrefix(w, output.KeptPrefix) {
			olds = append(olds, w)
			continue
		}
		fmt.Fprintf(a.Stdout, "  %s\n", w)
	}
	if len(olds) > 0 {
		fmt.Fprintln(a.Stdout, "Scripts of an earlier run:")
		for _, w := range olds {
			fmt.Fprintf(a.Stdout, "  %s\n", w)
		}
	}
	a.nextSteps(home, composePath, p.Services)

	if o.strict {
		n := 0
		for _, it := range p.Report {
			if it.Kind == plan.Unsupported {
				n++
			}
		}
		if n > 0 {
			fmt.Fprintf(a.Stderr, "%s: --strict: the report has %d unsupported item(s)\n", ToolName, n)
			return 2, nil
		}
	}
	return 0, nil
}

// opsHome is the OPS_HOME given to the writer: the flag, else the variable,
// else the home folder of the user, made absolute against wd. Empty leaves the
// choice to the writer.
func (a *App) opsHome(o *options, wd string) string {
	h := o.opsHome
	if h == "" {
		if v, ok := a.LookupEnv("OPS_HOME"); ok && v != "" {
			h = v
		}
	}
	if h == "" && a.UserHomeDir != nil {
		if d, err := a.UserHomeDir(); err == nil {
			h = d
		}
	}
	if h == "" {
		return ""
	}
	return absPath(wd, h)
}

// packageArch is the architecture of the packages for an image: docker's
// spelling mapped to the two that ops knows. arm64 with any variant (v8) is
// fine; 32-bit arm and the rest are errors.
func packageArch(arch, variant string) (string, error) {
	switch arch {
	case "amd64", "x86_64":
		return "amd64", nil
	case "arm64", "aarch64":
		return "arm64", nil
	}
	name := arch
	if variant != "" {
		name += "/" + variant
	}
	return "", fmt.Errorf("the architecture %s of the image is not supported; nanos packages are amd64 or arm64", name)
}

// notConverted returns why a service is not converted, or "" when it is.
func notConverted(s *compose.Service, only map[string]bool) string {
	switch {
	case only != nil && !only[s.Name]:
		return "not selected with --service"
	case len(s.Profiles) > 0:
		return "has profiles (" + strings.Join(s.Profiles, ", ") + ")"
	case s.Replicas != nil && *s.Replicas == 0:
		return "has 0 replicas"
	case s.Image == "" && s.Build == nil:
		return "has no image and no build"
	}
	return ""
}

// projectNameOf is the project name when the file gives none: the folder of
// the compose file.
func projectNameOf(dir string) string {
	base := filepath.Base(dir)
	if base == "." || base == string(filepath.Separator) || base == "" {
		return "project"
	}
	return base
}

// nextSteps prints what to run to start the result. The second command is the
// form that the e2e job runs: ops compose creates network interfaces and
// starts qemu, so it needs root, and root needs the OPS_HOME and the PATH of
// the user. home and composePath are absolute.
func (a *App) nextSteps(home, composePath string, services []plan.Service) {
	prefix := ""
	if home != "" {
		prefix = "OPS_HOME=" + shellQuote(home) + " "
	}
	fmt.Fprintln(a.Stdout)
	fmt.Fprintln(a.Stdout, "Next steps:")
	fmt.Fprintf(a.Stdout, "  %sops pkg get %s    (once, if you do not have it yet)\n", prefix, opsDNSPackage)
	fmt.Fprintf(a.Stdout, "  sudo env %sPATH=\"$PATH\" ops compose up -f %s\n", prefix, shellQuote(composePath))
	// ops compose does not run these: the user does, once the instances are up
	for _, s := range services {
		if s.PostUp == "" {
			continue
		}
		script := filepath.Join(filepath.Dir(composePath), s.PostUpFile)
		keep := "PGHOST,POSTUP_TRIES"
		if len(s.PostUpPreserve) > 0 {
			keep = strings.Join(s.PostUpPreserve, ",")
		}
		// the instance is named after the package, not after the compose service
		instance := strings.TrimSuffix(strings.TrimPrefix(s.PostUpFile, "post-up-"), ".sh")
		fmt.Fprintf(a.Stdout, "  then, once %s is up: sudo --preserve-env=%s env %sPATH=\"$PATH\" sh %s    (ops compose does not run it; see the report for what it creates; sudo and OPS_HOME are for ops instance list and logs, and --preserve-env keeps the variables that the script reads, names only; export them first. Without root, give the address of the instance as its argument)\n", instance, keep, prefix, shellQuote(script))
	}
}

// shellQuote quotes s for a POSIX shell when it needs it.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-./:=+,@%") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// load reads the compose file, or makes a project of one service for
// --dockerfile. dir is the directory that relative paths are resolved against.
func (a *App) load(o *options, wd string) (*compose.Project, string, error) {
	if o.dockerfile != "" {
		return a.dockerfileProject(o, wd)
	}
	path := o.file
	if path == "" {
		for _, n := range composeNames {
			if _, err := a.Stat(filepath.Join(wd, n)); err == nil {
				path = n
				break
			}
		}
		if path == "" {
			return nil, "", fmt.Errorf("no compose file in %s (looked for %s); use -f or --dockerfile", wd, strings.Join(composeNames, ", "))
		}
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(wd, path)
	}
	project, err := compose.ParseFile(path)
	if err != nil {
		return nil, "", err
	}
	a.composeEnv = a.composeLookup(filepath.Dir(path))
	if err := a.interpolateBuilds(project); err != nil {
		return nil, "", err
	}
	if err := a.interpolateImages(project); err != nil {
		return nil, "", err
	}
	return project, filepath.Dir(path), nil
}

// dockerfileProject is the project for --dockerfile: one service built from
// that file.
func (a *App) dockerfileProject(o *options, wd string) (*compose.Project, string, error) {
	df := absPath(wd, o.dockerfile)
	ctxDir := filepath.Dir(df)
	if o.context != "" {
		ctxDir = absPath(wd, o.context)
	}
	name := o.name
	if name == "" {
		name = sanitizeName(filepath.Base(ctxDir))
		if strings.Trim(name, "-._") == "" {
			name = "app"
		}
	}
	a.composeEnv = nil
	a.imageUnset = nil
	b := &compose.Build{Context: ctxDir, Dockerfile: df}
	for _, ba := range o.buildArgs {
		// the value is given as it is: $ is escaped so that it is not read as a variable
		b.Args = append(b.Args, compose.EnvVar{Name: ba.name, Value: strings.ReplaceAll(ba.value, "$", "$$"), Set: true})
	}
	s := &compose.Service{Name: name, Build: b}
	return &compose.Project{Name: name, Services: []*compose.Service{s}}, wd, nil
}

func absPath(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(base, p)
}

// sanitizeName lower-cases s and turns every character outside [a-z0-9_.-]
// into '-'.
func sanitizeName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '.', r == '-':
			return r
		case r >= 'A' && r <= 'Z':
			return r - 'A' + 'a'
		}
		return '-'
	}, s)
}

// selection returns the set of services named by --service, or nil for all.
func selection(p *compose.Project, names []string) (map[string]bool, error) {
	if len(names) == 0 {
		return nil, nil
	}
	only := map[string]bool{}
	for _, n := range names {
		if p.Service(n) == nil {
			return nil, fmt.Errorf("--service %s: the file has no such service", n)
		}
		only[n] = true
	}
	return only, nil
}

// applyWith adds a depends_on on each service of --with to every other service that the service
// does not itself need (that would be a cycle), so that it is prepared, started for their
// observation and listed before them. It returns a line to say for each service that got one.
func applyWith(p *compose.Project, with []string, only map[string]bool) ([]string, error) {
	var out []string
	for _, w := range with {
		x := p.Service(w)
		if x == nil {
			return nil, fmt.Errorf("--with %s: the file has no such service", w)
		}
		if only != nil && !only[w] {
			return nil, fmt.Errorf("--with %s: the service is not one of those chosen with --service", w)
		}
		// what x needs, directly or not, cannot need x
		needs := map[string]bool{}
		var visit func(name string)
		visit = func(name string) {
			if s := p.Service(name); s != nil {
				for _, d := range s.DependsOn {
					if !needs[d.Service] {
						needs[d.Service] = true
						visit(d.Service)
					}
				}
			}
		}
		visit(w)
		for _, s := range p.Services {
			if s.Name == w || needs[s.Name] {
				continue
			}
			already := false
			for _, d := range s.DependsOn {
				if d.Service == w {
					already = true
				}
			}
			if already {
				continue
			}
			s.DependsOn = append(s.DependsOn, compose.Dependency{Service: w, Condition: "service_started"})
			out = append(out, fmt.Sprintf("%s: %s is started with it for the observation (--with %s)", s.Name, w, w))
		}
	}
	return out, nil
}

// applyCommands replaces the command of each service named by --command with the value, read as
// a command given as a string in the file (shell form). The entrypoint is not touched. It returns
// the lines of the report for each service that got one. Every override is checked first (the
// service is there, chosen and converted, and the value reads: interpolation, quotes) and only
// then applied, so that an error leaves the project as it was. The notes name the program and the
// number of arguments, not the arguments: they may hold a secret.
func applyCommands(p *compose.Project, cmds []commandOverride, only map[string]bool, lookup func(string) (string, bool)) (map[string][]string, error) {
	if lookup == nil {
		lookup = func(string) (string, bool) { return "", false }
	}
	newWords := make([][]string, len(cmds))
	for i, c := range cmds {
		s := p.Service(c.service)
		if s == nil {
			var known []string
			for _, x := range p.Services {
				known = append(known, x.Name)
			}
			return nil, fmt.Errorf("--command %s: the file has no such service (services: %s)", c.service, strings.Join(known, ", "))
		}
		if only != nil && !only[c.service] {
			return nil, fmt.Errorf("--command %s: the service is not one of those chosen with --service", c.service)
		}
		if why := notConverted(s, only); why != "" {
			return nil, fmt.Errorf("--command %s: the service is not converted (%s), so its command is not used", c.service, why)
		}
		// the same reading of the value as the one that starts the observation
		_, w, err := gen.EffectiveCommand(&compose.Service{Command: compose.Command{Shell: c.command, Set: true}}, nil, lookup)
		if err != nil {
			return nil, fmt.Errorf("--command %s: %w", c.service, err)
		}
		newWords[i] = w
	}
	out := map[string][]string{}
	for i, c := range cmds {
		s := p.Service(c.service)
		old := "none (the command of the image)"
		if s.Command.IsSet() {
			old = describeCommand(s.Command)
		}
		s.Command = compose.Command{Shell: c.command, Set: true}
		out[c.service] = append(out[c.service], fmt.Sprintf("command of service %s replaced by --command, from %s to %s; the output was observed with this command and must be reviewed (the file is not changed)", c.service, old, describeWords(newWords[i])))
		if s.Entrypoint.IsSet() && (s.Entrypoint.Shell != "" || len(s.Entrypoint.Exec) > 0) {
			out[c.service] = append(out[c.service], fmt.Sprintf("service %s has an entrypoint (%s): it still runs and receives the command of --command as its arguments, as docker does", c.service, describeCommand(s.Entrypoint)))
		}
	}
	return out, nil
}

// describeCommand writes a command of the file as the program and the number of arguments, not
// the arguments themselves, which may hold a secret. A string is cut at blanks for this; it is
// not interpolated.
func describeCommand(c compose.Command) string {
	if c.Shell != "" {
		return describeWords(strings.Fields(c.Shell))
	}
	return describeWords(c.Exec)
}

// describeWords writes a command line as its program and the number of arguments.
func describeWords(w []string) string {
	switch len(w) {
	case 0:
		return "empty (clears the command of the image)"
	case 2:
		return fmt.Sprintf("%q with 1 argument", w[0])
	}
	return fmt.Sprintf("%q with %d arguments", w[0], len(w)-1)
}

// dependencyOrder sorts the services by depends_on, keeping the file order
// for ties. internal/gen has the same sort (its unexported order function): the two are copies
// of each other, so a change here goes there too.
func dependencyOrder(p *compose.Project) ([]*compose.Service, error) {
	for _, s := range p.Services {
		for _, d := range s.DependsOn {
			if p.Service(d.Service) == nil {
				return nil, fmt.Errorf("service %q depends_on %q, which is not a service of the file", s.Name, d.Service)
			}
		}
	}
	placed := map[string]bool{}
	var out []*compose.Service
	for len(out) < len(p.Services) {
		var next *compose.Service
		for _, s := range p.Services {
			if placed[s.Name] {
				continue
			}
			ready := true
			for _, d := range s.DependsOn {
				if !placed[d.Service] {
					ready = false
				}
			}
			if ready {
				next = s
				break
			}
		}
		if next == nil {
			var left []string
			for _, s := range p.Services {
				if !placed[s.Name] {
					left = append(left, s.Name)
				}
			}
			return nil, fmt.Errorf("depends_on forms a cycle among or behind the services %s", strings.Join(left, ", "))
		}
		placed[next.Name] = true
		out = append(out, next)
	}
	return out, nil
}

// takenNames lists, lower-cased and once each, the names the services answer to: the service name
// and its package name. It is called with every service of the project, converted or not.
func takenNames(all []string, pkgOf map[string]string) []string {
	var out []string
	for _, name := range all {
		for _, n := range []string{name, pkgOf[name]} {
			n = strings.ToLower(n)
			if n != "" && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

// prepare gets the image of one service, inspects it and observes it. The
// returned input holds the observation even when the error is not nil, so that
// the caller can remove its sysroot.
func (a *App) prepare(ctx context.Context, o *options, p *compose.Project, dir string, s *compose.Service, rs *runState) (gen.ServiceInput, error) {
	var si gen.ServiceInput
	image := s.Image
	dfPath := ""
	reused := false
	var swappedVolumes []string
	if prev, ok := rs.firstImg[s.Name]; ok && (rs.retried[s.Name] || rs.startMode[s.Name] != nil) {
		// the second observation is of the image of the first one, not of a new build or pull
		image, dfPath = prev.image, prev.dfPath
		reused = true
		swappedVolumes = prev.volumes
	} else {
		if s.Build != nil {
			image = imageTag(p, dir, s)
			var err error
			dfPath, err = a.build(ctx, o, rs, dir, s, image, len(p.Services) == 1, hintContextFor(p, s))
			if err != nil {
				return si, err
			}
		} else {
			if len(a.imageUnset[s.Name]) > 0 && badImageRef(image) {
				return si, a.imageUnsetError(s.Name)
			}
			if !o.noLibcSwap {
				var err error
				if image, err = a.libcImage(ctx, s, rs); err != nil {
					return si, err
				}
			}
			if err := a.fetch(ctx, o, image); err != nil {
				if image != s.Image {
					err = fmt.Errorf("%w (%s is the glibc twin of %s; --no-libc-swap keeps the original)", err, image, s.Image)
				}
				return si, err
			}
		}
		rs.firstImg[s.Name] = builtImage{image: image, dfPath: dfPath}
	}
	img, err := a.Docker.Inspect(ctx, image)
	if err != nil {
		return si, err
	}
	if reused && len(swappedVolumes) > 0 && img != nil {
		img.Volumes = swappedVolumes
	}
	if !reused && !o.noLibcSwap && !o.noJvmSwap {
		// a Java image that is still Alpine (musl) gets the glibc JVM; the swapped image is the one of a second observation
		derived, cfg, err := a.jvmSwap(ctx, s, rs, dir, image, img)
		if err != nil {
			return si, err
		}
		if derived != "" {
			// the VOLUME paths of the original are not in the derived image: they stay in the notes of the service
			cfg.Volumes = img.Volumes
			image, img = derived, cfg
			rs.firstImg[s.Name] = builtImage{image: derived, dfPath: dfPath, volumes: cfg.Volumes}
		}
	}
	si.Image = img
	if dfPath != "" {
		si.Stage = a.stage(s, dfPath)
	}

	ep, cmd, err := gen.EffectiveCommand(s, img, a.valueLookup())
	if err != nil {
		return si, err
	}
	// An entrypoint that comes from the image, not from the file, also stays and gets the command.
	// The notes are built here and not stored, so that a second observation says it once.
	cmdNotes := slices.Clone(rs.cmdNotes[s.Name])
	if len(cmdNotes) > 0 && !s.Entrypoint.IsSet() && img != nil && len(img.Entrypoint) > 0 {
		cmdNotes = append(cmdNotes, fmt.Sprintf("service %s has an entrypoint in its image (%s): it still runs and receives the command of --command as its arguments, as docker does", s.Name, describeWords(img.Entrypoint)))
	}
	// The entrypoint is always passed, even when empty, so that the CMD of the
	// image is replaced by cmd and an entrypoint cleared in the file stays
	// cleared.
	if ep == nil {
		ep = &[]string{}
	}
	oo := observe.Options{Image: image, Entrypoint: ep, Cmd: cmd}
	oo.Env = a.serviceEnv(s, dir)
	oo.WorkingDir = s.WorkingDir
	oo.User = s.User
	var bindNotes []string
	// the second observation does not say again what the first one said about the binds
	ba := a
	if rs.retried[s.Name] || rs.startMode[s.Name] != nil {
		q := *a
		q.Stderr = io.Discard
		ba = &q
	}
	oo.Binds, bindNotes = rs.mountBinds(ba, s.Name, ba.binds(s, dir))
	oo.Binds = append(oo.Binds, hiddenVolumes(s)...)
	oo.Seconds = o.seconds
	oo.NoJDKLibs = o.noJDKLibs
	// DOCK2NANO_KEEP_TRACE names a directory where the raw strace output of each service is kept
	// (one file per service, named from the service name made safe for a file name), to read what the
	// observation saw.
	if traceDir, ok := a.LookupEnv("DOCK2NANO_KEEP_TRACE"); ok && traceDir != "" {
		oo.KeepTrace = filepath.Join(traceDir, tagComponent(s.Name)+".strace")
	}
	// docker looks the entrypoint up with the working_dir and the environment (PATH) of the service
	rs.effImg[s.Name] = effectiveImage(img, oo.WorkingDir, oo.Env)
	oo.ReadFiles = readFilesOf(rs.effImg[s.Name])
	oo.Exercise = exerciseFor(s.Name, o.exercise, p)
	oo.ExerciseHost = exerciseHostFor(s.Name, o.exerciseHosts)
	oo.ServiceName = s.Name
	// the compose parser does not model hostname: the machine is named after the package name of the
	// service, which is unique and short (observe adds "-host"); the service name when there is none
	oo.Hostname = rs.pkgOf[s.Name]
	if oo.Hostname == "" {
		oo.Hostname = s.Name
	}
	oo.TakenNames = rs.taken
	if cmds := exerciseFor(s.Name, o.exerciseCmd, p); len(cmds) > 0 {
		oo.ExerciseCmd = strings.Join(cmds, " && ")
	}
	oo.Log = func(format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		fmt.Fprintf(a.Stderr, "%s: %s\n", s.Name, strings.TrimRight(msg, "\n"))
	}
	// The same command, environment and binds start the service when another
	// one needs it.
	rs.starts[s.Name] = observe.StartOptions{Image: image, Entrypoint: ep, Cmd: cmd, Env: oo.Env, WorkingDir: oo.WorkingDir, User: oo.User, Binds: oo.Binds, Ports: declaredPorts(s)}

	notes, err := rs.startDependencies(ctx, a, s)
	if err != nil {
		return si, err
	}
	oo.Network = rs.network
	oo.NetworkAliases = []string{s.Name}
	// what is up when the observation starts: it is no new evidence for a second one. A container
	// that died before it is not in it.
	rs.firstUp[s.Name] = rs.upNames()
	fmt.Fprintf(a.Stderr, "%s: observing %s for %d seconds\n", s.Name, image, o.seconds)
	res, err := a.Observe(ctx, oo)
	si.Observed = res
	if err != nil {
		return si, err
	}
	if again, err := a.startModeStep(o, s, img, rs, res); err != nil {
		return si, err
	} else if again {
		// the first observation is dropped, and so are the files it wrote in the copies of the
		// read-write binds that no other service mounts; the service is observed with the
		// arguments of the row
		a.RemoveAll(res.Sysroot)
		si.Observed = nil
		shared := rs.resetBinds(a, p, dir, s)
		if sm := rs.startMode[s.Name]; len(sm.Replace) > 0 {
			what := "the command " + s.Command.Shell
			if len(sm.EntrypointWas) > 0 {
				what = "the entrypoint " + s.Entrypoint.Shell + " in place of the entrypoint of the image"
			}
			seen := "was observed and started several processes"
			if sm.ByOption {
				// no child process was seen: an option of the command line starts them
				seen = "has an option that starts several processes (" + strings.Join(res.Argv[1:], " ") + ")"
			}
			fmt.Fprintf(a.Stderr, "%s: %s %s; observing it again with %s (the table of start modes of this tool; --command keeps your command, an entrypoint: of the file keeps your entrypoint, --no-hub turns it off); this adds one more observation of %d seconds\n", s.Name, sm.Program, seen, what, o.seconds)
		} else {
			fmt.Fprintf(a.Stderr, "%s: %s was observed with %s and started several processes; observing it again with %s added (the table of start modes of this tool; --command keeps your command, --no-hub turns it off); this adds one more observation of %d seconds\n", s.Name, path.Base(res.Program), strings.Join(res.Argv[1:], " "), strings.Join(sm.Args, " "), o.seconds)
		}
		si2, err := a.prepare(ctx, o, p, dir, s, rs)
		if err == nil && si2.Observed != nil {
			si2.Observed.Warnings = append(si2.Observed.Warnings, retryBindNotes(si2, shared)...)
		}
		return si2, err
	}
	si.StartMode = rs.startMode[s.Name]
	if res != nil {
		res.Warnings = append(res.Warnings, bindNotes...)
		res.Warnings = append(res.Warnings, notes...)
		res.Warnings = append(res.Warnings, cmdNotes...)
		res.Warnings = append(res.Warnings, rs.twinNotes[s.Name]...)
		res.Warnings = append(res.Warnings, rs.hostNotes[s.Name]...)
	}
	rs.findCrashed(ctx, a, s, res)
	if res != nil && res.StoppedEarly && res.ExitCode != 0 {
		rs.stopped[s.Name] = true
	}
	if res != nil {
		if up := rs.runningDeps(s); len(up) > 0 {
			res.Warnings = append(res.Warnings, fmt.Sprintf("the services running during this observation: %s (its depends_on or --with)", strings.Join(up, ", ")))
		}
		var beside []string
		for _, n := range rs.extraList(s) {
			if rs.up(n) {
				beside = append(beside, n)
			}
		}
		if len(beside) > 0 {
			res.Warnings = append(res.Warnings, fmt.Sprintf("the services started beside it for this second observation: %s (the file does not make it depend on them)", strings.Join(beside, ", ")))
		}
	}
	// The hub step of a service that waits for its second observation runs later, so the note
	// that the list of the hub is an old copy goes to whichever service reads it first.
	// A stop with an error while none of the dependencies ran says nothing about the program: the
	// service is observed again, when the others are all prepared, and the hub waits for that.
	if rs.wantsRetry(s, res) {
		rs.retry = append(rs.retry, s.Name)
		rs.hubArgs[s.Name] = hubArgs{image: image, built: s.Build != nil}
		return si, nil
	}
	if err := a.hubStep(ctx, o, rs, s, image, s.Build != nil, &si); err != nil {
		return si, err
	}
	return si, nil
}

// builtImage is the image that a service was observed from and the Dockerfile it was built with.
type builtImage struct {
	image  string
	dfPath string
	// volumes are the VOLUME paths of the original image when image is the derived image of the JVM swap
	// (the derived image has none): the second observation puts them back.
	volumes []string
}

// hubArgs is what the hub step of a service whose observation is put off needs.
type hubArgs struct {
	image string
	built bool
}

// retryMax is the most services that a second observation starts beside the one observed.
const retryMax = 5

// up says whether a service was started for an observation and was still running after the last
// one.
func (rs *runState) up(name string) bool {
	return rs.running[name] != nil && !rs.crashed[name]
}

// upNames returns the services that are up, in file order.
func (rs *runState) upNames() []string {
	var out []string
	for _, x := range rs.ordered {
		if rs.up(x.Name) {
			out = append(out, x.Name)
		}
	}
	return out
}

// findCrashed marks the started services that stopped while s was observed, and says so in the
// report of s. A stopper that cannot tell is taken to be running.
func (rs *runState) findCrashed(ctx context.Context, a *App, s *compose.Service, res *observe.Result) {
	for _, x := range rs.ordered {
		n := x.Name
		st := rs.running[n]
		if st == nil || rs.crashed[n] {
			continue
		}
		if u, ok := st.(interface{ Up(context.Context) bool }); ok && !u.Up(ctx) {
			rs.crashed[n] = true
			msg := fmt.Sprintf("the service %s stopped while %s was observed, so it is not counted as running", n, s.Name)
			fmt.Fprintf(a.Stderr, "%s: warning: %s\n", s.Name, msg)
			if res != nil {
				res.Warnings = append(res.Warnings, msg)
			}
		}
	}
}

// startList returns the services started for the observation of s: those it needs and the ones
// of a second observation, with what each of them needs, in dependency order.
func (rs *runState) startList(s *compose.Service) []string {
	need := map[string]bool{}
	for _, n := range rs.closure(s) {
		need[n] = true
	}
	for _, e := range rs.extra[s.Name] {
		need[e] = true
		if x := rs.service(e); x != nil {
			for _, n := range rs.closure(x) {
				need[n] = true
			}
		}
	}
	var out []string
	for _, x := range rs.ordered {
		if need[x.Name] && x.Name != s.Name {
			out = append(out, x.Name)
		}
	}
	return out
}

// extraList returns what is started for a second observation of s beside what the file makes it
// need: the candidates and what they need, in dependency order.
func (rs *runState) extraList(s *compose.Service) []string {
	declared := map[string]bool{}
	for _, n := range rs.closure(s) {
		declared[n] = true
	}
	var out []string
	for _, n := range rs.startList(s) {
		if !declared[n] {
			out = append(out, n)
		}
	}
	return out
}

// pickCandidates keeps the candidates that fit in retryMax started containers, counting what each
// needs that does not run yet. A candidate that would make it more is left out.
func (rs *runState) pickCandidates(cands []string) []string {
	total := map[string]bool{}
	var out []string
	for _, c := range cands {
		need := map[string]bool{}
		names := []string{c}
		if x := rs.service(c); x != nil {
			names = append(names, rs.closure(x)...)
		}
		for _, n := range names {
			if !rs.up(n) && !total[n] {
				need[n] = true
			}
		}
		if len(total)+len(need) > retryMax {
			continue
		}
		for n := range need {
			total[n] = true
		}
		out = append(out, c)
	}
	return out
}

// whyNotStarted says why a service cannot be started for an observation, or "" when it can: it
// failed to start before, it was not selected or is skipped, or it was not prepared.
func (rs *runState) whyNotStarted(name string) string {
	if why := rs.failed[name]; why != "" {
		return why
	}
	if reason, no := rs.skipped[name]; no {
		return reason
	}
	if _, ok := rs.starts[name]; !ok {
		return "it was not prepared"
	}
	return ""
}

// stopOne stops the container started for an observation and forgets it, so that it can be
// started again. It says false when the container could not be stopped.
func (rs *runState) stopOne(a *App, name string) bool {
	st := rs.running[name]
	if st == nil {
		return true
	}
	if err := st.Stop(context.Background()); err != nil {
		// it is kept as it was: it is stopped again at the end, and it may still hold its name
		fmt.Fprintf(a.Stderr, "%s: warning: stopping %s: %v; the old container may still hold the name %s on the network\n", ToolName, name, err, name)
		return false
	}
	delete(rs.running, name)
	delete(rs.crashed, name)
	rs.order = slices.DeleteFunc(rs.order, func(n string) bool { return n == name })
	return true
}

func (rs *runState) service(name string) *compose.Service {
	for _, x := range rs.ordered {
		if x.Name == name {
			return x
		}
	}
	return nil
}

// runningDeps returns the services that s needs by the file and that are running, in dependency
// order.
func (rs *runState) runningDeps(s *compose.Service) []string {
	var out []string
	for _, n := range rs.closure(s) {
		if rs.up(n) {
			out = append(out, n)
		}
	}
	return out
}

// missingDeps returns the services that s needs by the file and that are not running.
func (rs *runState) missingDeps(s *compose.Service) []string {
	var out []string
	for _, n := range rs.closure(s) {
		if !rs.up(n) {
			out = append(out, n)
		}
	}
	return out
}

// candidates returns the services that could run beside s for a second observation: the others
// that do not need s, that did not run when its first observation ended (they would show nothing
// new), whose own observation did not stop with an error, that were not found unable to start and, with prepared, that were prepared.
func (rs *runState) candidates(s *compose.Service, prepared bool) []string {
	was := map[string]bool{}
	for _, n := range rs.firstUp[s.Name] {
		was[n] = true
	}
	var out []string
	for _, x := range rs.ordered {
		if x.Name == s.Name || was[x.Name] || rs.failed[x.Name] != "" {
			continue
		}
		if _, no := rs.skipped[x.Name]; no {
			continue
		}
		if _, no := rs.late[x.Name]; no {
			continue
		}
		// a service that stopped with an error when it was alone gives no evidence as a neighbour
		if rs.stopped[x.Name] {
			continue
		}
		if prepared {
			if _, ok := rs.starts[x.Name]; !ok {
				continue
			}
		}
		if slices.Contains(rs.closure(x), s.Name) {
			continue
		}
		out = append(out, x.Name)
	}
	return out
}

// wantsRetry says whether the observation of s stopped with an error, the file makes it depend on
// nothing, and others could run beside it for a second observation.
func (rs *runState) wantsRetry(s *compose.Service, res *observe.Result) bool {
	if rs.noWith || res == nil || !res.StoppedEarly || res.ExitCode == 0 || res.Children > 0 || rs.retried[s.Name] {
		return false
	}
	if len(s.DependsOn) > 0 {
		return false
	}
	return len(rs.candidates(s, false)) > 0
}

// retryBindNotes are the notes about the binds that go to the warnings of a
// service observed once more. They describe files of the image, which a package
// of the hub used whole replaces, so such a service gets none.
func retryBindNotes(si gen.ServiceInput, binds []string) []string {
	if si.HubWhole {
		return slices.DeleteFunc(slices.Clone(binds), gen.IsFileWarning)
	}
	return binds
}

// resetBinds makes a new copy of each read-write bind of s that no other service mounts, so that
// the second observation starts from the files of the user and not from what the first one wrote.
// For a bind that another service mounts too it returns a note: that copy is kept.
func (rs *runState) resetBinds(a *App, p *compose.Project, dir string, s *compose.Service) []string {
	var notes []string
	// what binds says about a source it cannot use was said once, by the first observation
	q := *a
	q.Stderr = io.Discard
	a = &q
	for _, b := range a.binds(s, dir) {
		if strings.HasSuffix(b, ":ro") {
			continue
		}
		host, _, _ := strings.Cut(b, ":")
		m := rs.binds[host]
		if m == nil || m.path == "" || m.readOnly {
			continue
		}
		shared := ""
		for _, x := range p.Services {
			if x.Name == s.Name {
				continue
			}
			for _, xb := range a.binds(x, dir) {
				if h, _, _ := strings.Cut(xb, ":"); h == host {
					shared = x.Name
				}
			}
		}
		if shared != "" {
			notes = append(notes, fmt.Sprintf(observe.NoteBind+"%s is shared with %s: the second observation started from what the first one left there", host, shared))
			continue
		}
		delete(rs.binds, host)
	}
	return notes
}

// cleanupTimeout bounds the removal of the network and of the containers at
// the end of a run.
const cleanupTimeout = 2 * time.Minute

// networkName is a name for the network of one run: dock2nano- and 8 random
// hex digits.
func networkName() (string, error) {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("making a network name: %w", err)
	}
	return "dock2nano-" + hex.EncodeToString(b), nil
}

// runState is what the services of one run share: the network, how to start
// each prepared service and the ones that are running for the observation of
// others.
type runState struct {
	// effImg is the image of each service with the working directory and environment of the service
	effImg map[string]*docker.ImageConfig

	network string
	// taken holds the names that the services of the file use for themselves and for each other
	// (service name and package name of every service, converted or not, lower case): the machine
	// of a service is not named with one of them. pkgOf is the package name of every service.
	taken []string
	pkgOf map[string]string
	// noWith is --no-with; retry holds the services to observe again with the others running;
	// retried the ones that were.
	noWith  bool
	retry   []string
	retried map[string]bool
	hubArgs map[string]hubArgs
	// extra holds, by service, the services started beside it for its second observation; they
	// are not in the file as its dependencies. firstUp holds the services that ran when its first
	// observation ended. crashed holds the started services found stopped after an observation.
	extra   map[string][]string
	firstUp map[string][]string
	crashed map[string]bool
	// firstImg holds the image of each service as the first observation had it; retried is set for
	// the one that is observed a second time, which reuses it: no new build or pull.
	firstImg map[string]builtImage
	// stopped holds the services whose observation ended with an error before its end.
	stopped map[string]bool

	ordered []*compose.Service
	skipped map[string]string
	// starts holds, by service name, how to start a service that was prepared.
	starts map[string]observe.StartOptions
	// running holds the services started for the observation of others; order
	// is the order they were started in.
	running map[string]Stopper
	// noted holds what Start noticed about each started service; every service
	// observed with it running gets the notes, not only the first one.
	noted map[string][]string
	// cmdNotes are the lines of the report about a command replaced by --command, by service.
	cmdNotes map[string][]string
	// startMode holds, by service name, what the table of start modes did: set before the service
	// is observed again with the arguments of the row.
	startMode map[string]*gen.StartMode
	// twinNotes are the lines of the report about the libc twin rule (a swap, a stage kept), by service.
	twinNotes map[string][]string
	// twinWhy says, by service, why the libc twin rule did not give a glibc image, when it looked and
	// failed or found none: the sentence the notes of the JVM swap use. Empty: the rule had nothing to look for.
	twinWhy map[string]string
	// twinSwaps are the swaps of a Dockerfile build ("A to B (line N)"), by service, for the hint of a failed build.
	twinSwaps map[string][]string
	// hostNotes are the lines of the report about an --exercise-host that is not used, by the
	// service whose report carries them.
	hostNotes map[string][]string
	// served holds, by service name, the services that were observed while it was running.
	served map[string][]string
	order  []string
	// failed holds why a service could not be started, so that it is not tried
	// again for the next service that needs it.
	failed map[string]string
	// late holds why a service was found not convertible after it was observed
	// (the hub). It is kept apart from skipped, which refuses to start a service
	// for the observation of the ones that need it.
	late map[string]string

	// undeleted holds the directories of observations that a package of the hub
	// replaced and that could not be removed then; they are removed again at the
	// end of the run.
	undeleted []string

	// dir is the directory of the compose file, for env_file.
	dir string
	// staleSaid is set once the report has said that the list of the hub is an
	// old copy, which is said for one service only.
	staleSaid bool
	// binds holds, by host path, the mount of each read-write bind: the copy
	// that the observation and the started services share. tmpRoot is the
	// private directory with the copies; copies counts them.
	binds map[string]*bindMount
	// bindSaid are the warnings about binds that were printed already.
	bindSaid map[string]bool
	// rwSources are the host paths that some service mounts read-write.
	rwSources map[string]bool
	tmpRoot   string
	copies    int
}

// closure returns the services that s depends on, directly or not, in
// dependency order.
func (rs *runState) closure(s *compose.Service) []string {
	deps := map[string][]compose.Dependency{}
	for _, x := range rs.ordered {
		deps[x.Name] = x.DependsOn
	}
	need := map[string]bool{}
	var visit func(name string)
	visit = func(name string) {
		for _, d := range deps[name] {
			if !need[d.Service] {
				need[d.Service] = true
				visit(d.Service)
			}
		}
	}
	visit(s.Name)
	var out []string
	for _, x := range rs.ordered {
		if need[x.Name] {
			out = append(out, x.Name)
		}
	}
	return out
}

// startDependencies starts, in dependency order, the services that s needs and
// that are not running yet. A service that cannot be started is not an error:
// it gives a note for the report, and s is observed without it. The error is
// the one of a context that has ended.
func (rs *runState) startDependencies(ctx context.Context, a *App, s *compose.Service) ([]string, error) {
	var notes []string
	if rs.noWith {
		if need := rs.closure(s); len(need) > 0 {
			msg := fmt.Sprintf("the services %s were not started for the observation of %s (--no-with)", strings.Join(need, ", "), s.Name)
			fmt.Fprintf(a.Stderr, "%s: warning: %s\n", s.Name, msg)
			notes = append(notes, msg)
		}
		return notes, nil
	}
	for _, name := range rs.startList(s) {
		if rs.running[name] != nil && rs.crashed[name] {
			msg := fmt.Sprintf("the service %s stopped during an earlier observation; it is started again for the observation of %s", name, s.Name)
			fmt.Fprintf(a.Stderr, "%s: warning: %s\n", s.Name, msg)
			notes = append(notes, msg)
			if !rs.stopOne(a, name) {
				msg := fmt.Sprintf("the old container of %s could not be stopped and may still hold its name on the network, so it is not started again for the observation of %s", name, s.Name)
				fmt.Fprintf(a.Stderr, "%s: warning: %s\n", s.Name, msg)
				notes = append(notes, msg)
				continue
			}
		}
		if rs.running[name] != nil {
			rs.served[name] = append(rs.served[name], s.Name)
			for _, n := range rs.noted[name] {
				msg := fmt.Sprintf("the service %s was started for the observation of %s: %s", name, s.Name, n)
				fmt.Fprintf(a.Stderr, "%s: warning: %s\n", s.Name, msg)
				notes = append(notes, msg)
			}
			continue
		}
		why := rs.whyNotStarted(name)
		if why == "" {
			so := rs.starts[name]
			so.Network = rs.network
			so.NetworkAliases = []string{name}
			so.Log = func(format string, args ...any) {
				fmt.Fprintf(a.Stderr, "%s: %s\n", name, strings.TrimRight(fmt.Sprintf(format, args...), "\n"))
			}
			fmt.Fprintf(a.Stderr, "%s: starting %s for %s\n", name, so.Image, s.Name)
			st, err := a.Start(ctx, so)
			if err != nil {
				if cerr := ctx.Err(); cerr != nil {
					return nil, cerr
				}
				why = "it did not start: " + err.Error()
				rs.failed[name] = why
			} else {
				rs.running[name] = st
				rs.served[name] = append(rs.served[name], s.Name)
				rs.order = append(rs.order, name)
				// what Start noticed (a container that runs and listens on nothing)
				if nl, ok := st.(interface{ NoteList() []string }); ok {
					rs.noted[name] = nl.NoteList()
				}
				for _, n := range rs.noted[name] {
					msg := fmt.Sprintf("the service %s was started for the observation of %s: %s", name, s.Name, n)
					fmt.Fprintf(a.Stderr, "%s: warning: %s\n", s.Name, msg)
					notes = append(notes, msg)
				}
			}
		}
		if why != "" {
			msg := fmt.Sprintf("the service %s was not started for the observation (%s); %s was observed without it", name, why, s.Name)
			fmt.Fprintf(a.Stderr, "%s: warning: %s\n", s.Name, msg)
			notes = append(notes, msg)
		}
	}
	return notes, nil
}

// stopAll stops the services started for the observations, the last one
// first.
func (rs *runState) stopAll(a *App) {
	for i := len(rs.order) - 1; i >= 0; i-- {
		name := rs.order[i]
		if err := rs.running[name].Stop(context.Background()); err != nil {
			fmt.Fprintf(a.Stderr, "%s: warning: stopping %s: %v\n", ToolName, name, err)
		}
	}
}

// imageTag is the tag of the image built for a service: the tool, the project
// and the service, each one a valid component of an image name.
func imageTag(p *compose.Project, dir string, s *compose.Service) string {
	project := p.Name
	if project == "" {
		project = filepath.Base(dir)
	}
	return ToolName + "/" + tagComponent(project) + "/" + tagComponent(s.Name) + ":latest"
}

// tagComponent turns s into a component of an image name: lower case, every
// character outside [a-z0-9_.-] becomes '-', a run of separators becomes its
// first character, and the ends are alphanumeric. An empty result is "x".
func tagComponent(s string) string {
	var b strings.Builder
	for _, r := range sanitizeName(s) {
		sep := r == '-' || r == '_' || r == '.'
		if sep && b.Len() > 0 {
			last := b.String()[b.Len()-1]
			if last == '-' || last == '_' || last == '.' {
				continue
			}
		}
		b.WriteRune(r)
	}
	out := strings.Trim(b.String(), "-_.")
	if out == "" {
		return "x"
	}
	return out
}

// build builds the image of a service and returns the path of its Dockerfile.
func (a *App) build(ctx context.Context, o *options, rs *runState, dir string, s *compose.Service, tag string, single bool, hc hintContext) (string, error) {
	b := s.Build
	ctxDir := b.Context
	if ctxDir == "" {
		ctxDir = "."
	}
	if strings.Contains(ctxDir, "://") || strings.HasPrefix(ctxDir, "git@") {
		return "", fmt.Errorf("the build context %q is not a local directory", ctxDir)
	}
	ctxDir = absPath(dir, ctxDir)
	df := b.Dockerfile
	if df == "" {
		df = "Dockerfile"
	}
	df = absPath(ctxDir, df)
	bo := docker.BuildOptions{Context: ctxDir, Dockerfile: df, Target: b.Target, Tag: tag, Quiet: true}
	// the same lookup as the context and the dockerfile: the environment, then the .env
	lookup := a.valueLookup()
	for _, arg := range b.Args {
		val := arg.Value
		if !arg.Set {
			v, ok := lookup(arg.Name)
			if !ok {
				continue
			}
			val = v
		} else {
			v, unset, err := interp.Expand(val, lookup)
			if err != nil {
				return "", fmt.Errorf("build argument %s: %w", arg.Name, err)
			}
			for _, u := range unset {
				fmt.Fprintf(a.Stderr, "%s: warning: build argument %s uses the variable %s, which is not set; it is replaced by an empty string\n", s.Name, arg.Name, u)
			}
			val = v
		}
		if bo.Args == nil {
			bo.Args = map[string]string{}
		}
		bo.Args[arg.Name] = val
	}
	a.prebuild(s, bo, single)
	swapped := false
	if !o.noLibcSwap {
		cp, cleanup, err := a.libcDockerfile(ctx, s, bo, rs)
		if err != nil {
			return "", err
		}
		if cp != "" {
			defer cleanup()
			bo.Dockerfile = cp
			swapped = true
		}
	}
	fmt.Fprintf(a.Stderr, "%s: building %s\n", s.Name, tag)
	if err := a.Docker.Build(ctx, bo); err != nil {
		err = withBuildHintIn(err, hc)
		if swapped {
			err = fmt.Errorf("%w\nhint: the build used a copy of the Dockerfile with the glibc twins named above, and the swap may be the cause of this failure (%s): a program or a package manager of the Alpine image may be missing from the glibc one; run again with --no-libc-swap to build the Dockerfile as it is", err, strings.Join(rs.twinSwaps[s.Name], ", "))
		}
		return "", err
	}
	return df, nil
}

// prebuild prints what the checks before docker build find. A Dockerfile that
// cannot be read is not reported here: docker says it.
func (a *App) prebuild(s *compose.Service, bo docker.BuildOptions, single bool) {
	f, err := dockerfile.ParseFile(bo.Dockerfile)
	if err != nil {
		return
	}
	for _, w := range prebuildChecks(prebuildInput{
		File:          f,
		Target:        bo.Target,
		ContextDir:    bo.Context,
		Args:          bo.Args,
		Single:        single,
		CommandSet:    s.Command.IsSet(),
		EntrypointSet: s.Entrypoint.IsSet(),
		ContextNames:  s.Build.ContextNames,
	}) {
		fmt.Fprintf(a.Stderr, "%s: warning: %s\n", s.Name, w)
	}
}

// fetch makes sure the image of a service that is not built is on this
// machine.
func (a *App) fetch(ctx context.Context, o *options, image string) error {
	has, err := a.Docker.HasImage(ctx, image)
	if err != nil {
		return err
	}
	if has {
		return nil
	}
	if !o.pull {
		return fmt.Errorf("the image %q is not on this machine; pull it, or run again with --pull", image)
	}
	fmt.Fprintf(a.Stderr, "pulling %s\n", image)
	return a.Docker.Pull(ctx, image)
}

// stage parses the Dockerfile of a built service and returns the stage that
// was built. A Dockerfile that cannot be read is a warning: the image exists.
func (a *App) stage(s *compose.Service, path string) *dockerfile.Stage {
	f, err := dockerfile.ParseFile(path)
	if err != nil {
		fmt.Fprintf(a.Stderr, "%s: warning: the Dockerfile is not read for the report: %v\n", s.Name, err)
		return nil
	}
	if t := s.Build.Target; t != "" {
		st := f.Stage(t)
		if st == nil {
			fmt.Fprintf(a.Stderr, "%s: warning: the build target %q is not a stage of %s\n", s.Name, t, path)
		}
		return st
	}
	return f.Final()
}

// serviceEnv is the environment given to the observation: what the generator
// computes from environment and env_file, so that both use one source.
func (a *App) serviceEnv(s *compose.Service, dir string) []string {
	env, _ := gen.ServiceEnv(s, dir, a.valueLookup(), a.ReadFile)
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		out = append(out, k+"="+env[k])
	}
	return out
}

// binds are the bind volumes of a service whose host path exists, as
// "host:container[:ro]".
func (a *App) binds(s *compose.Service, dir string) []string {
	var out []string
	for _, v := range s.Volumes {
		if v.Type != "bind" || v.Source == "" || v.Target == "" {
			continue
		}
		if strings.Contains(v.Source, ":") {
			fmt.Fprintf(a.Stderr, "%s: warning: the bind source %q has a ':' and is not passed to the observation\n", s.Name, v.Source)
			continue
		}
		host := absPath(dir, v.Source)
		if !filepath.IsAbs(host) || !strings.HasPrefix(v.Target, "/") {
			fmt.Fprintf(a.Stderr, "%s: warning: the bind %q to %q needs absolute paths and is not passed to the observation\n", s.Name, host, v.Target)
			continue
		}
		if _, err := a.Stat(host); err != nil {
			continue
		}
		b := host + ":" + v.Target
		if v.ReadOnly {
			b += ":ro"
		}
		out = append(out, b)
	}
	return out
}

// hiddenVolumes are the container paths of the volumes of a service that docker fills from the
// image: an anonymous volume, or a named one under a bind mount. They are passed to the observation
// as anonymous volumes, because a bind mount over a directory hides what the image has there (the
// node_modules of an image, with a bind of the source over its parent) and the volume is what docker
// puts back. What a volume holds is not kept by the package, as the report says for every volume.
func hiddenVolumes(s *compose.Service) []string {
	var binds []string
	for _, v := range s.Volumes {
		if v.Type == "bind" && v.Target != "" {
			binds = append(binds, path.Clean(v.Target))
		}
	}
	var out []string
	for _, v := range s.Volumes {
		if v.Type != "volume" || !strings.HasPrefix(v.Target, "/") || strings.Contains(v.Target, ":") {
			continue
		}
		t := path.Clean(v.Target)
		under := false
		for _, b := range binds {
			if t != b && strings.HasPrefix(t, b+"/") {
				under = true
			}
		}
		if v.Source == "" || under {
			out = append(out, t)
		}
	}
	return out
}

// exerciseFor gives the values of --exercise (or --exercise-cmd) that are meant for the service:
// the ones that start with its name and "=", and the ones that name no service of the project.
func exerciseFor(service string, values []string, project *compose.Project) []string {
	var out []string
	for _, v := range values {
		name, rest, ok := strings.Cut(v, "=")
		if ok && !strings.ContainsAny(name, "/: $") && project.Service(name) != nil {
			if name == service {
				out = append(out, rest)
			}
			continue
		}
		out = append(out, v)
	}
	return out
}

// exerciseHostFor gives the Host header of the requests of --exercise for the service: the one
// given for it, else the one given without a service, else "".
func exerciseHostFor(service string, hosts []exerciseHost) string {
	def := ""
	for _, h := range hosts {
		if h.service == service {
			return h.host
		}
		if h.service == "" {
			def = h.host
		}
	}
	return def
}

// hostNote is a line about an --exercise-host that is not used, and the service whose report
// carries it.
type hostNote struct {
	service string
	text    string
}

// checkExerciseHosts is an error when --exercise-host names a service the file does not have. It
// returns the notes about the hosts that nothing uses: a host for one service that has no
// request of --exercise, a host for a service that is not converted (not chosen with --service),
// and a host without a service when no converted service has a request.
func checkExerciseHosts(p *compose.Project, hosts []exerciseHost, only map[string]bool, exercise []string) ([]hostNote, error) {
	for _, h := range hosts {
		if h.service == "" || p.Service(h.service) != nil {
			continue
		}
		var known []string
		for _, x := range p.Services {
			known = append(known, x.Name)
		}
		return nil, fmt.Errorf("--exercise-host %s=%s: the file has no such service (services: %s)", h.service, h.host, strings.Join(known, ", "))
	}
	var converted []string
	requested := map[string]bool{}
	anyRequest := false
	for _, s := range p.Services {
		if only != nil && !only[s.Name] {
			continue
		}
		converted = append(converted, s.Name)
		if len(exerciseFor(s.Name, exercise, p)) > 0 {
			requested[s.Name] = true
			anyRequest = true
		}
	}
	if len(converted) == 0 {
		return nil, nil
	}
	var notes []hostNote
	for _, h := range hosts {
		switch {
		case h.service == "":
			if !anyRequest {
				notes = append(notes, hostNote{converted[0], fmt.Sprintf("--exercise-host %s is not used: it applies to the requests of --exercise, and no service has one (--exercise-cmd is not touched)", h.host)})
			}
		case only != nil && !only[h.service]:
			notes = append(notes, hostNote{converted[0], fmt.Sprintf("--exercise-host %s=%s is not used: service %s is not converted, it is not one of those chosen with --service", h.service, h.host, h.service)})
		case !requested[h.service]:
			notes = append(notes, hostNote{h.service, fmt.Sprintf("--exercise-host %s is not used for service %s: it applies to the requests of --exercise, and none is made for this service (--exercise-cmd is not touched)", h.host, h.service)})
		}
	}
	return notes, nil
}

// declaredPorts are the tcp ports that the file says the service listens on: the targets of ports
// and the entries of expose. A range, a port that is not a number and a udp port are left out.
func declaredPorts(s *compose.Service) []int {
	var out []int
	add := func(text, proto string) {
		if proto != "" && proto != "tcp" {
			return
		}
		if n, err := strconv.Atoi(text); err == nil && n > 0 && n < 65536 {
			out = append(out, n)
		}
	}
	for _, p := range s.Ports {
		add(p.Target, p.Protocol)
	}
	for _, e := range s.Expose {
		number, proto, _ := strings.Cut(e, "/")
		add(number, strings.ToLower(proto))
	}
	return out
}

// rwSources are the host paths of the bind mounts that some converted service mounts read-write.
func rwSources(services []*compose.Service, skipped map[string]string, dir string) map[string]bool {
	out := map[string]bool{}
	for _, s := range services {
		if _, no := skipped[s.Name]; no {
			continue
		}
		for _, v := range s.Volumes {
			if v.Type != "bind" || v.ReadOnly || v.Source == "" || strings.Contains(v.Source, ":") {
				continue
			}
			out[absPath(dir, v.Source)] = true
		}
	}
	return out
}

// startModeStep applies the table of start modes after an observation. When the program is a row
// of the table, was started with exactly the arguments of the row, started child processes, and
// the service has no command of the user (--command or command:) and no entrypoint, the command of
// the service becomes the program, the arguments of the row, then the observed arguments, and the
// result is true: the service is to be observed again. A row of the kind start_command (django,
// gunicorn with uvicorn workers) replaces the command by the one that trace.SingleProcess builds
// from the observed command line; when none can be built the row is recorded as not applied. A row
// that matches but cannot be applied is recorded for the report. Nothing is done with --no-hub,
// for a row that is only a suggestion, or for the observation that already ran with the
// arguments.
func (a *App) startModeStep(o *options, s *compose.Service, img *docker.ImageConfig, rs *runState, res *observe.Result) (bool, error) {
	if o.noHub || res == nil || rs.startMode[s.Name] != nil || len(res.Argv) == 0 {
		return false, nil
	}
	sm, words, row := addedStartMode(res)
	byOption := false
	if sm == nil {
		sm, words, row, byOption = replacedStartMode(res)
	}
	if sm == nil || res.Children == 0 && !byOption {
		return false, nil
	}
	var imgEntry []string
	if img != nil {
		imgEntry = img.Entrypoint
	}
	// the entrypoint of the image stays and receives the command as its arguments, as docker does:
	// for a row that replaces the command (measured on django, whose image has the entrypoint
	// python3 and the command manage.py runserver ...) the command is what follows the words of
	// the entrypoint in the observed command line. When it does not start with the entrypoint, and
	// the name of the entrypoint is one the row lists (start_entrypoints: a script that only
	// starts the program, as the docker-entrypoint.sh of haproxy, or the program itself, as
	// ENTRYPOINT gunicorn), the entrypoint is REPLACED by the command and the command is cleared.
	// The other rows have no measurement with an entrypoint.
	entryOK, replaceEntry := false, false
	if sm.Skipped == "" && !s.Command.IsSet() && !s.Entrypoint.IsSet() && len(imgEntry) > 0 && len(sm.Replace) > 0 {
		switch {
		case len(words) > len(imgEntry) && path.Base(words[0]) == path.Base(imgEntry[0]) && slices.Equal(words[1:len(imgEntry)], imgEntry[1:]):
			words, entryOK = words[len(imgEntry):], true
		case slices.Contains(row.EntrypointsStay, path.Base(imgEntry[0])):
			// the entrypoint of the image runs "$@": it stays and receives the whole command
			entryOK = true
		case slices.Contains(row.Entrypoints, path.Base(imgEntry[0])):
			if why := replaceableEntrypoint(res.ImageFiles, cmp.Or(rs.effImg[s.Name], img), row.Program); why != "" {
				sm.Skipped = why
				break
			}
			replaceEntry = true
			sm.EntrypointWas = slices.Clone(imgEntry)
		default:
			sm.Skipped = "the service has an entrypoint in its image (" + strings.Join(imgEntry, " ") + ") and the observed command line does not start with it, so the command that follows it cannot be told, and the entrypoint is not one that the row replaces (" + strings.Join(row.Entrypoints, ", ") + ") or keeps (" + strings.Join(row.EntrypointsStay, ", ") + ")"
		}
	}
	quoted, quotable := trace.QuoteWords(words)
	switch {
	case sm.Skipped != "":
	case s.Command.IsSet():
		sm.Skipped = "the service has a command (--command or command: of the file)"
	case s.Entrypoint.IsSet() || (len(imgEntry) > 0 && !entryOK && !replaceEntry):
		sm.Skipped = "the service has an entrypoint, which would receive the command, and that was not measured"
	case !quotable:
		sm.Skipped = "the command cannot be written safely"
	}
	sm.ByOption = byOption && res.Children == 0
	rs.startMode[s.Name] = sm
	if sm.Skipped != "" {
		return false, nil
	}
	if replaceEntry {
		s.Entrypoint = compose.Command{Shell: quoted, Set: true}
		return true, nil
	}
	s.Command = compose.Command{Shell: strings.Join(words, " "), Set: true}
	_ = quoted
	return true, nil
}

// addedStartMode is the row of the table that adds arguments after the program name, when the
// program was observed with exactly the arguments the row names. It gives the command words.
func addedStartMode(res *observe.Result) (*gen.StartMode, []string, hub.StartMode) {
	name := path.Base(res.Program)
	m, ok := hub.StartModeFor(name)
	if !ok || m.Command != "" || m.SuggestOnly || path.Base(res.Argv[0]) != name || !slices.Equal(res.Argv[1:], m.When) {
		return nil, nil, hub.StartMode{}
	}
	sm := &gen.StartMode{Program: m.Program, Args: m.Args, When: m.When, Evidence: m.Evidence}
	return sm, append(append([]string{res.Argv[0]}, m.Args...), m.When...), m
}

// replacedStartMode is the row of the table whose command replaces the observed one: the command
// is the one trace.SingleProcess builds, for the server it names, or the observed command line
// rewritten by the rule of a row with start_command: rewrite. A row exists only for the programs
// that were measured; when the command line is not one the rule can rebuild, the result is a
// start mode that says so and carries no command. byOption is true when the observed options
// themselves show several processes (haproxy -W), so that no child process has to be seen.
func replacedStartMode(res *observe.Result) (*gen.StartMode, []string, hub.StartMode, bool) {
	if sm, words, m, byOption := rewrittenStartMode(res); sm != nil {
		return sm, words, m, byOption
	}
	adv, ok := trace.SingleProcessIn(res.Program, res.Argv, res.WorkingDir, sysrootReader(res.Sysroot))
	if !ok {
		return nil, nil, hub.StartMode{}, false
	}
	m, ok := hub.StartModeFor(adv.Server)
	if !ok || m.Command != hub.StartCommandSingleProcess {
		return nil, nil, hub.StartMode{}, false
	}
	assumed := ""
	if adv.Server == "gunicorn" && len(adv.Command) > 0 && !adv.Withheld {
		withhold := func(why string) {
			adv.Command = nil
			adv.Withheld = true
			adv.Unknown = why
		}
		if hasEnvValue(res.Env, "GUNICORN_CMD_ARGS") {
			// gunicorn reads options from this variable as if they were on its command line
			// (--certfile, -e, ...) and uvicorn does not: they are not carried, and the value is not told
			withhold("the environment variable GUNICORN_CMD_ARGS (its options are not carried)")
		} else if name := uvicornEnvName(res.Env); name != "" {
			// uvicorn reads UVICORN_* (UVICORN_SSL_CERTFILE, UVICORN_ROOT_PATH, ...) and gunicorn does not
			withhold("the environment variable " + name + " (the replacement reads it, gunicorn does not)")
		} else if dir := adv.Chdir; dir != "" && !sameDir(dir, res.WorkingDir) {
			// gunicorn changes the working directory to DIR; uvicorn --app-dir only adds DIR to
			// sys.path, so the relative paths of the application would be read from another directory
			withhold("--chdir or chdir " + dir + " (gunicorn changes the working directory to it, observed " + res.WorkingDir + "; uvicorn --app-dir does not)")
		} else if adv.Assumed != "" {
			// no bind was given: gunicorn binds 0.0.0.0:$PORT when PORT is in the environment (even
			// empty, and then it fails: "is not a valid port number"), else its default 127.0.0.1:8000
			if port, set := lastEnv(res.Env, "PORT"); set {
				if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || port != strconv.Itoa(n) {
					withhold("the environment variable PORT (empty or not a port number: gunicorn does not start with it)")
				} else {
					adv.Command = slices.Clone(adv.Command)
					for i, w := range adv.Command {
						if w == "--port" && i+1 < len(adv.Command) {
							adv.Command[i+1] = port
						}
					}
					assumed = "the bind was assumed 0.0.0.0:" + port + " (the PORT of the environment: gunicorn binds it when no bind is given); it was not found in the command line or the configuration file"
				}
			} else {
				assumed = "the bind was assumed 0.0.0.0:8000: gunicorn's default is 127.0.0.1:8000, loopback only, which no other service can reach, and the command binds 0.0.0.0:8000 so that other services can reach it; no bind was found in the command line or the configuration file"
			}
		}
		if _, set := nonEmptyEnv(res.Env, "WEB_CONCURRENCY"); set && !adv.Withheld {
			adv.Reason += "; WEB_CONCURRENCY in the environment sets the number of workers of gunicorn, and the command runs one worker (--workers 1)"
		}
	}
	sm := &gen.StartMode{Program: m.Program, Evidence: m.Evidence, Reason: adv.Reason, Replace: adv.Command, Assumed: assumed}
	switch {
	case adv.Withheld:
		sm.Skipped = trace.WithheldWith(adv.Unknown)
	case adv.Requires != "" || len(adv.Command) == 0:
		sm.Skipped = "no command that runs it in one process can be built from the observed command line"
	}
	return sm, adv.Command, m, false
}

// sameDir says whether dir (absolute, or relative to cwd) is the directory cwd.
func sameDir(dir, cwd string) bool {
	if cwd == "" || !path.IsAbs(cwd) {
		return false
	}
	if !path.IsAbs(dir) {
		dir = path.Join(cwd, dir)
	}
	return path.Clean(dir) == path.Clean(cwd)
}

// lastEnv gives the value of name in env (NAME=VALUE entries) and whether it is set, even to an
// empty value. A name that is given twice has its FIRST value: CPython builds os.environ with
// PyDict_SetDefault and glibc getenv returns the first match. (The name is kept for its callers.)
func lastEnv(env []string, name string) (string, bool) {
	for _, kv := range env {
		if x, ok := strings.CutPrefix(kv, name+"="); ok {
			return x, true
		}
	}
	return "", false
}

// nonEmptyEnv gives the value of name in env when it is set to a value that is not empty (the first
// one when it is given twice).
func nonEmptyEnv(env []string, name string) (string, bool) {
	v, set := lastEnv(env, name)
	return v, set && v != ""
}

// uvicornEnvName is the first UVICORN_ variable of env whose first value is not empty, or "".
func uvicornEnvName(env []string) string {
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "UVICORN_") {
			if _, set := nonEmptyEnv(env, k); set {
				return k
			}
		}
	}
	return ""
}

// hasEnvValue says whether env sets name to a value that is not empty.
func hasEnvValue(env []string, name string) bool {
	_, set := nonEmptyEnv(env, name)
	return set
}

// rewrittenStartMode applies the rule of a row with start_command: rewrite to the observed command
// line. It is nil when the program has no such row or the rule changes nothing.
func rewrittenStartMode(res *observe.Result) (*gen.StartMode, []string, hub.StartMode, bool) {
	// the program, or for a script run by an interpreter (ruby /usr/local/bundle/bin/puma ...) the script
	argv, lead := res.Argv, []string(nil)
	name := path.Base(res.Program)
	if isScriptRunner(name) && len(argv) > 1 && !strings.HasPrefix(argv[1], "-") {
		lead, argv, name = argv[:1], argv[1:], path.Base(argv[1])
	}
	m, ok := hub.StartModeFor(name)
	if !ok || m.Command != hub.StartCommandRewrite || m.Rewrite == nil {
		return nil, nil, hub.StartMode{}, false
	}
	args := argv[1:]
	rule := *m.Rewrite
	prefix, from := rule.PrefixFrom(imageReader(res.ImageFiles))
	rule.Prefix = prefix
	rest, unknown, applies := rule.WordsUnknown(argv)
	byOption := rule.Shows(args)
	sm := &gen.StartMode{Program: m.Program, Evidence: m.Evidence, Reason: "its command line has options that start several processes or a helper process; the row of the table rewrites the options (" + rule.Describe() + ")"}
	if from != "" {
		sm.Reason += "; " + from
	}
	for _, n := range rule.NotesFor(args) {
		sm.Reason += "; " + n
	}
	if !applies {
		if rule.Subcommand != "" && strings.Contains(unknown, "subcommand") {
			sm.Skipped = trace.WithheldSubcommand(unknown)
		} else {
			sm.Skipped = trace.WithheldWith(unknown)
		}
		return sm, nil, m, byOption
	}
	words := append(slices.Clone(lead), rest...)
	if slices.Equal(words, res.Argv) {
		return nil, nil, hub.StartMode{}, false
	}
	if name := rule.UnknownEnv(res.Env); name != "" {
		// the program reads options from the environment (celery: CELERY_WORKER_BEAT is -B, an embedded
		// beat that is a child process even with --pool solo); the value is not told
		sm.Skipped = trace.WithheldEnv(name)
		return sm, nil, m, byOption
	}
	sm.Replace = words
	return sm, words, m, byOption
}

// isScriptRunner says whether name is an interpreter whose first argument can be a script that has a
// row of its own (puma is run by ruby, celery by python). The names are the group
// interpreters.script_runners of hints/programs.yaml.
func isScriptRunner(name string) bool {
	return catalog.Default().MustPattern("interpreters.script_runners").MatchString(name)
}

// sysrootReader reads files of the observed image from the copy of it, without following a link
// out of the copy.
func sysrootReader(sysroot string) trace.FileReader {
	if sysroot == "" {
		return nil
	}
	return func(p string) ([]byte, bool) {
		root, err := os.OpenRoot(sysroot)
		if err != nil {
			// the copy of the image cannot be opened: nothing says the file is not there
			return []byte{}, false
		}
		defer root.Close()
		f, err := root.Open(strings.TrimPrefix(path.Clean(p), "/"))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, false
			}
			// there is something, and it cannot be read (a link out of the copy, no permission)
			return []byte{}, false
		}
		defer f.Close()
		// one byte more than the limit: a file that is larger is not read at all, because the part
		// that was read would be taken for the whole file
		data, err := io.ReadAll(io.LimitReader(f, maxReadFile+1))
		return data, err == nil && len(data) <= maxReadFile
	}
}

// maxReadFile is the size above which sysrootReader does not read a file.
const maxReadFile = 1 << 20

// defaultPath is the PATH docker gives a container whose image sets none.
const defaultPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// effectiveImage is img with the working directory and the environment that the service gives it
// (working_dir, environment and env_file of the compose file; an entry replaces the variable of the
// image), which is what docker looks the entrypoint up with. img is not changed.
func effectiveImage(img *docker.ImageConfig, workingDir string, env []string) *docker.ImageConfig {
	if img == nil {
		return nil
	}
	c := *img
	if workingDir != "" {
		c.WorkingDir = workingDir
	}
	c.Env = slices.Clone(img.Env)
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		c.Env = slices.DeleteFunc(c.Env, func(e string) bool { return strings.HasPrefix(e, k+"=") })
		c.Env = append(c.Env, kv)
	}
	return &c
}

// entrypointCandidates are the paths where docker looks for the entrypoint of the image, in
// order, when the entrypoint is one script that a row of the table replaces by name: a path with
// a directory is the file itself (a relative one is relative to the working directory of the
// image), and a bare name is looked for in the PATH of the image (default PATH when it sets none),
// the first directory that has an executable file of that name winning (as exec.LookPath does, a
// file without an execute bit is skipped). The sysroot has only the files the program reached, and
// the script that started it is not one, so observe reads them from the running container
// (Options.ReadFiles). It is nil for any other entrypoint.
func entrypointCandidates(img *docker.ImageConfig) []string {
	if img == nil || len(img.Entrypoint) != 1 || !hub.ReplacesEntrypoint(path.Base(img.Entrypoint[0])) {
		return nil
	}
	e := img.Entrypoint[0]
	wd := img.WorkingDir
	if wd == "" {
		wd = "/"
	}
	// the paths are not cleaned: the kernel resolves a symbolic link before a ".." and path.Clean
	// does it by the text, and the container reads the path as it is given
	under := func(dir, name string) string { return strings.TrimSuffix(dir, "/") + "/" + name }
	switch {
	case path.IsAbs(e):
		return []string{e}
	case strings.Contains(e, "/"):
		return []string{under(wd, e)}
	}
	pathVar := defaultPath
	for _, kv := range img.Env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			pathVar = v
		}
	}
	var out []string
	for _, d := range strings.Split(pathVar, ":") {
		switch {
		case d == "":
			d = wd
		case !path.IsAbs(d):
			d = under(wd, d)
		}
		if c := under(d, e); !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

// readFilesOf are the files observe is asked to read from the running container: the entrypoint
// script of the image that a row replaces, and the shell files that the rules of the table read
// (prefix_file).
func readFilesOf(img *docker.ImageConfig) []string {
	out := entrypointCandidates(img)
	for _, f := range hub.PrefixFiles() {
		if !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// imageReader reads the files observe got from the running container; a file that exists and was
// not read is absent.
func imageReader(files map[string]observe.ImageFile) trace.FileReader {
	return func(p string) ([]byte, bool) {
		f, ok := files[p]
		if ok && f.Why != "" {
			// there is a file, and it was not read
			return []byte{}, false
		}
		return f.Data, ok
	}
}

// replaceableEntrypoint says why the entrypoint of the image, whose name the row lists, may not be
// replaced, or "" when it may: it is the program of the row itself (ENTRYPOINT gunicorn), or a
// shell script that does no more than run its arguments (hub.OnlyRunsItsArguments). The script
// judged is the one docker runs: the first candidate that exists, in the order of
// entrypointCandidates, as observe read it from the running container (files). A script of the user
// that has the same name and does more is not replaced, and one that exists and could not be read
// is not replaced either.
func replaceableEntrypoint(files map[string]observe.ImageFile, img *docker.ImageConfig, program string) string {
	entry := img.Entrypoint
	if path.Base(entry[0]) == program {
		return ""
	}
	if len(entry) > 1 {
		return "the entrypoint of the image (" + strings.Join(entry, " ") + ") has arguments of its own, and the row replaces only a script that is run with no argument"
	}
	bare := !strings.Contains(entry[0], "/")
	var skipped []string
	for _, c := range entrypointCandidates(img) {
		f, ok := files[c]
		if !ok {
			continue
		}
		if f.Why == "" && f.NotExecutable {
			if bare {
				// docker skips it and tries the next directory
				skipped = append(skipped, c)
				continue
			}
			return "the entrypoint script " + c + " of the image has no execute bit, so docker would not run it; it is not replaced"
		}
		if f.Why != "" {
			if f.Maybe {
				return "the entrypoint script " + c + " of the image may exist and could not be asked for (" + f.Why + "), so it cannot be told that it only starts the program; it is not replaced"
			}
			return "the entrypoint script " + c + " of the image exists and could not be read (" + f.Why + "), so it cannot be told that it only starts the program; it is not replaced"
		}
		if only, line := hub.OnlyRunsItsArguments(f.Data); !only {
			if line == 0 {
				return "the entrypoint script " + c + " of the image does not end in exec \"$@\", so it is not one that only starts the program; it is kept"
			}
			return fmt.Sprintf("the entrypoint script %s of the image does more than start the program (line %d is not one the row recognises), so it is not replaced", c, line)
		}
		return ""
	}
	why := "the entrypoint script " + entry[0] + " of the image was not found in the observed container (looked for in " + strings.Join(entrypointCandidates(img), ", ") + ")"
	if len(skipped) > 0 {
		why += "; the files without an execute bit were skipped, as docker does: " + strings.Join(skipped, ", ")
	}
	return why + ", so it cannot be told that it only starts the program; it is not replaced"
}
