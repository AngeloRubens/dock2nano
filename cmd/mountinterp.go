package cmd

import (
	"fmt"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/interp"
)

// interpolateMounts expands the variables in the ports and volumes of every
// service, as docker compose does before it reads them ("${PORT}:80",
// "${DATA_DIR:-./data}:/data"), with the lookup of the other fields (the
// environment, then the .env beside the compose file). Every later reader of
// Service.Ports and Service.Volumes gets the expanded values.
//
// Expanded are published, target, host_ip and protocol of a port, and source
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
// and its field.
func (a *App) interpolateMounts(p *compose.Project, only map[string]bool) error {
	for _, s := range p.Services {
		// a service that is not converted is not read: its variables are not
		// warned about and a ${V:?msg} in it does not stop the conversion
		if notConverted(s, only) != "" {
			continue
		}
		if err := a.interpolatePorts(s); err != nil {
			return err
		}
		if err := a.interpolateVolumes(s); err != nil {
			return err
		}
	}
	return nil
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
		fmt.Fprintf(a.Stderr, "%s: warning: ports[%d] is left out: its %s is not valid after the variables are expanded (a variable that is not set becomes empty)\n", service, i, bad)
		s.Unknown = append(s.Unknown, fmt.Sprintf("ports[%d] (left out: its %s is not valid after the variables are expanded)", i, bad))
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
		fmt.Fprintf(a.Stderr, "%s: warning: volumes[%d] is left out: its %s is empty or not valid after the variables are expanded (a variable that is not set becomes empty)\n", s.Name, i, bad)
		s.Unknown = append(s.Unknown, fmt.Sprintf("volumes[%d] (left out: its %s is empty or not valid after the variables are expanded)", i, bad))
		return false, nil
	}
	return true, nil
}
