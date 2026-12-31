// Package gen turns a parsed docker-compose.yml, plus what was observed from
// the image of each service, into a plan.Plan: one package manifest per
// service, the compose.yaml that "ops compose up" reads, and a report.
//
// The rules are generic. Nothing is decided by the name of a program or of an
// image; the one place that looks at the name of the program to add something
// is the dotnet note (hub rows are chosen for a program, and that is another
// matter). Whatever does not convert is written to the report with its key
// and the reason, and is never dropped in silence. What comes out is what was
// observed, to be reviewed; Render says so on its first line.
package gen

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/dockerfile"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/spec/apache"
	"github.com/AngeloRubens/dock2nano/internal/spec/django"
	"github.com/AngeloRubens/dock2nano/internal/spec/gunicorn"
	"github.com/AngeloRubens/dock2nano/internal/spec/uvicorn"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// maxListed is how many names a report line lists before "and N more".
const maxListed = 20

// maxPkgLen is the longest package name: a tap device is named after it.
const maxPkgLen = 15

// goarch is runtime.GOARCH; tests replace it.
var goarch = runtime.GOARCH

// ServiceInput is what is known about one service besides the compose file.
type ServiceInput struct {
	// Observed is the result of observing the image of the service. A service
	// whose Observed is nil is reported as not converted.
	Observed *observe.Result

	// Image is the configuration of the image. It may be nil.
	Image *docker.ImageConfig

	// Stage is the final stage of the Dockerfile of the service, when the
	// service is built from one. It may be nil.
	Stage *dockerfile.Stage

	// HubItems are the report items about the hub of ops packages for this
	// service (see ApplyHubRecipe); they are added to the report as they are.
	HubItems []plan.Item

	// HubWhole is set when the package of the hub was used whole: the files of
	// the observed image are not in the package, so binds and secrets that were
	// carried through its sysroot are not carried, and the program and its
	// arguments are those of the package.
	HubWhole bool

	// HubRestartNote is what the row of the required builds says about a restart
	// of the package; it is added to the restart item of a service with a
	// restart policy. Empty when the row says nothing.
	HubRestartNote string

	// PostUpUse is what the script that the user runs after "ops compose up"
	// is made from (see PostUpScript); nil when the package was not used whole.
	// The generator fills it, because the name of the instance is known only
	// there.
	PostUpUse *HubUse

	// StartMode is set when the table of start modes matched the program of the service: it was
	// observed again with the arguments of the row, or the row was not applied (Skipped says why).
	StartMode *StartMode

	// MinVolume is the least size of the writable volume the hub recipe for the
	// program asks for ("200m"); empty when there is none.
	MinVolume string

	// MinVolumeEvidence says what was seen that the size is for.
	MinVolumeEvidence string
}

// StartMode says what the table of start modes (hints/hub-tables.yaml, single_process) did for a
// service.
type StartMode struct {
	// Program is the name of the program, the key of the row.
	Program string
	// Args are the arguments of the row that were added to the command.
	Args []string
	// When are the arguments the program was observed with.
	When []string
	// Evidence is the text of the row.
	Evidence string
	// Skipped is why the row was not applied (a command of the user); empty when it was.
	Skipped string
	// Replace is the command of a row that replaces the observed command (start_command), as
	// words; empty for a row of added arguments, and when no command could be built.
	Replace []string
	// Reason says why the program starts several processes, for a row that replaces the command.
	Reason string
	// EntrypointWas is the entrypoint of the image when the start mode REPLACED it (the command
	// is then the new entrypoint and the command of the image is cleared); nil otherwise.
	EntrypointWas []string
	// ByOption is true when the program showed several processes by an option of its command line
	// (haproxy -W) and no child process was observed.
	ByOption bool
	// Assumed says which value of the command was not found in the command line and was assumed
	// (the bind of gunicorn); empty when none was.
	Assumed string
}

// Input is everything Generate needs.
type Input struct {
	// Project is the parsed compose file.
	Project *compose.Project

	// Dir is the directory of the compose file; relative paths are resolved
	// against it.
	Dir string

	// Services holds the input of each service by its compose name. A service
	// without an entry is reported as not converted.
	Services map[string]ServiceInput

	// Skipped holds, by compose name, the reason a service was not prepared
	// (for example that its image could not be built). A service with a
	// reason is reported as unsupported with that reason.
	Skipped map[string]string

	// ShortNames writes dns_search: [service] in compose.yaml. Only an ops that includes
	// nanovms/ops#1815 reads it, and there the bare package names resolve by default anyway.
	// A released ops (0.1.47 has no dns_search in its source, read there, not run) ignores it.
	ShortNames bool

	// KeepVolumes keeps the data of named volumes in ops volumes (--volumes): see volumes.go.
	KeepVolumes bool

	// VolumeRefusal, when not empty, is why no volume can be kept in this run. Read only with
	// KeepVolumes.
	VolumeRefusal string

	// ProjectNameFrom says where the project name came from, for the report of the kept
	// volumes. Read only with KeepVolumes.
	ProjectNameFrom string

	// VariableSources holds, by compose name, the indexes of the volume entries of the service
	// whose source held a variable in the file. Read only with KeepVolumes.
	VariableSources map[string]map[int]bool

	// ToolName is the name of the tool, for the commands the report suggests. When it is empty
	// the text {tool} is written in its place.
	ToolName string

	// Arch is the architecture of the packages, "amd64" or "arm64". The default
	// is that of the machine that runs the tool; for any other machine it is
	// an error.
	Arch string

	// HostEnv looks up a variable for the values of environment, env_file,
	// command and entrypoint: the environment of the machine that runs the
	// tool and, behind it, the .env file beside the compose file (the caller
	// builds it). The default is os.LookupEnv.
	HostEnv func(string) (string, bool)

	// ReadFile reads a file, for env_file and for the configuration files of the sysroots. The
	// default is os.ReadFile.
	ReadFile func(string) ([]byte, error)

	// Stat tells whether a host path exists, for bind mounts. The default is
	// os.Stat.
	Stat func(string) (fs.FileInfo, error)
}

type generator struct {
	in   Input
	plan *plan.Plan
}

func (g *generator) add(service string, kind plan.Kind, key, msg string) {
	g.plan.Report = append(g.plan.Report, plan.Item{Service: service, Kind: kind, Key: key, Message: msg})
}

// Generate builds the plan. It returns an error for input that cannot be
// converted at all: a depends_on cycle, a depends_on on a service that does
// not exist, a service name that cannot be a package name, a service whose
// observation found no program, or an architecture that is not amd64 or arm64. When no
// service could be converted it returns the plan, with the report filled, and
// an error.
func Generate(in Input) (*plan.Plan, error) {
	if in.Project == nil {
		return nil, errors.New("no compose project")
	}
	if in.Arch == "" {
		switch goarch {
		case "amd64", "arm64":
			in.Arch = goarch
		default:
			return nil, fmt.Errorf("the architecture %s of this machine is not supported; set the architecture to amd64 or arm64", goarch)
		}
	}
	// ops maps every architecture but arm64 to amd64 and would look in the
	// wrong folder, so whatever the source of the value, it is checked here.
	if in.Arch != "amd64" && in.Arch != "arm64" {
		return nil, fmt.Errorf("the architecture %q is not supported; it must be amd64 or arm64", in.Arch)
	}
	if in.HostEnv == nil {
		in.HostEnv = os.LookupEnv
	}
	if in.ReadFile == nil {
		in.ReadFile = os.ReadFile
	}
	if in.Stat == nil {
		in.Stat = os.Stat
	}
	ordered, err := order(in.Project)
	if err != nil {
		return nil, err
	}
	g := &generator{in: in, plan: &plan.Plan{Arch: in.Arch, KeepVolumes: in.KeepVolumes}}
	if in.ShortNames {
		g.plan.Compose.DNSSearch = []string{"service"}
	}
	project := projectName(in)
	for _, u := range in.Project.Unknown {
		g.add("", plan.Unsupported, u, "this top-level key of the compose file is not converted")
	}
	skipped := map[string]bool{}
	var converted []*compose.Service
	var convertedNames []string
	for _, s := range ordered {
		si, ok := in.Services[s.Name]
		if key, msg := g.skipReason(s, si, ok); key != "" {
			skipped[s.Name] = true
			g.add(s.Name, plan.Unsupported, key, msg)
			continue
		}
		converted = append(converted, s)
		convertedNames = append(convertedNames, s.Name)
	}
	pkgOf, nameItems, err := PackageNames(in.Project, convertedNames)
	if err != nil {
		return nil, err
	}
	g.plan.Report = append(g.plan.Report, nameItems...)
	folders := map[string]string{}
	for _, s := range converted {
		svc, err := g.service(s, in.Services[s.Name], skipped, pkgOf[s.Name])
		if err != nil {
			return nil, err
		}
		svc.PackageName = folderName(project, s.Name)
		if other, dup := folders[svc.PackageName]; dup {
			return nil, fmt.Errorf("services %q and %q both become the package folder %q", other, s.Name, svc.PackageName)
		}
		folders[svc.PackageName] = s.Name
		g.plan.Services = append(g.plan.Services, *svc)
		g.plan.Compose.Packages = append(g.plan.Compose.Packages, plan.ComposePackage{Pkg: pkgOf[s.Name], Name: svc.PackageName, Local: true, Arch: in.Arch, BaseVolumeSz: svc.Manifest.BaseVolumeSz})
	}
	g.networkNote(pkgOf)
	g.startOrderNote()
	g.nameAtStartNote(pkgOf)
	g.envNote()
	g.volumesNote()
	if len(g.plan.Services) == 0 {
		return g.plan, errors.New("no service could be converted: see the report")
	}
	return g.plan, nil
}

// skipReason returns the key and the message of the report item when the
// service is not converted at all, and an empty key otherwise.
func (g *generator) skipReason(s *compose.Service, si ServiceInput, ok bool) (key, msg string) {
	switch {
	case len(s.Profiles) > 0:
		return "profiles", "the service has profiles (" + strings.Join(s.Profiles, ", ") + "), so it starts only with --profile; it is not converted"
	case s.Replicas != nil && *s.Replicas == 0:
		return "replicas", "the service has 0 replicas; it is not converted"
	case g.in.Skipped[s.Name] != "":
		return "service", g.in.Skipped[s.Name] + "; it is not converted"
	case !ok || si.Observed == nil:
		return "service", "the service was not observed (no image to observe or the observation was not run); it is not converted"
	}
	return "", ""
}

// order sorts the services by depends_on, keeping the file order for ties.
func order(p *compose.Project) ([]*compose.Service, error) {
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
		progress := false
		for _, s := range p.Services {
			if placed[s.Name] || !depsPlaced(s, placed) {
				continue
			}
			placed[s.Name] = true
			out = append(out, s)
			progress = true
			break
		}
		if !progress {
			break
		}
	}
	if len(out) == len(p.Services) {
		return out, nil
	}
	// What is left holds the cycles and what hangs behind them. Drop the
	// services nothing left depends on, until only the cycles stay.
	left := map[string]bool{}
	for _, s := range p.Services {
		if !placed[s.Name] {
			left[s.Name] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for name := range left {
			needed := false
			for other := range left {
				if other == name {
					continue
				}
				for _, d := range p.Service(other).DependsOn {
					if d.Service == name {
						needed = true
					}
				}
			}
			if !needed && !dependsOnSelf(p.Service(name)) {
				delete(left, name)
				changed = true
			}
		}
	}
	var names []string
	for _, s := range p.Services {
		if left[s.Name] {
			names = append(names, s.Name)
		}
	}
	return nil, fmt.Errorf("depends_on forms a cycle between the services %s", strings.Join(names, ", "))
}

func dependsOnSelf(s *compose.Service) bool {
	for _, d := range s.DependsOn {
		if d.Service == s.Name {
			return true
		}
	}
	return false
}

func depsPlaced(s *compose.Service, placed map[string]bool) bool {
	for _, d := range s.DependsOn {
		if !placed[d.Service] {
			return false
		}
	}
	return true
}

// projectName is the compose project name, or the folder of the compose file.
func projectName(in Input) string {
	if in.Project.Name != "" {
		return in.Project.Name
	}
	dir := in.Dir
	if dir == "" {
		dir = "."
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	base := filepath.Base(dir)
	if base == "." || base == string(filepath.Separator) || base == "" {
		return "project"
	}
	return base
}

// folderName is the name of the package folder of a service: the project and
// the service joined by "_", lower-cased, with every character outside
// [a-z0-9_.-] turned into '-' and ".." (which a path would read as the parent)
// turned into ".".
func folderName(project, service string) string {
	name := sanitize(project + "_" + service)
	for strings.Contains(name, "..") {
		name = strings.ReplaceAll(name, "..", ".")
	}
	return name
}

// sanitize lower-cases s and turns every character outside [a-z0-9_.-] into '-'.
func sanitize(s string) string {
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

func (g *generator) service(s *compose.Service, si ServiceInput, skipped map[string]bool, pkg string) (*plan.Service, error) {
	obs := si.Observed
	if obs.Program == "" {
		return nil, fmt.Errorf("service %q: the observation found no program to run", s.Name)
	}
	m := plan.Manifest{Program: obs.Program}
	// argv[0] stays as the program saw it: a multi-call binary such as busybox
	// picks what to do from it ("httpd" is a link to /bin/busybox-extras).
	m.Args = slices.Clone(obs.Argv)
	if len(m.Args) == 0 {
		m.Args = []string{obs.Program}
	}
	// nanos starts the program in "/"; ops would look for a host file named
	// like Args[1] in its own working directory and copy it into the image.
	m.DisableArgsCopy = true
	msg := "program " + obs.Program
	if n := len(m.Args) - 1; n > 0 {
		msg += fmt.Sprintf(" and %d arguments, which are in package.manifest", n)
	}
	if si.HubWhole {
		g.add(s.Name, plan.Observed, "program", msg+" (those of the package of the hub, used whole; they were not observed from your image)")
	} else {
		g.add(s.Name, plan.Observed, "program", msg+" (observed from the image; the choice of the program is an estimate)")
	}

	g.replicas(s)
	m.Env = g.env(s, si)
	g.ports(s, si, &m, pkg)
	kept := g.volumes(s, si, &m)
	g.restart(s, si, &m)
	g.dependencies(s, skipped)
	g.healthcheck(s, si)
	g.networks(s)
	g.identity(s, si, obs, &m)
	// the files of the image are not those of a package of the hub used whole
	if !si.HubWhole {
		g.sysname(s, obs, &m)
	}
	g.waitForAddress(s, skipped, &m)
	g.unknown(s, si)
	g.observed(s, obs, pkg)
	g.startMode(s, si)
	g.plan.Report = append(g.plan.Report, si.HubItems...)
	m.BaseVolumeSz = volumeSize(obs.Sysroot)
	if si.MinVolume != "" {
		m.BaseVolumeSz = volumeAtLeast(m.BaseVolumeSz, si.MinVolume)
		g.add(s.Name, plan.Note, "hub volume", "the table of this tool (hints/hub-tables.yaml) asks for a writable volume of at least "+si.MinVolume+" for this program ("+si.MinVolumeEvidence+"; the size is the total size of the volume, not a measure of free space, and was seen for that one version only); the package has "+m.BaseVolumeSz)
	}
	svc := &plan.Service{Name: s.Name, Sysroot: obs.Sysroot, Manifest: m, PostUpFile: plan.PostUpName(pkg), Volumes: kept}
	if si.PostUpUse != nil {
		u := *si.PostUpUse
		u.Instance = pkg
		var postUpWhy string
		svc.PostUp, postUpWhy = postUp(u, obs)
		svc.PostUpPreserve = PostUpPreserve(u, obs)
		if svc.PostUp != "" {
			g.add(s.Name, plan.Note, "post-up script", "the script "+svc.PostUpFile+" is written next to compose.yaml. Run it yourself after ops compose up. It looks for the address of the instance "+pkg+" with ops instance list and then ops instance logs, which need the same rights and the same OPS_HOME as ops compose up (sudo env OPS_HOME=... PATH=\"$PATH\"), and sudo drops the variables that the script reads ("+strings.Join(svc.PostUpPreserve, ", ")+") unless they are named in sudo --preserve-env=...: the line of the next steps does that, without a value. As a user that is not root, give the address of the instance as its first argument or in PGHOST")
		} else if postUpWhy != "" {
			g.add(s.Name, plan.Note, "post-up script", "no script "+svc.PostUpFile+" is written: "+postUpWhy)
		}
	}
	return svc, nil
}

func (g *generator) replicas(s *compose.Service) {
	if s.Replicas != nil && *s.Replicas > 1 {
		g.add(s.Name, plan.Unsupported, "replicas", fmt.Sprintf("%d replicas were asked; one instance is generated", *s.Replicas))
	}
}

// env builds the environment: the image, then what Compose gives the service
// (ServiceEnv).
func (g *generator) env(s *compose.Service, si ServiceInput) map[string]string {
	env := map[string]string{}
	for _, e := range si.Observed.Env {
		if name, val, ok := strings.Cut(e, "="); ok && name != "" {
			env[name] = val
		}
	}
	fromService, items := ServiceEnv(s, g.in.Dir, g.in.HostEnv, g.in.ReadFile)
	for k, v := range fromService {
		env[k] = v
	}
	g.plan.Report = append(g.plan.Report, items...)
	if len(env) == 0 {
		return nil
	}
	return env
}

func (g *generator) ports(s *compose.Service, si ServiceInput, m *plan.Manifest, pkg string) {
	for i, p := range s.Ports {
		key := fmt.Sprintf("ports[%d]", p.Index(i))
		proto := p.Protocol
		if proto == "" {
			proto = "tcp"
		}
		if proto != "tcp" && proto != "udp" {
			g.add(s.Name, plan.Unsupported, key, fmt.Sprintf("the protocol %s is not supported by ops; the port %s is not published", proto, p.Target))
			continue
		}
		if strings.Contains(p.Published, "$") || strings.Contains(p.Target, "$") {
			g.add(s.Name, plan.Unsupported, key, "the port holds a variable, which is not interpolated; it is not published")
			continue
		}
		if p.Published == "" {
			g.add(s.Name, plan.Note, key, fmt.Sprintf("port %s/%s is not published; it is reachable only from other services", p.Target, proto))
			continue
		}
		if strings.Contains(p.Published, "-") || strings.Contains(p.Target, "-") {
			g.add(s.Name, plan.Unsupported, key, fmt.Sprintf("the port range %s:%s is not supported (ops reads A-B as host port A to guest port B); it is not published", p.Published, p.Target))
			continue
		}
		if p.HostIP != "" {
			g.add(s.Name, plan.Unsupported, key, fmt.Sprintf("the host address %s is not supported; port %s is published on every address", p.HostIP, p.Published))
		}
		if p.Published != p.Target {
			g.add(s.Name, plan.Unsupported, key, fmt.Sprintf("the port mapping %s:%s is not applied: the service is reachable on the container port %s, on the bridge ops0 at %s and at the address of the instance; the published port %s does not exist (ops does not forward ports in compose mode)", p.Published, p.Target, p.Target, g.dnsName(pkg), p.Published))
		}
		g.add(s.Name, plan.Approximated, key, fmt.Sprintf("reachable at %s and at the address of the instance on the ops0 bridge; not forwarded to the host", g.dnsName(pkg)))
		if proto == "udp" {
			m.RunConfig.UDPPorts = append(m.RunConfig.UDPPorts, p.Target)
		} else {
			m.RunConfig.Ports = append(m.RunConfig.Ports, p.Target)
		}
	}
	var exposed []string
	exposed = append(exposed, s.Expose...)
	if si.Image != nil {
		exposed = append(exposed, si.Image.ExposedPorts...)
	}
	if len(exposed) > 0 {
		g.add(s.Name, plan.Note, "expose", "expose and the EXPOSE of the image ("+listed(exposed)+") do not publish a port; only ports with a published value are published")
	}
}

func (g *generator) volumes(s *compose.Service, si ServiceInput, m *plan.Manifest) (kept []plan.Volume) {
	for i, v := range s.Volumes {
		key := fmt.Sprintf("volumes[%d]", v.Index(i))
		switch {
		case v.Type == "unresolved":
			g.add(s.Name, plan.Unsupported, key, "the source holds a variable, so it is not known whether it is a bind mount or a named volume; it is not converted")
		case v.Type == "bind" && si.HubWhole:
			g.add(s.Name, plan.Unsupported, key, "not carried: the package of the hub is used whole; "+v.Target+" is not in it")
		case v.Type == "bind":
			g.bind(s.Name, key, v)
		case v.Type == "volume" && v.Source == "" && g.in.KeepVolumes:
			g.add(s.Name, plan.Unsupported, key, "anonymous volume at "+v.Target+": --volumes keeps named volumes only; the data is not kept")
		case v.Type == "volume" && v.Source == "":
			g.add(s.Name, plan.Unsupported, key, "anonymous volume at "+v.Target+": nanos has no volumes; the data is not kept")
		case v.Type == "volume" && g.in.KeepVolumes:
			if vol, ok := g.keepVolume(s, si, i, key, m); ok {
				kept = append(kept, vol)
			}
		case v.Type == "volume":
			g.add(s.Name, plan.Unsupported, key, "named volume "+v.Source+" at "+v.Target+": nanos has no volumes; the data is not shared or kept")
		case v.Type == "tmpfs":
			g.add(s.Name, plan.Unsupported, key, "tmpfs at "+v.Target+" is not supported")
		default:
			g.add(s.Name, plan.Unsupported, key, "the volume type "+v.Type+" is not supported")
		}
	}
	if si.Image != nil && len(si.Image.Volumes) > 0 {
		var lost []string
		for _, p := range si.Image.Volumes {
			if !slices.ContainsFunc(kept, func(v plan.Volume) bool { return v.Target == path.Clean(p) }) {
				lost = append(lost, p)
			}
		}
		if len(lost) > 0 {
			g.add(s.Name, plan.Note, "volumes (image)", "the VOLUME paths of the image ("+listed(lost)+") are not kept as volumes")
		}
	}
	return kept
}

func (g *generator) bind(service, key string, v compose.Volume) {
	if strings.Contains(v.Source, ":") {
		g.add(service, plan.Unsupported, key, "the source "+v.Source+" holds ':', which a mapping cannot carry; it is not converted")
		return
	}
	if strings.HasPrefix(v.Source, "~") {
		g.add(service, plan.Unsupported, key, "the source "+v.Source+" starts with ~, which is not expanded; it is not converted")
		return
	}
	host := v.Source
	if !filepath.IsAbs(host) {
		host = filepath.Join(g.in.Dir, host)
	}
	if _, err := g.in.Stat(host); err != nil {
		g.add(service, plan.Unsupported, key, "the host path "+host+" cannot be read ("+err.Error()+"); it is not converted")
		return
	}
	msg := "bind mount " + host + " at " + v.Target + ": only the files the program opened while it was observed are carried; the rest of the directory is not; changes made while running are not written back"
	if v.ReadOnly {
		msg += "; it was read-only, which is not enforced"
	}
	if v.Options != "" {
		msg += "; the options " + v.Options + " are ignored"
	}
	if v.Secret {
		msg = "secret file mounted at " + v.Target + " (" + msg + "); the content of the secret is in the package"
	}
	g.add(service, plan.Approximated, key, msg)
}

func (g *generator) restart(s *compose.Service, si ServiceInput, m *plan.Manifest) {
	switch r := s.Restart; {
	case r == "" || r == "no":
	case r == "always" || r == "unless-stopped" || strings.HasPrefix(r, "on-failure"):
		m.RebootOnExit = true
		msg := "restart " + r + " becomes RebootOnExit: the instance restarts whenever the program exits, whatever the exit code"
		if si.HubWhole && si.HubRestartNote != "" {
			msg += ". " + si.HubRestartNote
		}
		g.add(s.Name, plan.Approximated, "restart", msg)
	default:
		g.add(s.Name, plan.Unsupported, "restart", "the restart policy "+r+" is not known; it is not converted")
	}
}

func (g *generator) dependencies(s *compose.Service, skipped map[string]bool) {
	for _, d := range s.DependsOn {
		key := "depends_on." + d.Service
		if d.Condition != "" && d.Condition != "service_started" {
			g.add(s.Name, plan.Approximated, key, "the condition "+d.Condition+" is kept as start order only; ops compose does not wait for it")
		}
		if skipped[d.Service] {
			g.add(s.Name, plan.Note, key, d.Service+" is not converted, so this service starts without it")
		}
	}
}

// execWaitSecs is the value of exec_wait_for_ip4_secs: nanos waits up to this many seconds for an
// ipv4 address before it starts the program. It is a timeout, not a fixed delay. A string, as ops
// encodes strings, vectors and tuples and not numbers.
const execWaitSecs = "30"

// dependsOnConverted reports whether s depends_on at least one service that is converted.
func dependsOnConverted(s *compose.Service, skipped map[string]bool) bool {
	for _, d := range s.DependsOn {
		if !skipped[d.Service] {
			return true
		}
	}
	return false
}

// hasExecWait reports whether the manifest carries exec_wait_for_ip4_secs.
func hasExecWait(m plan.Manifest) bool {
	_, has := m.ManifestPassthrough["exec_wait_for_ip4_secs"]
	return has
}

// waitTail is the sentence the start order and name at start notes end with: it says whether the
// wait is set for the service and points to the note address wait, so the notes do not contradict it.
func waitTail(m plan.Manifest) string {
	if hasExecWait(m) {
		return "exec_wait_for_ip4_secs " + execWaitSecs + " is set for this service because of its depends_on (see the note address wait)"
	}
	return "declaring depends_on on a converted service makes this tool set exec_wait_for_ip4_secs " + execWaitSecs + " for this service (see the note address wait)"
}

// waitForAddress sets exec_wait_for_ip4_secs in the manifest of a service that depends_on a service
// that is converted: a program that resolves the name of its dependency when it starts (an nginx
// upstream) exits with "host not found" when the guest has no address yet. A service whose
// dependencies are all not converted is not made to wait. It must run after identity(), which
// replaces ManifestPassthrough with a fresh map.
func (g *generator) waitForAddress(s *compose.Service, skipped map[string]bool, m *plan.Manifest) {
	if !dependsOnConverted(s, skipped) {
		return
	}
	m.ManifestPassthrough["exec_wait_for_ip4_secs"] = execWaitSecs
	g.add(s.Name, plan.Note, "address wait", "exec_wait_for_ip4_secs "+execWaitSecs+" is set in the package manifest: nanos waits up to "+execWaitSecs+" seconds for an address before it starts the program (a timeout, not a fixed delay). Measured on nginx only, with an upstream looked up at start: without the option it exited with \"host not found in upstream\" (3 of 3 runs) and with it it started (3 of 3 runs); GitHub Actions runs 44583469624, 44612626939 and 44612633466 on AngeloRubens/dock2nano, nanovms/ops#1813; other programs were not tested. an ops older than nanovms/ops#1816 (merged 2026-11-15; the ops used for the measurement is older) merges the manifests of all packages into one configuration, so the option also reaches the services started after this one; nanovms/ops#1816 is meant to keep it in this service only (not run with this tool)")
}

func (g *generator) healthcheck(s *compose.Service, si ServiceInput) {
	switch h := s.Healthcheck; {
	case h != nil && h.Disable:
	case h != nil:
		msg := "ops compose runs no healthchecks; " + testSummary(h.Test.Shell, h.Test.Exec)
		if opts := healthcheckOptions(s); len(opts) > 0 {
			msg += "; options not converted: " + strings.Join(opts, ", ")
		}
		g.add(s.Name, plan.Unsupported, "healthcheck", msg)
	case si.Stage != nil && si.Stage.Healthcheck != nil && !si.Stage.Healthcheck.None:
		t := si.Stage.Healthcheck.Test
		g.add(s.Name, plan.Unsupported, "healthcheck", "the HEALTHCHECK of the Dockerfile is not run by ops compose; "+testSummary(t.Shell, t.Exec))
	}
}

// healthcheckOptions are the options of the healthcheck of the service that the compose parser
// recorded as not modelled, by name (interval, timeout...). They are named in the healthcheck item
// when there is one, and have no item of their own then.
func healthcheckOptions(s *compose.Service) []string {
	if s.Healthcheck == nil || s.Healthcheck.Disable {
		return nil
	}
	var out []string
	for _, u := range s.Unknown {
		if name, ok := strings.CutPrefix(u, "healthcheck."); ok && healthcheckOptionNames[name] {
			out = append(out, name)
		}
	}
	return out
}

var healthcheckOptionNames = map[string]bool{"interval": true, "timeout": true, "retries": true, "start_period": true, "start_interval": true}

// testSummary describes a healthcheck test by its first word and the number of
// words, because the rest may hold a password.
func testSummary(shell string, exec []string) string {
	w := exec
	if shell != "" {
		w = strings.Fields(shell)
	} else if len(w) > 0 && w[0] == "CMD-SHELL" {
		w = strings.Fields(strings.Join(w[1:], " "))
	} else if len(w) > 0 && (w[0] == "CMD" || w[0] == "NONE") {
		w = w[1:]
	}
	if len(w) == 0 {
		return "the test is empty"
	}
	return fmt.Sprintf("the test starts with %s and has %d words (it is in the file)", w[0], len(w))
}

func (g *generator) networks(s *compose.Service) {
	var extra []string
	for _, n := range s.Networks {
		if n != "default" {
			extra = append(extra, n)
		}
	}
	if len(extra) > 0 {
		g.add(s.Name, plan.Unsupported, "networks", "the networks "+strings.Join(extra, ", ")+" are not converted; every package is on the bridge ops0")
	}
	if s.NetworkMode != "" {
		g.add(s.Name, plan.Unsupported, "network_mode", "network_mode "+s.NetworkMode+" is not converted; every package is on the bridge ops0")
	}
}

// nonRootUser tells whether a user of a file or of an image, "name", "uid" or
// "user:group", is not root.
func nonRootUser(user string) bool {
	u, _, _ := strings.Cut(user, ":")
	return u != "" && u != "root" && u != "0"
}

// numericUser reads "uid" or "uid:gid" with numbers and a uid above zero. gid is -1 when the text has
// none.
func numericUser(user string) (uid, gid int, ok bool) {
	u, gtext, hasGroup := strings.Cut(user, ":")
	uid, err := strconv.Atoi(u)
	if err != nil || uid <= 0 {
		return 0, 0, false
	}
	gid = -1
	if hasGroup {
		if gid, err = strconv.Atoi(gtext); err != nil || gid < 0 {
			return 0, 0, false
		}
	}
	return uid, gid, true
}

func (g *generator) identity(s *compose.Service, si ServiceInput, obs *observe.Result, m *plan.Manifest) {
	if si.HubWhole {
		g.identityWhole(s, si, m)
		return
	}
	composeNonRoot := nonRootUser(s.User)
	// The file may say root while the entrypoint drops to another user, so the observed user wins
	// when it is known. nanos reads uid and gid from the root of the manifest (nanovms/nanos#2189,
	// merged on 2026-10-31, not in release 0.1.56) and tells the program who it is; an older nanos
	// runs the program as root, as before. ops copies ManifestPassthrough into the manifest.
	uid, gid := obs.UID, obs.GID
	imageUser := ""
	if si.Image != nil {
		imageUser = si.Image.User
	}
	// When the user could not be read, a numeric USER of the file (or, without one, of the image)
	// is the next best thing to what was observed.
	fallback := false
	if obs.UID < 0 {
		declared := s.User
		if declared == "" {
			declared = imageUser
		}
		if u, gr, ok := numericUser(declared); ok {
			uid, gid, fallback = u, gr, true
		}
	}
	switch {
	case fallback:
		g.add(s.Name, plan.Approximated, "user", fmt.Sprintf("it was not possible to read which user the program ran as; the numeric user of the %s, uid %d, is set in the package manifest, which a nanos that reads uid and gid from the manifest honours (nanovms/nanos#2189, in master since 2026-10-31, not in release 0.1.56); an older nanos runs the program as root", userSource(s), uid))
	case uid > 0:
		g.add(s.Name, plan.Approximated, "user", fmt.Sprintf("the program ran as uid %d (gid %d) while it was observed; uid and gid are set in the package manifest, which a nanos that reads them from the manifest honours (nanovms/nanos#2189, in master since 2026-10-31, not in release 0.1.56); an older nanos runs the program as root, and a program that refuses to run as root, or that depends on who owns its files, may not work", uid, gid))
	case composeNonRoot:
		g.add(s.Name, plan.Unsupported, "user", "user "+s.User+" is not applied; the user the program ran as could not be read, and nanos runs the program as root")
	}
	if obs.UID < 0 && !fallback && s.User == "" && nonRootUser(imageUser) {
		g.add(s.Name, plan.Unsupported, "user", fmt.Sprintf("the program was started as user %s in the image; it was not possible to read which user it ran as; nanos runs everything as root", imageUser))
	}
	// nanos reads "cwd" from the root of the manifest and changes to it before
	// it starts the program; ops copies ManifestPassthrough into the manifest of
	// the package. It is written for every service, "/" when the directory is
	// not known: ops compose reads all manifests into one configuration, and a
	// map merges, so the cwd of one service would stay set for the next.
	cwd := obs.WorkingDir
	if cwd == "" {
		cwd = "/"
	}
	m.ManifestPassthrough = map[string]any{"cwd": cwd}
	if uid > 0 {
		// strings: the writer of the file system in ops encodes strings, vectors and tuples, and
		// nanos reads the number from the text
		m.ManifestPassthrough["uid"] = strconv.Itoa(uid)
		if gid >= 0 {
			m.ManifestPassthrough["gid"] = strconv.Itoa(gid)
		}
	}
	switch {
	case s.WorkingDir != "" && path.Clean(s.WorkingDir) != path.Clean(cwd):
		g.add(s.Name, plan.Unsupported, "working_dir", "working_dir "+s.WorkingDir+" of the file is not applied: the program was observed in "+cwd+", and cwd "+cwd+" is set in the package manifest")
	case cwd == "/":
	case s.WorkingDir != "":
		g.add(s.Name, plan.Converted, "working_dir", "cwd "+cwd+" is set in the package manifest (working_dir of the file, as observed)")
	default:
		g.add(s.Name, plan.Approximated, "working_dir", "cwd "+cwd+" is set in the package manifest (the working directory of the image, as observed)")
	}
}

// sysname makes uname answer "Linux", as it did in the container, for a package that has the class
// library of a JDK 8 or older: nanos answers "Nanos" unless the manifest has uname.sysname, and
// those JDKs choose their file system provider from os.name when they run and stop with
// "AssertionError: Platform not recognized". Other programs keep the answer of nanos: what they do
// with "Linux" (a JDK 11 or later loads native transports by os.name) was not measured. It must run
// after identity(), which replaces ManifestPassthrough with a fresh map.
func (g *generator) sysname(s *compose.Service, obs *observe.Result, m *plan.Manifest) {
	jar := classLibrary(obs.Sysroot)
	if jar == "" {
		return
	}
	m.ManifestPassthrough["uname"] = map[string]any{"sysname": "Linux"}
	g.add(s.Name, plan.Approximated, "uname", "the package has "+jar+", the class library of a JDK 8 or older: uname.sysname Linux is set in the package manifest, so that uname answers Linux as in the container. Without it nanos answers Nanos and that JVM stops with \"AssertionError: Platform not recognized\". Every program of this guest sees Linux. With an ops older than nanovms/ops#1816 the setting can also reach the services started after this one")
}

// classLibrary is the path, inside the image, of the first lib/rt.jar of the sysroot that has the
// native libraries of a JDK 8 or older beside it, or "". JDK 9 and later have no rt.jar, and an
// application can have a lib/rt.jar of its own. Links are not followed: the file they lead to is
// met where it is.
func classLibrary(sysroot string) string {
	if sysroot == "" {
		return ""
	}
	r, err := os.OpenRoot(sysroot)
	if err != nil {
		return ""
	}
	defer r.Close()
	found := ""
	// a directory that cannot be read is skipped
	_ = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() && d.Name() == "rt.jar" && path.Base(path.Dir(p)) == "lib" && hasNativeLibs(r, path.Dir(p)) {
			found = "/" + p
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// hasNativeLibs reports whether lib has <arch>/libjava.so or <arch>/server/libjvm.so, the layout of
// a JRE 8 (lib of the JRE, jre/lib of the JDK).
func hasNativeLibs(r *os.Root, lib string) bool {
	entries, err := fs.ReadDir(r.FS(), lib)
	if err != nil {
		return false
	}
	for _, e := range entries {
		for _, so := range []string{"libjava.so", "server/libjvm.so"} {
			if _, err := r.Lstat(path.Join(lib, e.Name(), so)); err == nil {
				return true
			}
		}
	}
	return false
}

// identityWhole says who the package of the hub runs as, and where. It is
// root, in /, whatever the file or the image say: nothing about the user or the
// directory was observed from the program of the package.
func (g *generator) identityWhole(s *compose.Service, si ServiceInput, m *plan.Manifest) {
	m.ManifestPassthrough = map[string]any{"cwd": "/"}
	var dropped []string
	if nonRootUser(s.User) {
		dropped = append(dropped, "user "+s.User+" of the compose file")
	}
	if si.Image != nil {
		if nonRootUser(si.Image.User) {
			dropped = append(dropped, "the user "+si.Image.User+" of the image")
		}
		if wd := si.Image.WorkingDir; wd != "" && path.Clean(wd) != "/" {
			dropped = append(dropped, "the working directory "+wd+" of the image")
		}
	}
	if wd := s.WorkingDir; wd != "" && path.Clean(wd) != "/" {
		dropped = append(dropped, "working_dir "+wd+" of the compose file")
	}
	if len(dropped) == 0 {
		g.add(s.Name, plan.Note, "user", "the package of the hub runs as root in /; neither the compose file nor the image names another user or directory")
		return
	}
	g.add(s.Name, plan.Unsupported, "user", "the package of the hub runs as root in /, as its recipe says; not applied: "+strings.Join(dropped, "; "))
}

// unknown reports what the parsers recorded as not modelled.
func (g *generator) unknown(s *compose.Service, si ServiceInput) {
	folded := map[string]bool{}
	for _, name := range healthcheckOptions(s) {
		folded["healthcheck."+name] = true
	}
	for _, u := range s.Unknown {
		if folded[u] {
			continue
		}
		g.add(s.Name, plan.Unsupported, u, "this key of the service is not converted")
	}
	if si.Stage != nil {
		for _, u := range si.Stage.Unknown {
			if what, ok := variableNote(u); ok {
				g.add(s.Name, plan.Note, "dockerfile", what+" holds a variable; the value in the package is the one observed while the image ran")
				continue
			}
			g.add(s.Name, plan.Unsupported, "dockerfile", "not converted: "+u)
		}
	}
}

// variableNote recognizes the entries of the Dockerfile parser of the form
// "line N: <instruction> holds a variable (kept as written)" and returns the instruction.
func variableNote(u string) (string, bool) {
	rest := u
	if strings.HasPrefix(rest, "line ") {
		if _, after, ok := strings.Cut(rest, ": "); ok {
			rest = after
		}
	}
	what, ok := strings.CutSuffix(rest, " holds a variable (kept as written)")
	return what, ok && what != ""
}

// isDotnet says whether the program of the observation is the .NET host (dotnet), or a file under
// the directories where the images of Microsoft put the runtime, or the package has libcoreclr.so
// beside the program or in a shared framework directory. An app that has libcoreclr.so beside it
// or in a shared framework directory is seen; a single-file bundle with no libcoreclr.so in the
// package is not.
func isDotnet(obs *observe.Result) bool {
	if path.Base(obs.Program) == "dotnet" {
		return true
	}
	for _, dir := range []string{"/usr/share/dotnet/", "/usr/lib/dotnet/"} {
		if strings.HasPrefix(obs.Program, dir) {
			return true
		}
	}
	if obs.Sysroot == "" {
		return false
	}
	// the root does not follow a link out of the sysroot (an absolute link would lead to the
	// files of this machine)
	r, err := os.OpenRoot(obs.Sysroot)
	if err != nil {
		return false
	}
	defer r.Close()
	// the runtime library is beside the program, or in a shared framework directory of the package
	if rel := path.Join(strings.TrimPrefix(path.Dir(obs.Program), "/"), "libcoreclr.so"); filepath.IsLocal(filepath.FromSlash(rel)) {
		if _, err := r.Lstat(filepath.FromSlash(rel)); err == nil {
			return true
		}
	}
	for _, base := range []string{"usr/share/dotnet", "usr/lib/dotnet", "usr/lib64/dotnet", "opt/dotnet"} {
		// the pattern is relative to the sysroot, so that the path of the sysroot is never a pattern
		pat := path.Join(base, "shared", "Microsoft.NETCore.App", "*", "libcoreclr.so")
		if m, err := fs.Glob(r.FS(), pat); err == nil && len(m) > 0 {
			return true
		}
	}
	return false
}

func (g *generator) observed(s *compose.Service, obs *observe.Result, pkg string) {
	if obs.LocalNames {
		g.add(s.Name, plan.Note, "hosts", "the /etc/hosts of the container is not carried (docker writes it for that container); the package gets one that names localhost")
	}
	if obs.HostnameMade != "" {
		who := fmt.Sprintf("The name of the service (%s) is not mapped there", s.Name)
		dns := ""
		if pkg != s.Name {
			who = fmt.Sprintf("The name of the service (%s) and its package name (%s) are not mapped there", s.Name, pkg)
			dns = fmt.Sprintf(" (the DNS of ops answers the package name, not the service name %s)", s.Name)
		}
		g.add(s.Name, plan.Note, "hostname", fmt.Sprintf("the machine is named %s: the package gets /etc/hostname %s and an /etc/hosts with a line naming it on 127.0.0.1. %s: peers reach it as %s.service (and %s with an ops that includes nanovms/ops#1815)%s, which the DNS of ops answers with the address of the machine, so a program configured with that name does not find loopback behind it. Without the file nanos names the guest after its address (192-168-33-209) and nothing resolves that name, and a program that looks up its own host name (WildFly in InetAddress.getLocalHost(), ASP.NET in Dns.GetHostEntry) fails. The other way round: a program that announces the address of its own host name (Cassandra with listen_address unset, the default advertised listener of Kafka, the node names of RabbitMQ and Hazelcast) is expected to announce loopback or %s with no error, where before it failed loudly with UnknownHostException; set its advertised address to %s.service. The name %s itself was not measured; the measured rows used the name of the service. Not measured either: naming the machine %s.service with no line in /etc/hosts", obs.HostnameMade, obs.HostnameMade, who, pkg, pkg, dns, obs.HostnameMade, pkg, obs.HostnameMade, pkg))
	}
	if isDotnet(obs) {
		g.add(s.Name, plan.Note, "dotnet", "the program is a .NET one: in the 9 measured rows (the ASP.NET sample, with DOTNET_EnableWriteXorExecute=0 DOTNET_TieredCompilation=0 DOTNET_TieredPGO=0 DOTNET_gcConcurrent=0 DOTNET_gcServer=0, kvm, and the library or the framework directory copied into the package) 3 started the server, 5 stopped with signal 11 (a page fault in the CLR) and 1 did neither; only one row answered 200. A library that the CLR loads only when an exception is thrown (Microsoft.AspNetCore.Diagnostics.Abstractions.dll) is not carried unless the observation reaches that path. The start is not reliable: review the output")
	}
	if obs.TmpMade {
		g.add(s.Name, plan.Note, "tmp", "the package carries an empty /tmp: nanos has none, and a program that makes a temporary file there stops at the first try (PHP: OPcache makes its lock file there, and php -S, php-fpm and apache with mod_php end with \"Unable to create lock file: No such file or directory\" without it)")
	}
	if len(obs.ApacheLogs) > 0 {
		var parts, kinds []string
		var rewritten, removed bool
		for _, c := range obs.ApacheLogs {
			if c.Directive == "link" {
				removed = true
				parts = append(parts, fmt.Sprintf("the link %s to %s was removed", c.File, c.Old))
				continue
			}
			rewritten = true
			parts = append(parts, fmt.Sprintf("%s in %s: %s -> %s", c.Directive, c.File, c.Old, c.New))
		}
		if rewritten {
			kinds = append(kinds, "directives whose target is a console stream were rewritten to files under the logs directory of the ServerRoot")
		}
		if removed {
			kinds = append(kinds, "a link of the logs directory to the console was removed")
		}
		g.add(s.Name, plan.Approximated, "apache logs", "nanos has no /proc/self/fd, /dev/stdout or /dev/stderr, and apache stops at its configuration check when a log directive names one of them (AH02291, AH00014; the console of run 47316208328, httpd-alpine trials, ends with AH02291 Cannot access directory '/proc/self/fd/'). In the copy of the configuration that the package carries (not in your files or your image) these changes were made: "+strings.Join(kinds, ", and ")+": "+strings.Join(parts, "; ")+". The logs no longer reach the console of the guest: they are in files of the guest, which has no way to read them out, so to see them run a build whose configuration logs to a file you can reach or read the guest by other means. Review it. Other log targets (real files, syslog) were left as they are")
	}
	if len(obs.MachineFiles) > 0 {
		msg := "the package carries " + strings.Join(obs.MachineFiles, ", ") + " of /proc, /sys or /dev, which nanos does not provide, as files of ours: one processor in cpuinfo, 0-63 as the processors a machine could have, an empty directory for /dev/shm. /dev/shm is written on any architecture; cpuinfo, cpu/possible and the stat files on x86_64 only (on arm64 the kernel answers for cpuinfo itself)"
		if slices.Contains(obs.MachineFiles, "/proc/self/stat") {
			msg += ". For node the package carries /proc/self/stat, whether or not the program was seen opening it: a fixed line with a resident memory of 16 MiB and times of zero, so process.memoryUsage().rss is not real"
		}
		g.add(s.Name, plan.Note, "machine", msg)
	}
	if obs.StoppedEarly {
		status := strconv.Itoa(obs.ExitCode)
		if obs.StopStatus != "" {
			// "unknown (docker wait: ...)" says why there is no number
			status = obs.StopStatus
		}
		msg := fmt.Sprintf("the container stopped with status %s before the end of the observation, so what was observed is not a running server; the program chosen is the last one it started", status)
		if head := observe.LogDigest(obs.StoppedLog, obs.StoppedHeadBytes); head != "" {
			msg += ". Log: " + head
		}
		g.add(s.Name, plan.Unsupported, "observation", msg)
	}
	g.answeredPortsNote(s, obs)
	for _, w := range obs.Warnings {
		// the warning of the stop holds the digest of the log, which the item of the observation
		// above holds already: one copy is enough in the report
		// (exactly that entry: the warnings of the hub that begin with the same words stay)
		if obs.StoppedEarly && obs.StopWarning != "" && w == obs.StopWarning && observe.LogDigest(obs.StoppedLog, obs.StoppedHeadBytes) != "" {
			if obs.StoppedUsage {
				g.add(s.Name, plan.Note, "observe", observe.UsageNote)
			}
			continue
		}
		g.add(s.Name, plan.Note, "observe", w)
	}
	if len(obs.ConfigurationFiles) > 0 {
		g.add(s.Name, plan.Observed, "configuration files", "files the program reads that you are likely to replace: "+listed(obs.ConfigurationFiles))
	}
	if len(obs.CreatedAtRuntime) > 0 {
		g.add(s.Name, plan.Observed, "created at runtime", "files the program created while it ran: "+listed(obs.CreatedAtRuntime))
	}
	if obs.Vanished > 0 {
		g.add(s.Name, plan.Note, "vanished", fmt.Sprintf("%d files that the program created while it ran were gone when the observation ended (temporary files); they are not in the package", obs.Vanished))
	}
	launcher := g.launcherNote(s, obs)
	g.passedOverNote(s, obs)
	if obs.JDKLibs > 0 {
		g.add(s.Name, plan.Note, "jdk native libraries", fmt.Sprintf("the .so files of the JDK that the observation did not open are carried too (%s; %d files in all) because a code path that the observation did not run can load another one (measured: libextnet.so with Netty on Halo). --no-jdk-libs carries only the ones that were opened", obs.JDKLibDir, obs.JDKLibs))
	}
	supervisor := g.supervisorNote(s, obs)
	if trace.IsInit(obs.Program) {
		g.add(s.Name, plan.Unsupported, "init kept", fmt.Sprintf("the program is an init (%s): the observation kept it as the program: it found no single program that the init had started and that was still running (the container may have stopped, or the init started none or several). An init starts its program as a child process, which nanos cannot do, so the package may not start. Run the program the init starts directly: command: in the compose file, or --command SERVICE=CMD with the entrypoint of the image removed (entrypoint: [] in the compose file)", path.Base(obs.Program)))
		supervisor = true
	}
	g.childLauncherNote(s, obs, supervisor)
	if obs.Children > 0 {
		msg := fmt.Sprintf("the program started %d child processes while it was observed (fork/clone); nanos runs a single process and has no fork, so the program may not start or may not work; threads are fine. Many servers have an option to run in one process (for example no master process); see the documentation of the program", obs.Children)
		if launcher {
			msg += ". The program is a launcher: see the launcher item"
		}
		if supervisor {
			msg += ". The program is a supervisor: see the supervisor item"
		}
		if note := g.singleProcessNote(s, obs); note != "" {
			msg += ". " + note
		}
		g.add(s.Name, plan.Unsupported, "processes", msg)
	}
}

// startMode reports what the table of start modes did for the service.
func (g *generator) startMode(s *compose.Service, si ServiceInput) {
	sm := si.StartMode
	if sm == nil {
		return
	}
	if len(sm.Replace) > 0 || sm.Reason != "" {
		g.startModeReplaced(s, sm)
		return
	}
	when, args := strings.Join(sm.When, " "), strings.Join(sm.Args, " ")
	if sm.Skipped != "" {
		g.add(s.Name, plan.Note, "start mode", fmt.Sprintf("the table of this tool (hints/hub-tables.yaml, single_process.%s) would add %s to %s when it is started with %s, and it was not applied: %s. The program is run as you wrote it, and may start several processes, which nanos cannot do", sm.Program, args, sm.Program, when, sm.Skipped))
		return
	}
	g.add(s.Name, plan.Approximated, "start mode", fmt.Sprintf("%s starts several processes (fork), which nanos cannot do, and the service started it with %s (what its start script runs). The table of this tool (hints/hub-tables.yaml, single_process.%s) adds %s: the service was observed again with it and the package runs it that way; the observed command line of your image is not the one of the package. Evidence of the row: %s. It was measured on one image only and is not known for others: review it. --command or command: for the service keeps your command, and --no-hub turns the table off", sm.Program, when, sm.Program, args, sm.Evidence))
}

// startModeReplaced reports a row of the table that replaces the command (django, gunicorn with
// the worker class of uvicorn).
func (g *generator) startModeReplaced(s *compose.Service, sm *StartMode) {
	if sm.Skipped != "" {
		g.add(s.Name, plan.Note, "start mode", fmt.Sprintf("the table of this tool (hints/hub-tables.yaml, single_process.%s) has a command that runs %s in one process, built from the observed command line, and it was not applied: %s. The program is run as you wrote it, and may start several processes, which nanos cannot do", sm.Program, sm.Program, sm.Skipped))
		return
	}
	what := "REPLACES the command with " + strings.Join(sm.Replace, " ")
	if len(sm.EntrypointWas) > 0 {
		what = "REPLACES the entrypoint of the image (" + strings.Join(sm.EntrypointWas, " ") + ") with " + strings.Join(sm.Replace, " ") + " and clears the command of the image"
	}
	reason := sm.Reason
	if sm.Assumed != "" {
		reason += "; " + sm.Assumed
	}
	g.add(s.Name, plan.Approximated, "start mode", fmt.Sprintf("%s starts several processes, which nanos cannot do: %s. The table of this tool (hints/hub-tables.yaml, single_process.%s) %s, built from the observed command line (only the words it knows are carried): the service was observed again with it and the package runs it that way; the observed command line of your image is not the one of the package. Evidence of the row: %s. The evidence of the row names the projects and fixtures it was measured on, and the behaviour is not known for other images: review it. --command or command: for the service keeps your command, an entrypoint: of the compose file keeps your entrypoint, and --no-hub turns the table off", sm.Program, reason, sm.Program, what, sm.Evidence))
}

// singleProcessNote says, for a program that is known to start more than one process (the
// development server of django, uvicorn with workers, gunicorn, httpd, apache2), which option
// runs it in one process, with the command to copy, built from the observed command line. Nothing is applied: the
// text says that the command is a guess to review. It is "" for any other program. No command is
// given when the service has an entrypoint that the command does not start with (--command
// replaces the command, not the entrypoint), or when a word cannot be quoted safely.
func (g *generator) singleProcessNote(s *compose.Service, obs *observe.Result) string {
	p, ok := singleProcessPlan(obs)
	if !ok {
		return ""
	}
	if p.Skipped != "" {
		return p.Reason + "; " + p.Skipped
	}
	if len(p.Words) == 0 {
		return p.Reason + "; no command is suggested"
	}
	words := p.Words
	var img *docker.ImageConfig
	if in, ok := g.in.Services[s.Name]; ok {
		img = in.Image
	}
	lookup := g.in.HostEnv
	if lookup == nil {
		lookup = func(string) (string, bool) { return "", false }
	}
	ep, cmd, err := EffectiveCommand(s, img, lookup)
	all := append(append([]string{}, derefWords(ep)...), cmd...)
	// a console script started through its shebang line (/usr/local/bin/python3 /usr/local/bin/uvicorn
	// app:app) is the command of the service as it is written (uvicorn app:app)
	observed := obs.Argv
	if err == nil && shebangOf(observed, all) {
		if len(words) >= 2 && words[0] == observed[0] && words[1] == observed[1] {
			words = append([]string{all[0]}, words[2:]...)
		}
		observed = append([]string{all[0]}, observed[2:]...)
	}
	entrypointStays := false
	switch {
	case err != nil:
		return p.Reason + "; no command is suggested, because the entrypoint of the service could not be read"
	case p.Requires != "" && !slices.ContainsFunc(all, func(w string) bool {
		// a word of its own: not a piece of a shell script
		return path.Base(w) == p.Requires && !strings.ContainsAny(w, " \t\n;&|$")
	}):
		return p.Reason + "; no command is suggested, because the service does not start the program through " + p.Requires + ", which the command was written for"
	case ep != nil && len(*ep) == 1 && slices.Contains(p.Entry.Stay, path.Base((*ep)[0])):
		// the entrypoint stays and runs the command: measured with this one
		entrypointStays = true
	case ep != nil && len(*ep) > 0:
		if !slices.Equal(words[:min(len(*ep), len(words))], *ep) {
			return p.Reason + "; no command string is given, because the service has an entrypoint that the observed command does not start with: --command replaces the command and keeps the entrypoint, so a command written after the entrypoint may still work if the entrypoint execs its arguments, but that was not checked"
		}
		words = words[len(*ep):]
	}
	quoted, ok := trace.QuoteWords(words)
	if name, nameOK := trace.QuoteWords([]string{s.Name}); !ok || !nameOK || name != s.Name {
		return p.Reason + "; no command is suggested, because a word of it cannot be quoted safely for a shell, so write it by hand"
	}
	tool := g.in.ToolName
	if tool == "" {
		tool = "{tool}"
	}
	msg := fmt.Sprintf("%s; to run it in one process, try: %s convert ... --command '%s=%s'", p.Reason, tool, s.Name, quoted)
	if p.Assumed != "" {
		msg += fmt.Sprintf(" (the %s of this command were assumed, not found in the command line)", p.Assumed)
	}
	if entrypointStays {
		msg += " (the entrypoint " + path.Base((*ep)[0]) + " of the service stays and runs this command: --command replaces only the command)"
	}
	if p.Caveat != "" {
		msg += " (" + p.Caveat + ")"
	}
	if p.Program == "gunicorn" {
		msg += " (settings of the configuration file (environment, working directory, application, worker class) are not carried; gunicorn also reads gunicorn.conf.py in the working directory and GUNICORN_CMD_ARGS)"
		if slices.Contains(p.Words, "--app-dir") {
			msg += " (--chdir was written as --app-dir, which does not change the working directory: the service must run in that directory, for example with working_dir, for relative paths)"
		}
	}
	rest := all
	if entrypointStays {
		// the entrypoint was named above: what remains is the command
		rest = all[len(*ep):]
	}
	if len(all) > 0 && !slices.Equal(rest, observed) {
		through := "another command"
		if w, ok := firstDifference(rest, observed); ok {
			through = fmt.Sprintf("%q", w)
		}
		msg += fmt.Sprintf(". The service starts this program through %s; what that does before it (and any wrapper) is left out of the suggestion", through)
	}
	return msg + ". This is a guess made from the observed command line: review it; nothing was changed"
}

// singleProcessPlan is the plan that the report suggests for the observed command line: the one of
// the first card that has one, with why there is no command in Skipped.
func singleProcessPlan(obs *observe.Result) (spec.StartPlan, bool) {
	for _, suggest := range []func(string, []string) (spec.StartPlan, bool){apache.Suggest, django.Suggest, uvicorn.Suggest, gunicorn.Suggest} {
		if p, ok := suggest(obs.Program, obs.Argv); ok {
			return p, true
		}
	}
	return spec.StartPlan{}, false
}

// shebangOf tells whether argv is a console script started through its interpreter, as the kernel
// does for a shebang line: an absolute interpreter, then the script, which has the name of the first
// word of the command of the service.
func shebangOf(argv, effective []string) bool {
	return len(argv) >= 2 && len(effective) > 0 && path.IsAbs(argv[0]) && path.Base(argv[1]) == path.Base(effective[0])
}

// firstDifference gives the first word of the effective command where it differs from the observed
// command line, when that word is a program or a script path; it is false for an option, a word
// with a space or any other text, and when the effective command has no such word.
func firstDifference(effective, observed []string) (string, bool) {
	i := 0
	for i < len(effective) && i < len(observed) && effective[i] == observed[i] {
		i++
	}
	if i >= len(effective) {
		return "", false
	}
	w := effective[i]
	if w == "" || strings.HasPrefix(w, "-") || strings.ContainsAny(w, " \t\n=;&|$<>()`'\"") {
		return "", false
	}
	return w, true
}

func derefWords(w *[]string) []string {
	if w == nil {
		return nil
	}
	return *w
}

// maxImageFile is the largest file of the image that is read here (package.json, .npmrc).
const maxImageFile = 1 << 20

// launcherNote says, for a program that is a package manager launcher (npm, npx, yarn, pnpm), that
// it cannot run on nanos as it is: it starts the script as a child process, and nanos has no fork.
// When the script is named and package.json was carried with the package, the command of the script
// is quoted. Nothing is changed. It tells whether it added the item.
func (g *generator) launcherNote(s *compose.Service, obs *observe.Result) bool {
	name, rest, ok := trace.Launcher(obs.Program, obs.Argv)
	if !ok {
		return false
	}
	verb := "is"
	if runsThroughShell(obs) {
		verb = "runs"
	}
	msg := fmt.Sprintf("the observed program %s %s, a launcher that starts your command as a child process; nanos has no fork, so it cannot run on nanos as it is", verb, name)
	advice := "if the script runs a single node program, run that program directly (node <file>) and give it to the image as its command; a script that starts other launchers or several commands needs the same at each step"
	if name == "npx" || name == "pnpx" {
		advice = "if the package it runs is a single node program, run its file directly (node <file>) and give it to the image as its command"
	}
	script, elsewhere, viaRun := trace.ScriptRun(name, rest)
	switch {
	case script == "":
		msg += ". " + advice
	case elsewhere:
		msg += fmt.Sprintf(". It was asked to run the script %q of another package or directory (an option of the command line points there), which was not read. %s", script, advice)
	default:
		_, state := packageScript(obs.Sysroot, obs.WorkingDir, script)
		const option = "; if that word is the value of an option, it is not a script"
		switch {
		case state == scriptFound:
			msg += fmt.Sprintf(". It was asked to run the package.json script %q: read its command in package.json, under scripts. %s", script, advice)
		case state == scriptMissing && name == "npm" && script == "start":
			msg += ". npm start was asked and package.json has no start script: npm then runs node server.js if that file exists; run that directly"
		case state == scriptMissing && name == "npm" && script == "restart":
			msg += ". npm restart was asked and package.json has no restart script: npm then runs its stop and start scripts. " + advice
		case state == scriptMissing && name == "npm":
			msg += fmt.Sprintf(". It was asked to run the script %q, which package.json does not have: npm run fails for it%s", script, option)
		case state == scriptMissing && script == "start":
			msg += fmt.Sprintf(". It was asked to run the script \"start\", which package.json does not have: %s then may run node server.js if that file exists%s", name, option)
		case state == scriptMissing && name == "pnpm" && viaRun:
			msg += fmt.Sprintf(". It was asked to run the script %q, which package.json does not have: pnpm run fails for it%s", script, option)
		case state == scriptMissing && name == "pnpm":
			msg += fmt.Sprintf(". It was asked to run the script %q, which package.json does not have: pnpm then falls back to running a command of that name (pnpm exec)%s", script, option)
		case state == scriptMissing:
			msg += fmt.Sprintf(". It was asked to run the script %q, which package.json does not have: %s then runs the binary of that name from node_modules/.bin if there is one%s", script, name, option)
		default:
			msg += fmt.Sprintf(". It was asked to run the package.json script %q, which could not be read from the files of the package: read it in package.json. %s", script, advice)
		}
	}
	if name == "npm" && script != "" && !elsewhere && obs.StoppedEarly && obs.ExitCode == 0 && obs.Children == 0 && npmrcIgnoresScripts(obs.Sysroot, obs.WorkingDir) {
		msg += ". Give the image the node program as its command (node <file>), which nanos needs anyway. The container also stopped with status 0 before the end of the observation and npm started no child process, and the .npmrc of the working directory sets ignore-scripts=true: npm 6 and older skip even npm start when it does, which is the likely reason (it was seen with npm 6.14.13, where the same image also exits with status 0 under plain Docker). The setting may be there on purpose, so it is not the fix"
	}
	g.add(s.Name, plan.Unsupported, "launcher", msg)
	return true
}

// runsThroughShell tells whether the observed program is a shell (or busybox) that runs the
// launcher, as against the launcher itself.
func runsThroughShell(obs *observe.Result) bool {
	for _, p := range []string{obs.Program, firstArg(obs.Argv)} {
		switch path.Base(p) {
		case "sh", "bash", "dash", "ash", "zsh", "ksh", "mksh", "busybox":
			return true
		}
	}
	return false
}

func firstArg(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	return argv[0]
}

// passedLauncher says whether one of the labels of the commands passed over is a package manager
// launcher (npm, npx, yarn, pnpm, corepack): a plain shell or an init is not one.
func passedLauncher(labels []string) bool {
	for _, l := range labels {
		name, _, _ := strings.Cut(l, " ")
		if trace.IsLauncherName(name) {
			return true
		}
	}
	return false
}

// passedOverNote says what the observation passed over: the commands the image starts (a launcher,
// the shells around it) and the package runs the program the launcher started, which is a different
// thing. The commands are named, never printed: the arguments of a command line are user text, and
// the report points to where the original is. An Unsupported item says which commands ran before
// the program or beside it and are not run by the package.
func (g *generator) passedOverNote(s *compose.Service, obs *observe.Result) {
	const where = "Read the original commands in the CMD or ENTRYPOINT of the Dockerfile and in the scripts of package.json"
	var passed []string
	for _, l := range obs.PassedOver {
		// the JVMs passed over (and the helper that starts the second) have a note of their own
		if obs.PassedJVM && (l == "java" || l == "jspawnhelper") {
			continue
		}
		if !trace.IsInit(l) {
			passed = append(passed, l)
		}
	}
	if len(passed) > 0 {
		launcher := passedLauncher(passed)
		started := "they started"
		if launcher {
			started = "the launcher started"
		}
		msg := fmt.Sprintf("the commands passed over were %s (outermost first), and the package runs the command %s (in package.manifest).", cappedJoin(runsCounted(passed), ", then "), started)
		if launcher {
			msg += " The npm_* variables are kept as observed, and what the launcher did around the command is lost: the pre and post scripts, if the launcher runs them, and the signals it passes to the command."
		}
		g.add(s.Name, plan.Note, "launcher passed over", msg+" "+where)
	}
	for _, l := range obs.PassedOver {
		if trace.IsInit(l) {
			g.add(s.Name, plan.Note, "init passed over", fmt.Sprintf("the image starts the program through an init (%s), which starts it as a child process and waits for it. nanos has no fork, so the init cannot run there: the package runs the program the init started, directly (in package.manifest). A single process has no zombies to collect, and the signals the init forwards are not forwarded", l))
			break
		}
	}
	if obs.PassedJVM {
		g.add(s.Name, plan.Note, "jvm passed over", "the image starts a JVM that only starts the program as a second JVM and waits for it (a JVM of a known launcher, as the command line client of GlassFish). nanos has no fork, so the first JVM cannot start the second: the package runs the second JVM, the program the first one started, directly (in package.manifest). What the first JVM did besides starting it (waiting, and the checks of its own) is not run")
	}
	if len(obs.Beside) > 0 {
		g.add(s.Name, plan.Unsupported, "also ran beside the program", fmt.Sprintf("the image starts the program under a shell that ran more than one program, and the observation took the one nearest to the shell (the branch the shell forked last, at equal distance) for the program. These ran beside it and are not run by the package: %s. If one of them is the program, say it with command: or --command; a worker and a server are two services.%s %s", listed(distinctCounted(obs.Beside)), pipelineSaid(obs.BesideNear), where))
	}
	if len(obs.BeforeWaiter) > 0 {
		g.add(s.Name, plan.Unsupported, "program is a waiter", fmt.Sprintf("the program the observation found is %s, a command that only waits or copies: the shell of the image started the programs below and then ran it as its last command, and the package would run the wait, not them: %s. The server is probably one of them: say it with command: or --command. %s", waiterName(obs), listed(distinctCounted(obs.BeforeWaiter)), where))
	}
	if len(obs.NotRun) > 0 {
		g.add(s.Name, plan.Unsupported, "commands not run", fmt.Sprintf("these commands ran before the program or beside it, and ended: %s. A command whose output only set a variable ($(...), as hostname -i or id -u) needs nothing: its value is in the observed environment. A command with another effect is not run by the package: run it at build time, or as a separate one-shot service. %s", listed(distinctCounted(obs.NotRun)), where))
	}
}

// waiterName is the name of the program as the image called it (argv[0]), which is the applet when
// the file is busybox.
func waiterName(obs *observe.Result) string {
	if len(obs.Argv) > 0 && obs.Argv[0] != "" {
		return path.Base(obs.Argv[0])
	}
	return path.Base(obs.Program)
}

// pipelineSaid is the sentence about a pipeline, when one of the programs beside the program ran at the same distance: a
// pipeline "a | b" forks like "a & b" in the traced calls, and the program is the one forked last.
func pipelineSaid(near bool) string {
	if !near {
		return ""
	}
	return " One of them ran at the same distance from the shell as the program, which was taken because it was forked last: a pipeline (\"a | b\") is not told from \"a & b\" here, so the program may be the reader of a pipeline."
}

// distinctCounted removes the repeats of a label, keeping the order of the first one, and says how
// many there were: "sleep (x30)". A wait loop in an entrypoint makes hundreds of them.
func distinctCounted(labels []string) []string {
	var order []string
	count := map[string]int{}
	for _, l := range labels {
		if count[l] == 0 {
			order = append(order, l)
		}
		count[l]++
	}
	for i, l := range order {
		if count[l] > 1 {
			order[i] = fmt.Sprintf("%s (x%d)", l, count[l])
		}
	}
	return order
}

// runsCounted does the same for the labels that repeat one after the other, which keeps the order
// of a chain.
func runsCounted(labels []string) []string {
	var out []string
	for i := 0; i < len(labels); {
		j := i
		for j < len(labels) && labels[j] == labels[i] {
			j++
		}
		if j-i > 1 {
			out = append(out, fmt.Sprintf("%s (x%d)", labels[i], j-i))
		} else {
			out = append(out, labels[i])
		}
		i = j
	}
	return out
}

// cappedJoin joins names with sep and stops after maxListed of them.
func cappedJoin(names []string, sep string) string {
	if len(names) <= maxListed {
		return strings.Join(names, sep)
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:maxListed], sep), len(names)-maxListed)
}

// childLauncherNote says that the program started a launcher as a child process: it is probably a
// script of the image (a script is not told from a program by its name) that runs npm.
func (g *generator) childLauncherNote(s *compose.Service, obs *observe.Result, supervisor bool) {
	if len(obs.ChildLaunchers) == 0 {
		return
	}
	who := "the program, a script of the image or an init,"
	if supervisor {
		who = "the program (an init or a supervisor)"
	}
	g.add(s.Name, plan.Unsupported, "launcher child", fmt.Sprintf("%s started %s as a child process, and a launcher cannot run on nanos (no fork). Run the node command it leads to directly. Read the command in the CMD or ENTRYPOINT of the Dockerfile", who, listed(distinctCounted(obs.ChildLaunchers))))
}

// supervisorNote says, for a program that is a supervisor (nodemon, pm2-runtime, ...), that it
// starts the program of the user as a child process, and what to run instead. Nothing is passed over
// for it by name: the report only says it. It tells whether it added the item.
func (g *generator) supervisorNote(s *compose.Service, obs *observe.Result) bool {
	name := trace.Supervisor(obs.Program, obs.Argv)
	if name == "" {
		return false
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
	g.add(s.Name, plan.Unsupported, "supervisor", msg)
	return true
}

const (
	scriptUnreadable = iota
	scriptMissing
	scriptFound
)

// packageScript reads the command of a script from the package.json in the working directory of the
// observed program, inside the sysroot: the path is resolved in the sysroot, where a link of the
// image stays, and only a regular file of at most maxImageFile bytes is read. A file that cannot
// be read or is not JSON is scriptUnreadable; a readable one without the script (or with an empty
// one) is scriptMissing.
func packageScript(sysroot, dir, script string) (string, int) {
	data, ok := readImageFile(sysroot, dir, "package.json", maxImageFile)
	if !ok {
		return "", scriptUnreadable
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return "", scriptUnreadable
	}
	cmd, ok := pkg.Scripts[script]
	if !ok || cmd == "" {
		return "", scriptMissing
	}
	return cmd, scriptFound
}

// readImageFile reads the regular file name of directory dir of the image, from the sysroot. The
// links of the image are followed inside the sysroot; os.Root refuses what still leads out of it (a
// chain of links that InSysroot gave up on, a link to a path of this machine). A file larger than
// limit, or one that cannot be read, gives false.
func readImageFile(sysroot, dir, name string, limit int64) ([]byte, bool) {
	if sysroot == "" {
		return nil, false
	}
	inside := trace.InSysroot(sysroot, path.Join("/", dir, name))
	root, err := os.OpenRoot(sysroot)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	f, err := root.Open(strings.TrimPrefix(inside, "/"))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, false
	}
	return data, true
}

// npmrcIgnoresScripts says whether the .npmrc of directory dir of the image sets ignore-scripts to
// true, the way npm reads the file: a line "key = value" (a comment line, which starts with "#" or
// ";", cannot name the key, so it needs no case of its own), a "#" or ";" after an unquoted value
// starting a comment, a value that may be quoted, a key with no "=" that is true, 1, yes and
// true in any case that count as true, the last line of the key winning, and the keys under a
// [section] header not being the plain key. Only the .npmrc of the directory is read: not the
// ignore_scripts spelling, not the variable npm_config_ignore_scripts, not the user or global npmrc,
// and not the .npmrc of a directory an option of the command line points to.
func npmrcIgnoresScripts(sysroot, dir string) bool {
	data, ok := readImageFile(sysroot, dir, ".npmrc", maxImageFile)
	if !ok {
		return false
	}
	ignores, inSection := false, false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line[0] == '[' {
			inSection = true
			continue
		}
		if inSection {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if strings.TrimSpace(key) != "ignore-scripts" {
			continue
		}
		if !found {
			ignores = true
			continue
		}
		value = strings.TrimSpace(value)
		if value != "" && (value[0] == '"' || value[0] == '\'') {
			if end := strings.IndexByte(value[1:], value[0]); end >= 0 {
				value = value[1 : 1+end]
			}
		} else if i := strings.IndexAny(value, ";#"); i >= 0 {
			value = strings.TrimSpace(value[:i])
		}
		switch strings.ToLower(value) {
		case "true", "1", "yes":
			ignores = true
		default:
			ignores = false
		}
	}
	return ignores
}

// nameTokens splits a value into the words a service name can be found among.
func nameTokens(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-')
	})
}

// startOrderNote says, for a service that names another one in an environment variable and is
// listed before it in compose.yaml, that the first declares no depends_on on the other, so nothing
// makes the first wait for the other. ops compose spawns the packages in the order of the file
// (the loop in Compose.UP, cmd/compose.go of ops). Listing the other one first did not help for an
// nginx upstream looked up at start (run 43278064908, nanovms/ops#1813). A service that declares
// depends_on on the other is not reported (order() lists the other first). Only the names of the
// variables are given, never the values.
func (g *generator) startOrderNote() {
	for i, svc := range g.plan.Services {
		declared := map[string]bool{}
		if cs := g.in.Project.Service(svc.Name); cs != nil {
			for _, d := range cs.DependsOn {
				declared[d.Service] = true
			}
		}
		for _, other := range g.plan.Services[i+1:] {
			if declared[other.Name] {
				continue
			}
			var vars []string
			for _, n := range sortedEnvNames(svc.Manifest.Env) {
				for _, t := range nameTokens(svc.Manifest.Env[n]) {
					if t == other.Name {
						vars = append(vars, n)
						break
					}
				}
			}
			if len(vars) > 0 {
				g.add(svc.Name, plan.Note, "start order", fmt.Sprintf("%s names %s in %s, but compose.yaml lists %s before %s and %s declares no depends_on on %s, so nothing makes %s wait for %s; for an nginx upstream looked up at start, listing the other service first did not help (nanovms/ops#1813); %s", svc.Name, other.Name, strings.Join(vars, ", "), svc.Name, other.Name, svc.Name, other.Name, svc.Name, other.Name, waitTail(svc.Manifest)))
			}
		}
	}
}

// hostWords returns the words of a line that can be a host name: the words of nameTokens, without
// a trailing dot, and without those that follow a slash (a path segment such as /srv/backend),
// except right after "//" (the host of a URL, or of a protocol-relative //host). Text after an
// unquoted " #" or tab and # is an inline comment and is skipped; ';' comments of .ini and .cnf
// files are not skipped. It can over-report: a path written with backslashes and the groups of an
// IPv6 address are split into words like any other text.
const hostWordChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.-"

func hostWords(line string) []string {
	var out []string
	for _, mark := range []string{" #", "\t#"} {
		if i := strings.Index(line, mark); i >= 0 {
			line = line[:i]
		}
	}
	pos := 0
	for _, t := range nameTokens(line) {
		i := pos + strings.Index(line[pos:], t)
		pos = i + len(t)
		if i > 0 && line[i-1] == '/' && !(i >= 2 && line[i-2] == '/' && (i == 2 || line[i-3] != '/' && !strings.ContainsRune(hostWordChars, rune(line[i-3])) || line[i-3] == ':')) {
			continue
		}
		if t = strings.TrimRight(t, "."); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// nameAtStartNote says, for a service whose configuration files contain a word that may be the
// name of another converted service, that the name may not resolve or may not be resolved at
// start. What was measured, with ops compose (nanovms/ops#1813): an nginx upstream looked up at
// start failed with "host not found in upstream"; the guest had no address yet when nginx exited,
// with the converted package and with the hub nginx 1.28.3; starting the other service first
// (the order of compose.yaml) did not help (run 43278064908); the hub nginx 1.28.3 with a literal
// IP in proxy_pass answered 200 (run 43393644875; with the converted package a literal IP was not
// shown to work, run 43280764097); the address of the upstream differed between the two jobs
// of run 43393644875 (.13 and .77) and in run 43278064908 (.109), so the converter cannot write
// the literal IP. What was measured about names, in https://github.com/AngeloRubens/dock2nano/actions/runs/43266079611
// (sparkjava-mysql, with and without dns_search): with dns_search the backend answered 200,
// without it did not; dig db gave SERVFAIL and db.service gave NOERROR; the resolv.conf itself
// was not printed. An ops that includes nanovms/ops#1815 (ops master since 2177c54, not in any
// release up to 0.1.47) writes "search service" in the resolv.conf of each guest, so the bare
// package name resolves without --short-names (measured, run 45393646760); a released ops (up to
// 0.1.47) ignores dns_search and does not resolve a bare name (read from the source of 0.1.47,
// not run), so there the name is written as <pkg>.service (also read from the source, not run;
// measured only on ops master and fork builds). The evidence text is given once per note, after the words.
// Only the files in ConfigurationFiles are read: the files under /etc that the
// trace keeps (not /etc/ssl/certs or /etc/ld.so*) and those outside /etc with one of the
// extensions .conf .cnf .ini .yaml .yml .toml .properties, matched in lower case only
// (haproxy.cfg under /etc is read, one outside /etc is not); names on the command line or in
// environment variables are not checked here. Lines that start with # are skipped, words that
// follow a slash are path segments and are skipped (except after //), files over 1 MiB or with a
// NUL byte in the first 4 KB are skipped. Every distinct word found in a file is reported, with
// the name of the file and the word, never the content.
func (g *generator) nameAtStartNote(pkgOf map[string]string) {
	type cand struct {
		service string
		ok      bool // resolves under an ops with nanovms/ops#1815; the .service form also under a released ops
		bare    bool // the bare package name, which resolves through the search line (ops with nanovms/ops#1815)
	}
	for _, svc := range g.plan.Services {
		si := g.in.Services[svc.Name]
		if si.Observed == nil || si.Observed.Sysroot == "" || len(si.Observed.ConfigurationFiles) == 0 {
			continue
		}
		cands := map[string]cand{}
		add := func(word, service string, ok, bare bool) {
			word = strings.ToLower(word)
			// two services can give the same word; the form that resolves wins, so the note
			// does not tell to rewrite a name that is right
			if old, dup := cands[word]; dup && (old.ok || !ok) {
				return
			}
			cands[word] = cand{service, ok, bare}
		}
		for _, other := range g.plan.Services {
			if other.Name == svc.Name {
				continue
			}
			pkg := pkgOf[other.Name]
			add(other.Name, other.Name, false, false)
			add(other.Name+".service", other.Name, false, false)
			// the bare package name counts as resolving, through the search line that an ops with
			// nanovms/ops#1815 writes by default (a released ops ignores dns_search)
			add(pkg, other.Name, true, true)
			add(pkg+".service", other.Name, true, false)
		}
		var parts []string
		var anyOK, anyNotOK bool
		for _, f := range si.Observed.ConfigurationFiles {
			switch {
			case f == "/etc/hosts", f == "/etc/resolv.conf", f == "/etc/passwd", f == "/etc/group", f == "/etc/nsswitch.conf", f == "/etc/host.conf":
				continue // defensive: these name hosts or users, not services
			case f == "/etc/services", f == "/etc/protocols", f == "/etc/os-release", strings.HasSuffix(f, "mime.types"):
				continue // tables of names that are not hosts
			}
			data, err := g.in.ReadFile(filepath.Join(si.Observed.Sysroot, f))
			if err != nil || len(data) > 1<<20 || slices.Contains(data[:min(len(data), 4096)], 0) {
				continue
			}
			// keyed by the lower case word; the first spelling is kept for the report
			type hit struct {
				word string
				c    cand
			}
			hits := map[string]hit{}
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "#") {
					continue
				}
				for _, t := range hostWords(line) {
					if x, ok := cands[strings.ToLower(t)]; ok {
						if _, seen := hits[strings.ToLower(t)]; !seen {
							hits[strings.ToLower(t)] = hit{t, x}
						}
					}
				}
			}
			words := make([]string, 0, len(hits))
			for w := range hits {
				words = append(words, w)
			}
			sort.Strings(words)
			for _, k := range words {
				w, c := hits[k].word, hits[k].c
				head := fmt.Sprintf("%s contains the word %s, which may name service %s; if it is a host name", f, w, c.service)
				if c.ok {
					anyOK = true
					m := head + `, a program that looks it up when it starts can exit with "host not found"`
					if c.bare {
						m += " (the bare name resolves with an ops that includes nanovms/ops#1815, ops master since 2177c54, not in any release up to 0.1.47; with a released ops (" + releasedNote + ") write it as " + pkgOf[c.service] + ".service)"
					}
					parts = append(parts, m)
				} else {
					anyNotOK = true
					tail := "a released ops (" + releasedNote + ") does not resolve " + pkgOf[c.service] + " alone"
					if g.in.ShortNames {
						tail = "--short-names, used in this run, does not make the compose name resolve"
					}
					parts = append(parts, fmt.Sprintf("%s, it does not resolve under ops compose: write it as %s.service, the name the dns answers. %s alone also resolves with an ops that includes nanovms/ops#1815 (%s); %s", head, pkgOf[c.service], pkgOf[c.service], opsMasterNote, tail))
				}
			}
		}
		if anyOK {
			parts = append(parts, "Observed with ops compose (nginx upstream in the .service form, converted package and hub nginx 1.28.3): the proxy's guest had no address yet when nginx exited; starting the other service first (the order of compose.yaml) did not help; the hub nginx 1.28.3 with the upstream's literal IP in proxy_pass answered 200; the upstream's address changed from run to run, so the converter cannot write the literal IP in compose.yaml (nanovms/ops#1813); "+waitTail(svc.Manifest))
		}
		if anyNotOK && !anyOK {
			parts = append(parts, "Even in the .service form, an nginx upstream looked up at start failed under ops compose; the guest had no address yet when nginx exited (nanovms/ops#1813); "+waitTail(svc.Manifest))
		}
		if len(parts) > 0 {
			g.add(svc.Name, plan.Note, "name at start", strings.Join(parts, ". "))
		}
	}
}

// refersToOther says whether a token names one of the services, in any case; with withService
// the form <name>.service counts too (for a compose name that differs from the package name it
// never resolves).
func refersToOther(tokens []string, self string, services []plan.Service, withService bool) bool {
	for _, other := range services {
		if other.Name == self {
			continue
		}
		for _, t := range tokens {
			if strings.EqualFold(t, other.Name) || withService && strings.EqualFold(t, other.Name+".service") {
				return true
			}
		}
	}
	return false
}

// refersToPkgOfOther says whether a token is the package name (bare, no .service) of one of the
// services, whose compose name differs from it.
func refersToPkgOfOther(tokens []string, self string, services []plan.Service, pkgOf map[string]string) bool {
	for _, other := range services {
		if other.Name == self {
			continue
		}
		for _, t := range tokens {
			if strings.EqualFold(t, pkgOf[other.Name]) {
				return true
			}
		}
	}
	return false
}

// sortedEnvNames returns the names of the variables of a manifest, sorted.
func sortedEnvNames(env map[string]string) []string {
	names := make([]string, 0, len(env))
	for n := range env {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// opsMasterNote says which ops has nanovms/ops#1815.
const opsMasterNote = "ops master since 2177c54; not in any release up to 0.1.47"

// releasedNote qualifies every statement about a released ops: it comes from the source, it was not run.
const releasedNote = "up to 0.1.47; read from the source of 0.1.47, not run"

// dnsName is the name a service has in the dns of ops compose, as the report says it. The
// <pkg>.service form is the same in both modes: --short-names does not help a released ops
// (read from the source of 0.1.47, not run), and the bare name is explained in the network note.
func (g *generator) dnsName(pkg string) string {
	return pkg + ".service"
}

// networkNote explains how services find each other, once for the project. It
// names the variables whose value names another service, never the values.
func (g *generator) networkNote(pkgOf map[string]string) {
	if len(g.plan.Services) < 2 {
		return
	}
	var pairs, bare []string
	for _, svc := range g.plan.Services {
		bare = append(bare, pkgOf[svc.Name])
		pairs = append(pairs, svc.Name+" -> "+g.dnsName(pkgOf[svc.Name]))
	}
	var msg string
	if g.in.ShortNames {
		msg = "a service reaches another by its package name, or as <pkg>.service (dns_search: [service] in compose.yaml; only an ops that includes nanovms/ops#1815 (" + opsMasterNote + ") reads it, and it already puts service in the search line of resolv.conf by default; with a released ops (" + releasedNote + ") write <pkg>.service): " + strings.Join(pairs, ", ") + "."
	} else {
		msg = "a service reaches another as <pkg>.service, which always resolves; the bare <pkg> also resolves with an ops that includes nanovms/ops#1815 (" + opsMasterNote + "), so the compose name works only when it equals the package name: " + strings.Join(pairs, ", ") + "."
	}
	// variables whose value names any other service; a compose name that differs from the
	// package name never resolves, one that equals it resolves only with nanovms/ops#1815
	var diffRefs, sameRefs []string
	var differing, same []plan.Service
	for _, o := range g.plan.Services {
		if !strings.EqualFold(pkgOf[o.Name], o.Name) {
			differing = append(differing, o)
		} else {
			same = append(same, o)
		}
	}
	for _, svc := range g.plan.Services {
		var dv, sv []string
		for _, n := range sortedEnvNames(svc.Manifest.Env) {
			tokens := strings.FieldsFunc(svc.Manifest.Env[n], func(r rune) bool {
				return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-')
			})
			if refersToOther(tokens, svc.Name, differing, true) {
				dv = append(dv, n)
			}
			if refersToOther(tokens, svc.Name, same, false) || refersToPkgOfOther(tokens, svc.Name, differing, pkgOf) {
				sv = append(sv, n)
			}
		}
		if len(dv) > 0 {
			diffRefs = append(diffRefs, svc.Name+": "+strings.Join(dv, ", "))
		}
		if len(sv) > 0 {
			sameRefs = append(sameRefs, svc.Name+": "+strings.Join(sv, ", "))
		}
	}
	if len(diffRefs) > 0 {
		msg += " Environment variables whose value names a service whose compose name differs from its package name were not rewritten and never resolve, with or without --short-names (write <pkg>.service): " + strings.Join(diffRefs, "; ") + "."
	}
	if len(sameRefs) > 0 {
		// the flag changes resolution nowhere, so the sentence is the same in both modes
		msg += " Environment variables whose value names a service by its package name were not rewritten: the bare name resolves only with an ops that includes nanovms/ops#1815, with a released ops (" + releasedNote + ") write <pkg>.service: " + strings.Join(sameRefs, "; ") + "."
	}
	g.add("", plan.Note, "service names", msg)
	if !g.in.ShortNames {
		g.add("", plan.Note, "bare names", "bare package names ("+strings.Join(bare, ", ")+") resolve with an ops that includes nanovms/ops#1815 ("+opsMasterNote+"), which writes the search line by default; with a released ops ("+releasedNote+") write <pkg>.service. Code or configuration that names a peer by its bare name (also inside a compiled jar or binary, where no file can be searched) works only with such an ops. The names here are package names: the package name resolves, not the compose name when they differ. The source of ops 0.1.47 has no dns_search.")
	}
}

// envNote says that ops compose shares one configuration between the packages.
// It lists the names of the variables of each service, never the values.
func (g *generator) envNote() {
	if len(g.plan.Services) < 2 {
		return
	}
	var parts []string
	for _, svc := range g.plan.Services {
		if len(svc.Manifest.Env) > 0 {
			parts = append(parts, svc.Name+": "+listed(sortedEnvNames(svc.Manifest.Env)))
		}
	}
	if len(parts) == 0 {
		return
	}
	g.add("", plan.Note, "environment", "ops compose reads all packages into one configuration: environment variables of one service stay set for the services after it. Variables per service: "+strings.Join(parts, "; ")+".")
}

// userSource says where the numeric user came from: the file or the image.
func userSource(s *compose.Service) string {
	if s.User != "" {
		return "file"
	}
	return "image"
}

// answeredPortsNote says which ports answered while the program was observed when they are not the
// ports that the image names with EXPOSE: the program listens where it was seen to answer. Nothing
// is changed in the package or in the compose file: the ports are the program's own
// (devfile-springboot of the corpus: EXPOSE 8080, 8081 and 8443, "Tomcat started on port(s): 8081",
// only 8081 answered). The note says that a probe, a client or a published port "finds nothing"
// only for the EXPOSE ports that were asked and did not answer, and names them; for a port that
// was seen listening and not asked, it says "not asked" and, for a tcp port of EXPOSE, expose: or
// ports:, that more time may be needed (raise --seconds). A port of ports: that was never seen
// listening and is not in EXPOSE gets no remark (docs/limits.md).
func (g *generator) answeredPortsNote(s *compose.Service, obs *observe.Result) {
	ports := func(list []int) string {
		names := make([]string, len(list))
		for i, p := range list {
			names[i] = strconv.Itoa(p)
		}
		return listed(names)
	}
	// more time is advice for the ports of EXPOSE, of expose: and of ports: of the compose file (a
	// tcp port, alone or in a range a-b); another port that was seen listening is not the one the
	// user asked about
	inList := func(p int, spec string) bool {
		if a, b, ok := strings.Cut(spec, "-"); ok {
			lo, e1 := strconv.Atoi(strings.TrimSpace(a))
			hi, e2 := strconv.Atoi(strings.TrimSpace(b))
			return e1 == nil && e2 == nil && lo <= p && p <= hi
		}
		n, err := strconv.Atoi(strings.TrimSpace(spec))
		return err == nil && n == p
	}
	advised := func(p int) bool {
		if slices.Contains(obs.ExposedPorts, p) {
			return true
		}
		for _, e := range s.Expose {
			if proto, ok := strings.CutSuffix(e, "/udp"); ok && proto != "" {
				continue
			}
			if inList(p, strings.TrimSuffix(e, "/tcp")) {
				return true
			}
		}
		for _, sp := range s.Ports {
			if (sp.Protocol == "" || sp.Protocol == "tcp") && inList(p, sp.Target) {
				return true
			}
		}
		return false
	}
	// why says the reason, with the advice for the ports of the list that qualify (named when not
	// all of them do)
	why := func(list []int) string {
		w := "the time of the observation was up"
		var adv []int
		for _, p := range list {
			if advised(p) {
				adv = append(adv, p)
			}
		}
		switch {
		case len(adv) == 0:
			return w
		case len(adv) == len(list):
			return w + ", raise --seconds"
		default:
			return w + ", for " + ports(adv) + " raise --seconds"
		}
	}
	if len(obs.AnsweredPorts) == 0 {
		// nothing answered: the ports that were not asked are the only thing to say
		if len(obs.NotAskedPorts) > 0 {
			g.add(s.Name, plan.Note, "listening", "no port answered while the program was observed; not asked: "+ports(obs.NotAskedPorts)+" ("+why(obs.NotAskedPorts)+"). The ports are not changed")
		}
		return
	}
	var other []int // seen listening, not in EXPOSE, not asked
	for _, p := range obs.NotAskedPorts {
		if !slices.Contains(obs.ExposedPorts, p) {
			other = append(other, p)
		}
	}
	equal := slices.Equal(obs.AnsweredPorts, obs.ExposedPorts)
	if equal && len(other) == 0 {
		return
	}
	msg := "while the program was observed it answered on port " + ports(obs.AnsweredPorts)
	if len(obs.AnsweredPorts) > 1 {
		msg = "while the program was observed it answered on the ports " + ports(obs.AnsweredPorts)
	}
	var silent, unasked []int
	for _, p := range obs.ExposedPorts {
		switch {
		case slices.Contains(obs.AnsweredPorts, p):
		case slices.Contains(obs.NotAskedPorts, p):
			unasked = append(unasked, p)
		default:
			silent = append(silent, p)
		}
	}
	if len(obs.ExposedPorts) == 0 {
		msg += "; the image names no port with EXPOSE"
	} else {
		msg += "; the image says EXPOSE " + ports(obs.ExposedPorts)
		if len(silent) > 0 {
			msg += ", and " + ports(silent) + " did not answer"
		}
		if len(unasked) > 0 {
			msg += ", and not asked: " + ports(unasked) + " (" + why(unasked) + ")"
		}
	}
	if len(other) > 0 {
		msg += "; also seen listening and not asked: " + ports(other) + " (" + why(other) + ")"
	}
	if equal {
		g.add(s.Name, plan.Note, "listening", msg+". The ports are not changed")
		return
	}
	msg += ". The ports are not changed"
	if len(silent) > 0 {
		// only for the ports that were asked and did not answer is it known that they find nothing
		msg += ": a probe, a client or a published port that names " + ports(silent) + " finds nothing"
	}
	g.add(s.Name, plan.Note, "listening", msg)
}
