package diagnose

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// Docker is what Repair needs from Docker. *docker.Client implements it.
type Docker interface {
	Create(ctx context.Context, o docker.CreateOptions) (string, error)
	Start(ctx context.Context, id string) error
	Wait(ctx context.Context, id string) (int, error)
	Logs(ctx context.Context, id string) ([]byte, error)
	Remove(ctx context.Context, id string, force bool) error
	CopyTar(ctx context.Context, id, containerPath string, w io.Writer) error
}

var _ Docker = (*docker.Client)(nil)

// searchDirs are the directories searched for a library that a console names without a path.
var searchDirs = []string{"/lib", "/usr/lib", "/opt"}

const (
	// searchDepth bounds the search of a library in the image.
	searchDepth = 8
	// maxMatches bounds how many copies of a library are carried: a library found in more than
	// this many places is not copied at all, since it cannot be told which one the program reads.
	maxMatches = 8
	// maxFile bounds the size of one file that is copied.
	maxFile = 1 << 30
	// maxLinks bounds the links that are followed in the image to reach a file.
	maxLinks = 8
	// searchWait bounds the search container.
	searchWait = 2 * time.Minute
)

// libNameRe is what a library name of a console may look like before it goes to find.
var libNameRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._+-]*$`)

// Result is the outcome of the repair of one finding.
type Result struct {
	Finding Finding
	// Repaired is true when at least one file was written to the package and none failed.
	Repaired bool
	// Present is true when nothing was written because every file was in the package already.
	// The failure is then not a missing file (when the console is from a run made after the copy),
	// and the finding is not repaired.
	Present bool
	// Detail says which paths were copied, or why nothing was.
	Detail string
}

// outcome is what the copy of one path came to.
type outcome int

const (
	// failed: nothing was written.
	failed outcome = iota
	// written: the file was copied into the package.
	written
	// present: the file was in the package already and was left as it is.
	present
)

// Repair tries to repair each repairable finding by copying files of the image into the sysroot
// of the package (pkg/sysroot). It never changes a path outside the sysroot, and never writes
// under /proc, /sys or /dev. A finding that is not repairable gets no Result. A failure of one
// finding does not stop the others.
func Repair(ctx context.Context, d Docker, image, pkg string, findings []Finding) []Result {
	var out []Result
	sysroot := filepath.Join(pkg, "sysroot")
	r := &repairer{d: d, image: image, sysroot: sysroot, wrote: map[string]bool{}}
	defer r.close()
	for _, f := range findings {
		if !f.Repairable {
			continue
		}
		res := Result{Finding: f}
		o, detail := r.repair(ctx, f)
		res.Repaired, res.Present, res.Detail = o == written, o == present, detail
		out = append(out, res)
	}
	return out
}

type repairer struct {
	d       Docker
	image   string
	sysroot string
	// id is the container the files are copied from; "" until the first copy.
	id string
	// wrote is the paths this run has copied: two findings that name the same file (a missing
	// file and a missing configuration file, a library and the file of its path) write it once,
	// and both are reported as repaired.
	wrote map[string]bool
}

// close removes the container of the copies, whatever happened to the context of the run.
func (r *repairer) close() {
	if r.id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(context.Background()), 30*time.Second)
	defer cancel()
	r.d.Remove(ctx, r.id, true)
	r.id = ""
}

// container makes, once, the container that files are copied from. It is never started.
func (r *repairer) container(ctx context.Context) (string, error) {
	if r.id != "" {
		return r.id, nil
	}
	id, err := r.d.Create(ctx, docker.CreateOptions{Image: r.image})
	if err != nil {
		return "", err
	}
	r.id = id
	return id, nil
}

func (r *repairer) repair(ctx context.Context, f Finding) (outcome, string) {
	fi, err := os.Stat(r.sysroot)
	if err != nil || !fi.IsDir() {
		return failed, "not repaired: the package has no sysroot directory (" + r.sysroot + ")"
	}
	switch f.Kind {
	case KindMissingFile, KindJDKLib, KindConfigMissing:
		return r.copyOne(ctx, f.Path)
	case KindSharedLib:
		return r.copyLibrary(ctx, f.Path)
	}
	return failed, "not repaired: no repair for " + f.Kind
}

// presentDetail is what is said of a file that was in the package already.
func presentDetail(p string) string {
	return "already in the package: " + p + "; if this console comes from a run made after the file was copied, " +
		"the failure is not a missing file and the cause is elsewhere (a console that was made before the copy still names the file) " +
		"(for a library under a directory that is a link see docs/limits.md, \"A directory that is a link\")"
}

// copyOne copies the path of the image to the same path of the sysroot.
func (r *repairer) copyOne(ctx context.Context, p string) (outcome, string) {
	if err := checkPath(r.sysroot, p); err != nil {
		return failed, "not repaired: " + err.Error()
	}
	target := filepath.Join(r.sysroot, filepath.FromSlash(p))
	if r.wrote[p] {
		return written, "copied " + p
	}
	if fi, err := os.Lstat(target); err == nil && fi.Mode().IsRegular() {
		return present, presentDetail(p)
	}
	id, err := r.container(ctx)
	if err != nil {
		return failed, "not repaired: " + err.Error()
	}
	if err := r.fetch(ctx, id, p); err != nil {
		return failed, "not repaired: " + p + ": " + err.Error()
	}
	r.wrote[p] = true
	return written, "copied " + p
}

// copyLibrary searches the image for the library by its name and copies each match to its own
// path of the sysroot. The finding is repaired when at least one match was written and none
// failed; when every match was in the package already, nothing was repaired.
func (r *repairer) copyLibrary(ctx context.Context, name string) (outcome, string) {
	if !libNameRe.MatchString(name) {
		return failed, "not repaired: " + name + " is not a library name that is searched for"
	}
	found, err := r.search(ctx, name)
	if err != nil {
		return failed, "not repaired: the search for " + name + " in the image failed: " + err.Error()
	}
	switch {
	case len(found) == 0:
		return failed, "not repaired: " + name + " was not found under " + strings.Join(searchDirs, " ") + " in the image"
	case len(found) > maxMatches:
		return failed, fmt.Sprintf("not repaired: %s was found in %d places, more than the %d that are copied", name, len(found), maxMatches)
	}
	var done, there, bad []string
	for _, p := range found {
		o, detail := r.copyOne(ctx, p)
		switch o {
		case written:
			done = append(done, p)
		case present:
			there = append(there, p)
		default:
			bad = append(bad, strings.TrimPrefix(detail, "not repaired: "))
		}
	}
	switch {
	case len(bad) > 0:
		return failed, "not repaired: " + strings.Join(bad, "; ")
	case len(done) == 0:
		return present, presentDetail(strings.Join(there, ", "))
	case len(there) > 0:
		return written, "copied " + strings.Join(done, ", ") + "; already in the package: " + strings.Join(there, ", ")
	}
	return written, "copied " + strings.Join(done, ", ")
}

// search runs find in a container of the image and returns the paths whose last element is name.
func (r *repairer) search(ctx context.Context, name string) ([]string, error) {
	ep := []string{"find"}
	args := append([]string{}, searchDirs...)
	args = append(args, "-maxdepth", fmt.Sprint(searchDepth), "(", "-type", "f", "-o", "-type", "l", ")", "-name", name)
	id, err := r.d.Create(ctx, docker.CreateOptions{Image: r.image, Entrypoint: &ep, Cmd: args})
	if err != nil {
		return nil, err
	}
	defer func() {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		r.d.Remove(c, id, true)
	}()
	wctx, cancel := context.WithTimeout(ctx, searchWait)
	defer cancel()
	if err := r.d.Start(wctx, id); err != nil {
		return nil, err
	}
	// find exits with status 1 when one of the directories is not there: the output is read
	// whatever the status is
	if _, err := r.d.Wait(wctx, id); err != nil {
		return nil, err
	}
	logs, err := r.d.Logs(ctx, id)
	if err != nil {
		return nil, err
	}
	var out []string
	seen := map[string]bool{}
	for _, l := range strings.Split(string(logs), "\n") {
		l = strings.TrimRight(l, "\r")
		if !underSearchDirs(l) || path.Base(l) != name || seen[l] {
			continue
		}
		seen[l] = true
		out = append(out, l)
	}
	return out, nil
}

// underSearchDirs says whether p is a path below one of the directories that were searched.
func underSearchDirs(p string) bool {
	for _, d := range searchDirs {
		if strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}

// checkPath refuses the paths that must not be written in the sysroot: not absolute, with a ..
// element, under /proc, /sys, /dev or one of the files the container runtime writes, and any path
// that, through a link of the sysroot, leaves it.
func checkPath(sysroot, p string) error {
	switch {
	case !path.IsAbs(p) || strings.ContainsRune(p, 0):
		return fmt.Errorf("the path %q is not an absolute path", p)
	case hasDotDot(p):
		return fmt.Errorf("the path %s has a .. element", p)
	case trace.NotCarried(path.Clean(p)):
		return fmt.Errorf("the path %s is of the kernel or of the container runtime, never carried", p)
	case path.Clean(p) == "/":
		return errors.New("the path / is not a file")
	}
	if !trace.InsideSysroot(sysroot, filepath.Join(sysroot, filepath.FromSlash(p))) {
		return fmt.Errorf("the path %s leads outside the package, through a link of the sysroot", p)
	}
	return nil
}

func hasDotDot(p string) bool {
	for _, e := range strings.Split(p, "/") {
		if e == ".." {
			return true
		}
	}
	return false
}

// errStopped ends the stream of a copy once its first entry is known.
var errStopped = errors.New("the rest of the copy is not needed")

// fetch writes the file p of the container at p of the sysroot. A link of the image is followed
// (at most maxLinks times) and the file it leads to is written under the name asked for.
func (r *repairer) fetch(ctx context.Context, id, p string) error {
	src := p
	for hops := 0; ; hops++ {
		if hops > maxLinks {
			return errors.New("too many links in the image")
		}
		link, err := r.fetchEntry(ctx, id, src, p)
		if err != nil {
			return err
		}
		if link == "" {
			return nil
		}
		src = trace.ResolveLink(src, link)
	}
}

// fetchEntry reads the first entry of the tar of docker cp for src. A regular file is written at
// dst of the sysroot and "" is returned; a link gives its text.
func (r *repairer) fetchEntry(ctx context.Context, id, src, dst string) (string, error) {
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := r.d.CopyTar(cctx, id, src, pw)
		pw.CloseWithError(err)
		done <- err
	}()
	finished := false
	stop := func() error {
		if finished {
			return nil
		}
		finished = true
		cancel()
		pr.CloseWithError(errStopped)
		return <-done
	}
	defer stop()

	tr := tar.NewReader(pr)
	hdr, err := tr.Next()
	if err == io.EOF {
		if cerr := stop(); cerr != nil {
			return "", cerr
		}
		return "", errors.New("docker cp gave nothing for it")
	}
	if err != nil {
		if cerr := stop(); cerr != nil && !errors.Is(cerr, errStopped) {
			return "", cerr
		}
		return "", err
	}
	mode := hdr.FileInfo().Mode()
	switch {
	case mode&os.ModeSymlink != 0:
		stop()
		return hdr.Linkname, nil
	case mode.IsRegular():
		if hdr.Size > maxFile {
			return "", fmt.Errorf("it is larger than %d bytes", int64(maxFile))
		}
		return "", writeFile(r.sysroot, dst, tr, mode.Perm())
	case mode.IsDir():
		stop()
		return "", errors.New("it is a directory in the image")
	}
	stop()
	return "", errors.New("it is not a file or a link in the image")
}

// tempPrefix starts the name of the temporary file of writeFile.
const tempPrefix = ".diagnose-"

// staleTempAge is how old a temporary file must be before the next write removes it. A copy of
// one file takes seconds, so a file of this age belongs to a run that is gone.
const staleTempAge = 10 * time.Minute

// tempClock is the clock of removeStaleTemps; a test sets it.
var tempClock = time.Now

// staleTempRe is the name that os.CreateTemp gives to the temporary file (the prefix and digits).
var staleTempRe = regexp.MustCompile(`^\.diagnose-[0-9]+$`)

// removeStaleTemps removes from dir the temporary files that an earlier run left when it was
// killed between the creation of the file and its rename: such a file would ship in the next
// image. Only a regular file (a link is not followed) with exactly that name and older than
// staleTempAge is removed: a younger one may be the file of a repair that runs now on the same
// package. The errors are ignored: a file that stays does no harm other than its size.
func removeStaleTemps(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !staleTempRe.MatchString(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		if fi, err := e.Info(); err != nil || tempClock().Sub(fi.ModTime()) < staleTempAge {
			continue
		}
		os.Remove(filepath.Join(dir, e.Name()))
	}
}

// writeFile writes the data to dst of the sysroot (checked by checkPath before) through a temporary file of the same directory
// that is renamed into place, so that a failed copy leaves nothing half written.
func writeFile(sysroot, dst string, data io.Reader, perm os.FileMode) error {
	target := filepath.Join(sysroot, filepath.FromSlash(dst))
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	// a link made in the sysroot by the directory just made is not followed outside
	if !trace.InsideSysroot(sysroot, dir) {
		return fmt.Errorf("the directory of %s leads outside the package", dst)
	}
	if fi, err := os.Lstat(target); err == nil && fi.IsDir() {
		return errors.New("the package has a directory under that name")
	}
	removeStaleTemps(dir)
	tmp, err := os.CreateTemp(dir, tempPrefix+"*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = io.Copy(tmp, io.LimitReader(data, maxFile))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(name, perm|0600)
	}
	if err == nil {
		err = os.Rename(name, target)
	}
	if err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
