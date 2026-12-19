package cmd

import (
	"fmt"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/interp"
)

// interpolateMounts expands the variables in the ports, volumes, expose,
// working_dir and user of every service that is converted, as docker compose does before it reads them ("${PORT}:80",
// "${DATA_DIR:-./data}:/data"), with the lookup of the other fields (the
// environment, then the .env beside the compose file). Every later reader of
// Service.Ports and Service.Volumes gets the expanded values.
//
// Expanded are the entries of expose (a number or a range, with /tcp, /udp or
// /sctp), working_dir (an absolute path; one that is not is left out) and
// user (as it is), published, target, host_ip and protocol of a port, and source
// and target of a volume (the short and the long form alike). The fields are
// expanded one by one: docker compose expands the whole text of a short entry
// before it splits it, so a value that holds a ":" or a "/" is split here as
// it is written, not as docker would split it; such an entry is not valid
// after the expansion and is left out. A variable that is not set and has no
// default is named in a warning (it becomes empty, as in docker compose).
// ${V:?msg} is an error. An entry that is malformed after the expansion (a
// port that is not a number or a range, an empty target, a protocol that does
// not exist, a source that was given and is empty now, a target that is not
// an absolute path) is left out with a warning that names the entry and the
// field, never the value. Warnings and errors name variables, never values.
// The type of a short volume whose source held a variable is decided now:
// bind for a path, else a named volume. The keys of the top-level volumes are
// not expanded. Services that are not converted (not selected, profiles,
// replicas 0, no image) are left as written.
//
// An entry that is left out is also put in the report, as a key of the
// service that is not converted ("ports[0] (left out: ...)"), with its index
// in the file and its field; an entry that is kept keeps its index in the keys
// of the report (Port.At, Volume.At). A variable that is not set is named in
// one warning for each service, with the number of other fields that use it;
// the warnings for the entries that are left out are limited to 20 for each
// service, and a line says how many more there are (each is in the report).
func (a *App) interpolateMounts(p *compose.Project, only map[string]bool) error {
	for _, s := range p.Services {
		// a service that is not converted is not read: its variables are not
		// warned about and a ${V:?msg} in it does not stop the conversion
		if notConverted(s, only) != "" {
			continue
		}
		a.mw = &mountWarn{counts: map[string]int{}}
		err := a.interpolateService(s)
		a.mw.flush(a, s.Name)
		a.mw = nil
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *App) interpolateService(s *compose.Service) error {
	if err := a.interpolatePorts(s); err != nil {
		return err
	}
	if err := a.interpolateVolumes(s); err != nil {
		return err
	}
	if err := a.interpolateExpose(s); err != nil {
		return err
	}
	return a.interpolateStrings(s)
}

// mountWarn collects the warnings of the expansion of one service, so that a
// variable that is not set is named once and the entries left out are not
// listed without end.
type mountWarn struct {
	counts map[string]int
	order  []string
	left   int
}

const maxLeftOutWarnings = 20

func (w *mountWarn) flush(a *App, service string) {
	for _, u := range w.order {
		if n := w.counts[u] - 1; n > 0 {
			fmt.Fprintf(a.Stderr, "%s: warning: the variable %s, which is not set, is used by %d more fields; it is replaced by an empty string in each\n", service, u, n)
		}
	}
	if w.left > maxLeftOutWarnings {
		fmt.Fprintf(a.Stderr, "%s: warning: %d more entries were left out; each is in the report\n", service, w.left-maxLeftOutWarnings)
	}
}

// leftOut says that an entry is left out: a warning (the first 20) and a key
// of the service that the report lists.
func (a *App) leftOut(s *compose.Service, key, field, why string) {
	a.mw.left++
	if a.mw.left <= maxLeftOutWarnings {
		fmt.Fprintf(a.Stderr, "%s: warning: %s is left out: its %s %s after the variables are expanded (a variable that is not set becomes empty)\n", s.Name, key, field, why)
	}
	s.Unknown = append(s.Unknown, fmt.Sprintf("%s (left out: its %s %s after the variables are expanded)", key, field, why))
}

func validExpose(v string) bool {
	port, proto, _ := strings.Cut(v, "/")
	return portNumber(port) && (proto == "" || proto == "tcp" || proto == "udp" || proto == "sctp")
}

func (a *App) interpolateExpose(s *compose.Service) error {
	var out []string
	for i, e := range s.Expose {
		if !strings.Contains(e, "$") {
			out = append(out, e)
			continue
		}
		v, err := a.expandField(s.Name, fmt.Sprintf("expose[%d]", i), e)
		if err != nil {
			return err
		}
		if !validExpose(v) {
			a.leftOut(s, fmt.Sprintf("expose[%d]", i), "value", "is not a port number or a range")
			continue
		}
		out = append(out, v)
	}
	if len(s.Expose) > 0 {
		s.Expose = out
	}
	return nil
}

// interpolateStrings expands working_dir and user. A working_dir that is not
// an absolute path after the expansion is dropped (the image decides) and
// said.
func (a *App) interpolateStrings(s *compose.Service) error {
	v, err := a.expandField(s.Name, "working_dir", s.WorkingDir)
	if err != nil {
		return err
	}
	if strings.Contains(s.WorkingDir, "$") && v != "" && !strings.HasPrefix(v, "/") {
		a.leftOut(s, "working_dir", "value", "is not an absolute path")
		v = ""
	}
	s.WorkingDir = v
	s.User, err = a.expandField(s.Name, "user", s.User)
	return err
}

// expandField expands one field. what names it for the warnings.
func (a *App) expandField(service, what, v string) (string, error) {
	if !strings.Contains(v, "$") {
		return v, nil
	}
	out, unset, err := interp.Expand(v, a.valueLookup())
	if err != nil {
		return "", fmt.Errorf("service %s: %s: %w", service, what, err)
	}
	for _, u := range unset {
		if a.mw != nil {
			a.mw.counts[u]++
			if a.mw.counts[u] > 1 {
				continue
			}
			a.mw.order = append(a.mw.order, u)
		}
		fmt.Fprintf(a.Stderr, "%s: warning: %s uses the variable %s, which is not set; it is replaced by an empty string\n", service, what, u)
	}
	return out, nil
}

func portNumber(v string) bool {
	if v == "" {
		return false
	}
	dashes := 0
	for i := 0; i < len(v); i++ {
		switch {
		case v[i] >= '0' && v[i] <= '9':
		case v[i] == '-' && i > 0 && i < len(v)-1 && dashes == 0 && v[i-1] != '-':
			dashes++
		default:
			return false
		}
	}
	return true
}

func (a *App) interpolatePorts(s *compose.Service) error {
	var out []compose.Port
	for i, p := range s.Ports {
		keep, err := a.expandPort(s, i, &p)
		if err != nil {
			return err
		}
		if keep {
			p.At = i + 1
			out = append(out, p)
		}
	}
	if len(s.Ports) > 0 {
		s.Ports = out
	}
	return nil
}

// expandPort expands the fields of a port in place and reports whether the
// entry is still valid.
func (a *App) expandPort(s *compose.Service, i int, p *compose.Port) (bool, error) {
	service := s.Name
	fields := []struct {
		name string
		v    *string
	}{{"published", &p.Published}, {"target", &p.Target}, {"host_ip", &p.HostIP}, {"protocol", &p.Protocol}}
	bad := ""
	for _, f := range fields {
		if !strings.Contains(*f.v, "$") {
			continue
		}
		v, err := a.expandField(service, fmt.Sprintf("ports[%d].%s", i, f.name), *f.v)
		if err != nil {
			return false, err
		}
		*f.v = v
		switch f.name {
		case "published":
			if v != "" && !portNumber(v) {
				bad = f.name
			}
		case "target":
			if !portNumber(v) {
				bad = f.name
			}
		case "protocol":
			if v != "tcp" && v != "udp" && v != "sctp" {
				bad = f.name
			}
		}
		if bad != "" {
			break
		}
	}
	if bad != "" {
		a.leftOut(s, fmt.Sprintf("ports[%d]", i), bad, "is not valid")
		return false, nil
	}
	return true, nil
}

func (a *App) interpolateVolumes(s *compose.Service) error {
	var out []compose.Volume
	for i, v := range s.Volumes {
		keep, err := a.expandVolume(s, i, &v)
		if err != nil {
			return err
		}
		if keep {
			v.At = i + 1
			out = append(out, v)
		}
	}
	if len(s.Volumes) > 0 {
		s.Volumes = out
	}
	return nil
}

// expandVolume expands source and target of a volume in place and reports
// whether the entry is still valid. The note of the parser about a source that
// holds a variable is dropped for the entry: it is decided now.
func (a *App) expandVolume(s *compose.Service, i int, v *compose.Volume) (bool, error) {
	undecided := fmt.Sprintf("volumes[%d].source (holds a variable, bind or named volume not decided)", i)
	hadSource := v.Source != ""
	bad := ""
	for _, f := range []struct {
		name string
		v    *string
	}{{"source", &v.Source}, {"target", &v.Target}} {
		if !strings.Contains(*f.v, "$") {
			continue
		}
		x, err := a.expandField(s.Name, fmt.Sprintf("volumes[%d].%s", i, f.name), *f.v)
		if err != nil {
			return false, err
		}
		*f.v = x
		if bad == "" && ((f.name == "source" && x == "") || (f.name == "target" && !strings.HasPrefix(x, "/"))) {
			bad = f.name
		}
	}
	if bad == "" && v.Mode != "" {
		x, err := a.expandField(s.Name, fmt.Sprintf("volumes[%d].mode", i), v.Mode)
		if err != nil {
			return false, err
		}
		ro, opts, perr := compose.ParseVolumeMode(x)
		if perr != nil {
			bad = "mode"
		}
		v.ReadOnly, v.Options, v.Mode = ro, opts, ""
	}
	for j, u := range s.Unknown {
		if u == undecided {
			s.Unknown = append(s.Unknown[:j:j], s.Unknown[j+1:]...)
			break
		}
	}
	if bad == "" && v.Type == "unresolved" {
		v.Type = compose.SourceType(v.Source)
	}
	if bad == "" && hadSource && v.Source == "" {
		bad = "source"
	}
	if bad != "" {
		a.leftOut(s, fmt.Sprintf("volumes[%d]", i), bad, "is empty or not valid")
		return false, nil
	}
	return true, nil
}
