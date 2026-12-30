package gen

// The named volumes that --volumes keeps in ops volumes. Without Input.KeepVolumes nothing here
// changes the plan.
//
// A volume is kept only when its data is known to be the data of the program: it belongs to one
// service, and its target is a directory of the sysroot in which the observation saw a file
// being made. Everything else is reported and not mounted.

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

const (
	// maxVolumeName is the longest label of a file system that nanos keeps
	// (VOLUME_LABEL_MAX_LEN is 32 with the final zero). ops mounts a volume by its label.
	maxVolumeName = 31
	// volumeRoom is the room, in megabytes, that a volume gets beyond its content and a
	// quarter of it. The file of a volume is sparse.
	volumeRoom = 1024
)

// opsVolumeName is the name in ops of a volume of a project. The names of ops volumes are unique
// in an OPS_HOME, so the project is part of it, and a hash of both keeps apart names that are
// cut or cleaned to the same text.
func opsVolumeName(project, volume string) string {
	sum := sha1.Sum([]byte(project + "\x00" + volume))
	suffix := "-" + hex.EncodeToString(sum[:])[:6]
	base := strings.ReplaceAll(sanitize(project+"_"+volume), ".", "-")
	if len(base) > maxVolumeName-len(suffix) {
		base = base[:maxVolumeName-len(suffix)]
	}
	// a leading "-" would be read by ops as a flag
	base = strings.Trim(base, "-_")
	if base == "" {
		base = "volume"
	}
	return base + suffix
}

// keepVolume adds the named volume s.Volumes[i] to the manifest, or reports why it is not kept.
func (g *generator) keepVolume(s *compose.Service, si ServiceInput, i int, key string, m *plan.Manifest) (plan.Volume, bool) {
	v := s.Volumes[i]
	what := "named volume " + v.Source + " at " + v.Target
	target := path.Clean(v.Target)
	why := g.whyNotKept(s, si, i)
	if why != "" {
		g.add(s.Name, plan.Unsupported, key, what+": it is not kept, no volume is mounted: "+why)
		return plan.Volume{}, false
	}
	vol := plan.Volume{
		Name:   opsVolumeName(projectName(g.in), v.Source),
		Target: target,
		Size:   keptSize(filepath.Join(si.Observed.Sysroot, filepath.FromSlash(target))),
	}
	if m.Mounts == nil {
		m.Mounts = map[string]string{}
	}
	m.Mounts[vol.Name] = target
	msg := what + " is kept in the ops volume " + vol.Name + " (" + vol.Size + "), mounted by Mounts of package.manifest; create it with " + plan.VolumeScriptName + " before ops compose up"
	if v.ReadOnly {
		msg += "; it was read-only, which is not enforced"
	}
	if v.Options != "" {
		msg += "; the options " + v.Options + " are ignored"
	}
	if path.Base(si.Observed.Program) == "postgres" {
		msg += "; warning: postgres leaves postmaster.pid in its data directory when the instance is killed (ops compose down does that), and the next start on the volume may fail on it (measured with the hub package, not with an observed one)"
	}
	g.add(s.Name, plan.Approximated, key, msg)
	return vol, true
}

// whyNotKept says why the named volume s.Volumes[i] is not kept, "" when it is.
func (g *generator) whyNotKept(s *compose.Service, si ServiceInput, i int) string {
	v := s.Volumes[i]
	if g.in.VolumeRefusal != "" {
		return g.in.VolumeRefusal
	}
	if slices.Contains(g.in.Project.Unknown, "include") {
		return "the compose file has include, which is not read, so it is not known whether the volume is shared"
	}
	if g.in.VariableSources[s.Name][v.Index(i)] {
		return "its source in the compose file holds a variable"
	}
	var users []string
	for _, other := range g.in.Project.Services {
		if slices.Contains(other.Unknown, "extends") {
			return "the service " + other.Name + " has extends, which is not read, so it is not known whether the volume is shared"
		}
		if slices.Contains(other.Unknown, "volumes_from") {
			return "the service " + other.Name + " has volumes_from, so it is not known whether the volume is shared"
		}
		for j, o := range other.Volumes {
			switch {
			case o.Type == "unresolved" || (other != s && g.in.VariableSources[other.Name][o.Index(j)]):
				return "a volume of the service " + other.Name + " has a variable in its source, so it is not known whether the volume is shared"
			case o.Type == "volume" && o.Source == v.Source:
				users = append(users, other.Name)
			}
		}
	}
	if len(users) > 1 {
		return "it is mounted more than once (" + strings.Join(users, ", ") + "); a volume shared by services is not supported"
	}
	for _, k := range []string{"external", "name", "driver_opts"} {
		if slices.Contains(g.in.Project.Unknown, "volumes."+v.Source+"."+k) {
			return "the volume has " + k + " in the compose file, so its data is one that exists elsewhere"
		}
	}
	if d := g.in.Project.VolumeDrivers[v.Source]; d != "" && d != "local" {
		return "the volume has the driver " + d + " in the compose file, so its data is one that exists elsewhere"
	}
	if v.NoCopy || slices.Contains(strings.Split(v.Options, ","), "nocopy") {
		return "nocopy asks for a volume that does not start from the files of the image"
	}
	obs := si.Observed
	if si.HubWhole {
		why := "the package of the hub is used whole, so its data directory was not observed from your image"
		if path.Base(obs.Program) == "postgres" {
			why += "; and a second start of that package on a kept data directory fails on postmaster.pid (measured)"
		}
		return why
	}
	target := path.Clean(v.Target)
	if !path.IsAbs(target) || target == "/" || strings.ContainsRune(target, ':') || strings.ContainsFunc(target, unicode.IsControl) {
		return "the target is not a directory that ops can mount on"
	}
	if target == "/etc" || strings.HasPrefix(target, "/etc/") {
		return "it is in /etc, which holds the configuration of the package and files that ops and the tool write"
	}
	var mounts []string
	for j, o := range s.Volumes {
		if j != i {
			mounts = append(mounts, o.Target)
		}
	}
	for _, t := range s.Tmpfs {
		if strings.Contains(t, "$") {
			return "a tmpfs of the service has a variable in its path, so it is not known whether it is under it"
		}
		mounts = append(mounts, t)
	}
	for _, t := range mounts {
		t = path.Clean(t)
		if t == target || strings.HasPrefix(t, target+"/") {
			return "another mount of the service (" + t + ") is at or under it"
		}
	}
	if strings.HasPrefix(path.Clean(obs.Program), target+"/") {
		return "the program is in it, and a later conversion would not update the volume"
	}
	// every component is checked: the script gives this directory to ops, which must not follow
	// a link out of the sysroot
	dir := obs.Sysroot
	for _, part := range strings.Split(strings.TrimPrefix(target, "/"), "/") {
		dir = filepath.Join(dir, part)
		fi, err := os.Lstat(dir)
		if err != nil {
			return "the observation carried no file in it, so it is not known to be the data directory of the program"
		}
		if !fi.IsDir() {
			return "in the package " + target + " is, or goes through, a link or a file, not a plain directory"
		}
	}
	if p := startFileUnder(obs, target); p != "" {
		return "the program is started with a file that is in it (" + p + "), and a later conversion would not update the volume"
	}
	for _, p := range slices.Concat(obs.Made, obs.CreatedAtRuntime) {
		if !strings.HasPrefix(path.Clean(p), target+"/") {
			continue
		}
		if fi, err := os.Lstat(filepath.Join(obs.Sysroot, filepath.FromSlash(path.Clean(p)))); err == nil && fi.Mode().IsRegular() {
			return ""
		}
	}
	return "neither the program nor the entrypoint was seen making a file in it that is in the package, so it is not known to be the data directory of the program (it may be another one, or nothing was written while it was observed: --exercise or --exercise-cmd can make it write)"
}

// startFileUnder is the first file under target that an argument of the program names (an
// absolute path, or one relative to its working directory, also after "="), such as its script
// or its configuration; "" when there is none. A file that was made while the image was
// observed is data and does not count.
func startFileUnder(obs *observe.Result, target string) string {
	made := map[string]bool{}
	for _, p := range slices.Concat(obs.Made, obs.CreatedAtRuntime) {
		made[path.Clean(p)] = true
	}
	for _, arg := range argumentPaths(obs.Argv) {
		p := path.Clean(arg)
		if !path.IsAbs(p) {
			p = path.Join("/", obs.WorkingDir, p)
		}
		if !strings.HasPrefix(p, target+"/") || made[p] {
			continue
		}
		for _, p := range expandWildcard(obs.Sysroot, p) {
			if made[p] {
				continue
			}
			fi, err := os.Lstat(filepath.Join(obs.Sysroot, filepath.FromSlash(p)))
			if err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	return ""
}

// expandWildcard gives the files a path can name: itself, or, for dir/* (a Java class path), the
// entries of dir in the sysroot.
func expandWildcard(sysroot, p string) []string {
	if path.Base(p) != "*" {
		return []string{p}
	}
	dir := filepath.Join(sysroot, filepath.FromSlash(path.Dir(p)))
	// a link is not followed: it can lead out of the sysroot
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		out = append(out, path.Join(path.Dir(p), e.Name()))
	}
	return out
}

// argumentPaths are the texts of the arguments that can name a file: an argument, what follows
// "=" in an option or starts at its first "/" (-c/etc/x.conf), and each part of a list joined
// with ":" (a class path; its wildcards are expanded by startFileUnder).
func argumentPaths(argv []string) []string {
	var out []string
	for _, arg := range argv {
		values := []string{arg}
		if strings.HasPrefix(arg, "-") {
			values = nil
			if _, v, ok := strings.Cut(arg, "="); ok {
				values = append(values, v)
			}
			if i := strings.IndexByte(arg, '/'); i >= 0 {
				values = append(values, arg[i:])
			}
		}
		for _, v := range values {
			for _, p := range append([]string{v}, strings.Split(v, ":")...) {
				if p != "" {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

// keptSize is the size of a volume made from dir: its files, a quarter more and volumeRoom
// megabytes.
func keptSize(dir string) string {
	var total int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	mb := (total + 1024*1024 - 1) / (1024 * 1024)
	return fmt.Sprintf("%dm", mb+mb/4+volumeRoom)
}

// volumesNote says once what holds for every kept volume.
func (g *generator) volumesNote() {
	if !slices.ContainsFunc(g.plan.Services, func(s plan.Service) bool { return len(s.Volumes) > 0 }) {
		return
	}
	name := ""
	if g.in.ProjectNameFrom != "" {
		name = "the names of the volumes are made with the project name " + projectName(g.in) + " (from " + g.in.ProjectNameFrom + "; the -p, --env-file and --project-directory options of docker compose are not known to the tool and can change it). "
	}
	g.add("", plan.Note, "kept volumes", name+"a volume is created from the files of the package under its directory, as the observation carried them (the data written while the image was observed: databases, users, passwords and keys included), not from all the files of the image there and not from a docker volume that you have. A volume that exists is never written again: a new conversion does not update it. To refresh it, delete it by hand (ops volume delete NAME, with the same OPS_HOME), which loses its data, and run the script again. Run "+plan.VolumeScriptName+" before ops compose up: without the volume the instance does not start (ops reports an ip timeout). ops compose down stops an instance with kill -9, so a program must be able to recover from that. It needs an ops with nanovms/ops#1816: an older one gives the Mounts of one package to the services started after it")
}
