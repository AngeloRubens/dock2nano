// Package carry adds to the sysroot of a package what a COPY or ADD of the
// Dockerfile put at its destination in the built image, also when the
// observation did not see the program use it.
//
// Nothing that is in the sysroot already is replaced. Files are staged and
// published only after the whole destination was read within the limits.
// Links that lead outside the destination, paths reached through a link,
// kernel paths and paths under a mount are not carried, and the result says
// so.
package carry

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// Source reads the files of an image. *docker.ImageFiles implements it.
type Source interface {
	Tar(ctx context.Context, p string, fn func(h *tar.Header, r io.Reader) (more bool, err error)) (found bool, err error)
}

// Limits of what one service gets.
const (
	DefaultMaxFiles = 10000
	DefaultMaxBytes = 512 << 20
	// maxStream bounds the archive read for one destination, and maxEntries its entries.
	maxStream   = 1 << 30
	maxEntries  = 100000
	destTimeout = 2 * time.Minute
	// DefaultMaxTime bounds all that is read for one service.
	DefaultMaxTime = 10 * time.Minute
)

// File is a file or a link that was added.
type File struct {
	Path string
	Size int64
}

// Result is what happened to one destination.
type Result struct {
	// Added are the files and links put in the sysroot.
	Added []File
	// Present counts the files that were in the package already.
	Present int
	// Absent is true when the destination is not in the built image.
	Absent bool
	// Dirs are the directories with nothing in them that were made.
	Dirs []string
	// Why is set when the destination, or a named file of it, is not carried.
	Why []string
	// Links are the paths of the links put in the sysroot, for Judge.
	Links []string
	// Notes is what Judge says of links that are as they are in the image.
	Notes []string
	// Shared is true when the destination is a directory of the system, of
	// which only the named files are carried.
	Shared bool
}

// Carrier carries the destinations of one service.
type Carrier struct {
	Source  Source
	Sysroot string
	// Mounted says why a path of the image is hidden at run time (a mount), or "".
	Mounted func(p string) string
	// MaxFiles and MaxBytes bound what is added in all the calls; 0 means the default.
	MaxFiles int
	MaxBytes int64
	// MaxStream and MaxEntries bound the archive read for one destination,
	// DestTimeout the time of one destination or named file, and MaxTime the
	// time of all the calls from the first one; 0 means the default.
	MaxStream   int64
	MaxEntries  int
	DestTimeout time.Duration
	MaxTime     time.Duration
	// Excluded says why a path of the image is left out for another reason, or "".
	Excluded func(p string) string
	// Own says why a path of the image is left out on purpose, or "". It is said in Notes:
	// nothing is missing from the package because of it.
	Own func(p string) string
	// NamedAbsent is the reason for a named file that is not in the image; ""
	// means that it is not in the built image.
	NamedAbsent string

	files int
	bytes int64
	// deadline ends the time of the service; over is set when the file being
	// read does not fit in what is left of the limits of the service.
	deadline time.Time
	over     bool
	// dirs are the paths already seen to be directories of the image, so that
	// the many files of one directory do not ask for it again.
	dirs map[string]bool
}

// stopped says why nothing more is looked up, or "".
func (c *Carrier) stopped() string {
	switch {
	case c.files >= c.maxFiles() || c.bytes >= c.maxBytes():
		return "the limit of files or bytes for the service was reached"
	case !c.deadline.IsZero() && !time.Now().Before(c.deadline):
		return "the time limit for the service was reached"
	}
	return ""
}

func (c *Carrier) maxFiles() int {
	if c.MaxFiles != 0 {
		return c.MaxFiles
	}
	return DefaultMaxFiles
}

func (c *Carrier) maxBytes() int64 {
	if c.MaxBytes != 0 {
		return c.MaxBytes
	}
	return DefaultMaxBytes
}

func (c *Carrier) destTimeout() time.Duration {
	if c.DestTimeout != 0 {
		return c.DestTimeout
	}
	return destTimeout
}

// timeWhy says which time limit ended the reading.
func (c *Carrier) timeWhy() string {
	if why := c.stopped(); why != "" {
		return why
	}
	return "reading it took longer than " + c.destTimeout().String()
}

// readContext bounds the reading of one destination or named file.
func (c *Carrier) readContext(ctx context.Context) (context.Context, context.CancelFunc) {
	end := time.Now().Add(c.destTimeout())
	if c.deadline.Before(end) {
		end = c.deadline
	}
	return context.WithDeadline(ctx, end)
}

var shared = []string{
	"/", "/bin", "/boot", "/etc", "/etc/ssl", "/home", "/lib", "/lib32", "/lib64", "/libx32", "/media", "/mnt", "/opt", "/root", "/run", "/sbin", "/srv", "/tmp",
	"/usr", "/usr/bin", "/usr/include", "/usr/lib", "/usr/lib32", "/usr/lib64", "/usr/libexec", "/usr/sbin", "/usr/share", "/usr/src",
	"/usr/local", "/usr/local/bin", "/usr/local/etc", "/usr/local/include", "/usr/local/lib", "/usr/local/sbin", "/usr/local/share", "/usr/local/src",
	"/var", "/var/cache", "/var/lib", "/var/log", "/var/run", "/var/tmp", "/var/www",
}

// Shared tells whether p is a directory of the system, which holds files of the
// base image that no instruction of the Dockerfile added: the directory is
// never carried whole. They are those of the list above, the directories
// directly under /usr/lib, /usr/local/lib, /lib and /home (the home of each
// user), everything under /etc/ssl, and every directory named site-packages or
// dist-packages (the packages of Python).
func Shared(p string) bool {
	d, b := path.Dir(p), path.Base(p)
	return slices.Contains(shared, p) || d == "/usr/lib" || d == "/usr/local/lib" || d == "/lib" || d == "/home" ||
		strings.HasPrefix(p, "/etc/ssl/") || b == "site-packages" || b == "dist-packages"
}

// Dest carries what is at dest, an absolute clean path of the image. names are
// the files, relative to dest, that the instruction itself put there; they are
// used when dest is a directory of the system, and are nil when they are not
// known. The error is for a failure of the machine or an interrupted run.
func (c *Carrier) Dest(ctx context.Context, dest string, names []string) (Result, error) {
	var res Result
	if c.deadline.IsZero() {
		max := c.MaxTime
		if max == 0 {
			max = DefaultMaxTime
		}
		c.deadline = time.Now().Add(max)
	}
	if why := c.stopped(); why != "" {
		res.Why = append(res.Why, "it was not looked at: "+why)
		return res, nil
	}
	if why := c.own(dest); why != "" {
		res.Notes = append(res.Notes, fmt.Sprintf("%+q is left out because %s", dest, why))
		return res, nil
	}
	cctx, cancel := c.readContext(ctx)
	defer cancel()
	typ, why, err := c.look(cctx, dest)
	switch {
	case ctx.Err() != nil:
		return res, ctx.Err()
	case err != nil && cctx.Err() != nil:
		res.Why = append(res.Why, c.timeWhy()+": nothing of it is added")
		return res, nil
	case err != nil:
		res.Why = append(res.Why, fmt.Sprintf("the image could not be read (%+q)", err.Error()))
		return res, nil
	case why != "":
		res.Why = append(res.Why, why)
		return res, nil
	case typ == 0:
		res.Absent = true
		return res, nil
	}
	if typ != tar.TypeDir || !Shared(dest) {
		return c.copy(ctx, cctx, dest, typ)
	}
	res.Shared = true
	c.over = false
	if len(names) == 0 {
		res.Why = append(res.Why, "it is a directory of the system, which is not carried whole, and the names of the files the instruction added are not known")
		return res, nil
	}
	for i, n := range names {
		p := path.Join(dest, n)
		if p == dest || !strings.HasPrefix(p, strings.TrimSuffix(dest, "/")+"/") {
			continue
		}
		if why := c.own(p); why != "" {
			res.Notes = append(res.Notes, fmt.Sprintf("%+q is left out because %s", p, why))
			continue
		}
		why := c.stopped()
		if why == "" && c.over {
			why = "a file before them does not fit in the limit of files or bytes for the service"
		}
		if why != "" {
			res.Why = append(res.Why, fmt.Sprintf("%d named files were not looked at: %s", len(names)-i, why))
			break
		}
		// each file has its own time: a directory of the system can be named many
		nctx, ncancel := c.readContext(ctx)
		typ, why, err := c.look(nctx, p)
		var one Result
		switch {
		case ctx.Err() != nil:
			ncancel()
			return res, ctx.Err()
		case err != nil && nctx.Err() != nil:
			why = c.timeWhy()
		case err != nil:
			why = fmt.Sprintf("the image could not be read (%+q)", err.Error())
		case why == "" && typ == 0:
			if why = c.NamedAbsent; why == "" {
				why = "it is not in the built image"
			}
		case why == "" && typ == tar.TypeDir:
			why = "it is a directory in a directory of the system, so which of its files the instruction added is not known"
		case why == "":
			if one, err = c.copy(ctx, nctx, p, typ); err != nil {
				ncancel()
				return res, err
			}
		}
		ncancel()
		if why != "" {
			one.Why = []string{why}
		}
		for _, w := range one.Why {
			res.Why = append(res.Why, fmt.Sprintf("%+q: %s", p, w))
		}
		res.Added = append(res.Added, one.Added...)
		res.Links = append(res.Links, one.Links...)
		res.Present += one.Present
	}
	return res, nil
}

func (c *Carrier) own(p string) string {
	if c.Own == nil {
		return ""
	}
	return c.Own(p)
}

// Judge names the links of res that lead to nothing in the package: in res.Why,
// or in res.Notes when they lead to nothing in the image either. It is called
// once every destination is in the package, as one can hold the target of a link
// of another. The error is for a failure of the machine or an interrupted run.
func (c *Carrier) Judge(ctx context.Context, res *Result) error {
	if len(res.Links) == 0 {
		return nil
	}
	root, err := os.OpenRoot(c.Sysroot)
	if err != nil {
		return fmt.Errorf("carry: opening the sysroot: %w", err)
	}
	defer root.Close()
	var missing, asInImage tally
	for _, l := range res.Links {
		if !c.dangles(root, filepath.FromSlash(l[1:])) {
			continue
		}
		if c.danglesInImage(ctx, l) {
			asInImage.add(l)
		} else {
			missing.add(l)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if missing.n > 0 {
		res.Why = append(res.Why, missing.say("targets of links: the links are in the package and lead to nothing there"))
	}
	if asInImage.n > 0 {
		res.Notes = append(res.Notes, asInImage.say("links that lead to nothing in the built image either"))
	}
	return nil
}

// danglesInImage tells whether the link at p of the image is known to lead to
// nothing there: false also when the image cannot be asked.
func (c *Carrier) danglesInImage(ctx context.Context, p string) bool {
	if c.stopped() != "" {
		return false
	}
	cctx, cancel := c.readContext(ctx)
	defer cancel()
	done, rest, hops := "/", strings.Split(p, "/"), 0
	for len(rest) > 0 {
		s := rest[0]
		rest = rest[1:]
		switch s {
		case "", ".":
			continue
		case "..":
			done = path.Dir(done)
			continue
		}
		q := path.Join(done, s)
		if c.dirs[q] {
			done = q
			continue
		}
		var typ byte
		var link string
		found, err := c.Source.Tar(cctx, q, func(h *tar.Header, _ io.Reader) (bool, error) {
			typ, link = h.Typeflag, h.Linkname
			return false, nil
		})
		switch {
		case err != nil || cctx.Err() != nil:
			return false
		case !found:
			return true
		case typ != tar.TypeSymlink:
			done = q
			continue
		}
		if hops++; hops > 40 {
			return true
		}
		if path.IsAbs(link) {
			done = "/"
		}
		rest = append(strings.Split(link, "/"), rest...)
	}
	return false
}

// imageReader keeps the error of reading the archive of the image, which is
// told apart from an error of this machine.
type imageReader struct {
	r   io.Reader
	err error
}

func (r *imageReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil {
		r.err = err
	}
	return n, err
}

// look gives the type of the entry at p in the image, 0 when there is none,
// and why p is not carried at all.
func (c *Carrier) look(ctx context.Context, p string) (byte, string, error) {
	if trace.NotCarried(p) {
		return 0, "it is a kernel path or a file that the container runtime writes", nil
	}
	if c.Mounted != nil {
		if why := c.Mounted(p); why != "" {
			return 0, why, nil
		}
	}
	if c.Excluded != nil {
		if why := c.Excluded(p); why != "" {
			return 0, why, nil
		}
	}
	if p == "/" {
		return tar.TypeDir, "", nil
	}
	var prefixes []string
	for q := p; q != "/"; q = path.Dir(q) {
		prefixes = append(prefixes, q)
	}
	slices.Reverse(prefixes)
	var typ byte
	for _, q := range prefixes {
		if q != p && c.dirs[q] {
			continue
		}
		var link string
		found, err := c.Source.Tar(ctx, q, func(h *tar.Header, _ io.Reader) (bool, error) {
			typ, link = h.Typeflag, h.Linkname
			return false, nil
		})
		if err != nil || !found {
			return 0, "", err
		}
		if typ == tar.TypeSymlink {
			return 0, fmt.Sprintf("%+q is a link (to %+q) in the image, and what is reached through a link is not carried", q, link), nil
		}
		if q != p && typ != tar.TypeDir {
			return 0, "", nil
		}
		if typ == tar.TypeDir {
			if c.dirs == nil {
				c.dirs = map[string]bool{}
			}
			c.dirs[q] = true
		}
	}
	return typ, "", nil
}

// maxNamed is how many of the entries that are left out for one reason are named.
const maxNamed = 3

// tally counts the entries left out for one reason and names the first ones.
type tally struct {
	n    int
	some []string
}

func (t *tally) add(p string) {
	t.n++
	if len(t.some) < maxNamed {
		t.some = append(t.some, fmt.Sprintf("%+q", p))
	}
}

// say is the count, what was counted and some of the names.
func (t tally) say(what string) string {
	return fmt.Sprintf("%d %s (such as %s)", t.n, what, strings.Join(t.some, ", "))
}

// dangles tells whether the link at target, relative to the sysroot, leads to
// nothing there. A path under a mount is taken to be there at run time.
func (c *Carrier) dangles(root *os.Root, target string) bool {
	done, rest, hops := "/", strings.Split(filepath.ToSlash(target), "/"), 0
	for len(rest) > 0 {
		s := rest[0]
		rest = rest[1:]
		switch s {
		case "", ".":
			continue
		case "..":
			done = path.Dir(done)
			continue
		}
		p := path.Join(done, s)
		if c.Mounted != nil && c.Mounted(p) != "" {
			return false
		}
		name := filepath.FromSlash(p[1:])
		fi, err := root.Lstat(name)
		if err != nil {
			return true
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			done = p
			continue
		}
		// what is above name holds no link: each was resolved
		to, err := os.Readlink(filepath.Join(c.Sysroot, name))
		if hops++; err != nil || hops > 40 {
			return true
		}
		if path.IsAbs(to) {
			done = "/"
		}
		rest = append(strings.Split(to, "/"), rest...)
	}
	return false
}

type staged struct {
	target string // relative to the sysroot
	name   string // the staged copy, relative to the sysroot
	link   string // the text of a symbolic link
	size   int64
}

var errLimit = errors.New("limit")

// copy reads dest (a file or a directory) out of the image and puts in the
// sysroot what is not there.
func (c *Carrier) copy(ctx, cctx context.Context, dest string, typ byte) (Result, error) {
	var res Result
	maxFiles, maxBytes := c.maxFiles(), c.maxBytes()
	streamMax, entriesMax := c.MaxStream, c.MaxEntries
	if streamMax == 0 {
		streamMax = maxStream
	}
	if entriesMax == 0 {
		entriesMax = maxEntries
	}
	root, err := os.OpenRoot(c.Sysroot)
	if err != nil {
		return res, fmt.Errorf("carry: opening the sysroot: %w", err)
	}
	defer root.Close()
	stage, err := os.MkdirTemp(c.Sysroot, ".carry-")
	if err != nil {
		return res, fmt.Errorf("carry: preparing the files: %w", err)
	}
	defer os.RemoveAll(stage)

	base := path.Base(dest)
	var files, links []staged
	var dirs []string
	// the staged copy (or the place in the sysroot) of each regular file, for hard links
	regular := map[string]string{}
	var bytes, stream int64
	entries := 0
	var outside, mounted, excluded, own, other, linked tally
	excludedWhy, ownWhy := "", ""
	var hostErr error
	over := fmt.Sprintf("it goes over the limit of %d files or %d MiB for the service (or of %d MiB of archive for one destination): nothing of it is added", maxFiles, maxBytes>>20, streamMax>>20)

	found, err := c.Source.Tar(cctx, dest, func(h *tar.Header, r io.Reader) (bool, error) {
		entries++
		stream += h.Size
		if entries > entriesMax || stream > streamMax {
			return false, errLimit
		}
		name := strings.TrimSuffix(h.Name, "/")
		p := dest
		if typ == tar.TypeDir {
			if name == base {
				dirs = append(dirs, dest)
				return true, nil
			}
			rel, ok := strings.CutPrefix(name, base+"/")
			if !ok || path.Clean(rel) != rel || rel == ".." || strings.HasPrefix(rel, "../") {
				other.add(h.Name)
				return true, nil
			}
			p = path.Join(dest, rel)
		}
		if trace.NotCarried(p) {
			other.add(p)
			return true, nil
		}
		if c.Mounted != nil && c.Mounted(p) != "" {
			mounted.add(p)
			return true, nil
		}
		if why := c.own(p); why != "" {
			own.add(p)
			ownWhy = why
			return true, nil
		}
		if c.Excluded != nil {
			if why := c.Excluded(p); why != "" {
				excluded.add(p)
				excludedWhy = why
				return true, nil
			}
		}
		// Localize rejects names that could change meaning on the host filesystem.
		target, err := filepath.Localize(strings.TrimPrefix(p, "/"))
		if err != nil {
			other.add(p)
			return true, nil
		}
		info, err := root.Lstat(target)
		there := err == nil
		switch h.Typeflag {
		case tar.TypeDir:
			dirs = append(dirs, p)
		case tar.TypeSymlink:
			if there {
				res.Present++
				return true, nil
			}
			to := path.Join(path.Dir(p), h.Linkname)
			// a text that is not clean ("x/..") can lead elsewhere than it reads;
			// a slash at the end ("lazy/") or a "./" at the start does not
			text := strings.TrimRight(h.Linkname, "/")
			for strings.HasPrefix(text, "./") {
				text = strings.TrimLeft(text[2:], "/")
			}
			if path.IsAbs(h.Linkname) || path.Clean(text) != text || typ != tar.TypeDir || (to != dest && !strings.HasPrefix(to, dest+"/")) {
				outside.add(p)
				return true, nil
			}
			if c.files+len(files)+len(links) >= maxFiles {
				c.over = true
				return false, errLimit
			}
			links = append(links, staged{target: target, link: h.Linkname})
		case tar.TypeReg, tar.TypeLink:
			if there {
				res.Present++
				if info.Mode().IsRegular() && h.Typeflag == tar.TypeReg {
					regular[name] = target
				}
				return true, nil
			}
			size, from := h.Size, ""
			if h.Typeflag == tar.TypeLink {
				from = regular[strings.TrimSuffix(h.Linkname, "/")]
				if from == "" {
					other.add(p)
					return true, nil
				}
				fi, err := root.Stat(from)
				if err != nil {
					hostErr = err
					return false, err
				}
				size = fi.Size()
			}
			if c.files+len(files)+len(links) >= maxFiles || size > maxBytes-c.bytes-bytes {
				c.over = true
				return false, errLimit
			}
			tmp := filepath.Join(filepath.Base(stage), fmt.Sprintf("%d", len(files)))
			mode := fs.FileMode(h.Mode)&0777 | 0600
			var out *os.File
			if out, hostErr = root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode); hostErr != nil {
				return false, hostErr
			}
			// the error of the image and the error of this machine are told apart
			src := &imageReader{r: r}
			var copyErr error
			if from == "" {
				_, copyErr = io.CopyN(out, src, size)
			} else {
				var in *os.File
				if in, copyErr = root.Open(from); copyErr == nil {
					_, copyErr = io.CopyN(out, in, size)
					in.Close()
				}
			}
			closeErr := out.Close()
			if copyErr != nil && src.err != nil && errors.Is(copyErr, src.err) {
				return false, fmt.Errorf("reading %+q: %w", p, copyErr)
			}
			if hostErr = errors.Join(copyErr, closeErr); hostErr != nil {
				return false, hostErr
			}
			// the mode of the image, whatever the umask
			if hostErr = root.Chmod(tmp, mode); hostErr != nil {
				return false, hostErr
			}
			bytes += size
			if h.Typeflag == tar.TypeReg {
				regular[name] = tmp
			}
			files = append(files, staged{target: target, name: tmp, size: size})
		default:
			other.add(p)
		}
		return true, nil
	})
	switch {
	case ctx.Err() != nil:
		return res, ctx.Err()
	case hostErr != nil:
		return res, fmt.Errorf("carry: writing the files of %+q: %w", dest, hostErr)
	case errors.Is(err, errLimit):
		res.Present = 0
		res.Why = append(res.Why, over)
		return res, nil
	case cctx.Err() != nil:
		res.Present = 0
		res.Why = append(res.Why, c.timeWhy()+": nothing of it is added")
		return res, nil
	case err != nil:
		res.Present = 0
		res.Why = append(res.Why, fmt.Sprintf("the image could not be read (%+q): nothing of it is added", err.Error()))
		return res, nil
	case !found:
		res.Absent = true
		return res, nil
	}

	var published []string
	for _, f := range slices.Concat(files, links) {
		if !safeParent(root, filepath.Dir(f.target)) {
			linked.add("/" + filepath.ToSlash(f.target))
			continue
		}
		if err := mkdirAll(root, filepath.Dir(f.target)); err != nil {
			return res, fmt.Errorf("carry: making a directory for %+q: %w", f.target, err)
		}
		if _, err := root.Lstat(f.target); !os.IsNotExist(err) {
			res.Present++
			continue
		}
		if f.link != "" {
			// os.Root has no Symlink here: the parents were checked above and hold no link
			err = os.Symlink(f.link, filepath.Join(c.Sysroot, f.target))
			published = append(published, f.target)
		} else {
			err = root.Rename(f.name, f.target)
		}
		if err != nil {
			return res, fmt.Errorf("carry: adding %+q: %w", f.target, err)
		}
		c.files++
		c.bytes += f.size
		res.Added = append(res.Added, File{Path: "/" + filepath.ToSlash(f.target), Size: f.size})
	}
	// empty directories of the destination
	var made []string
	for _, d := range dirs {
		target, err := filepath.Localize(strings.TrimPrefix(d, "/"))
		if err != nil || !safeParent(root, target) {
			continue
		}
		_, lerr := root.Lstat(target)
		if err := mkdirAll(root, target); err != nil {
			return res, fmt.Errorf("carry: making the directory %+q: %w", d, err)
		}
		if os.IsNotExist(lerr) {
			made = append(made, d)
		}
	}
	for _, d := range made {
		if in, err := fs.ReadDir(root.FS(), strings.TrimPrefix(d, "/")); err == nil && len(in) == 0 {
			res.Dirs = append(res.Dirs, d)
		}
	}
	slices.Sort(res.Dirs)
	for _, target := range published {
		res.Links = append(res.Links, "/"+filepath.ToSlash(target))
	}
	sort.Slice(res.Added, func(i, j int) bool { return res.Added[i].Path < res.Added[j].Path })
	for _, n := range []struct {
		t    tally
		what string
	}{
		{outside, "links that are absolute, lead outside the destination or are not written as a plain path"},
		{mounted, "entries under a mount of the service"},
		{excluded, "entries left out because " + excludedWhy},
		{linked, "files whose place in the package is reached through a link or is taken by a file"},
		{other, "entries that are special files, kernel paths, names that cannot be written or hard links to a file that was not read"},
	} {
		if n.t.n > 0 {
			res.Why = append(res.Why, n.t.say(n.what))
		}
	}
	if own.n > 0 {
		res.Notes = append(res.Notes, own.say("entries left out because "+ownWhy))
	}
	return res, nil
}

// mkdirAll makes a directory of the sysroot and those above it that are not
// there, with the mode 0755 whatever the umask.
func mkdirAll(root *os.Root, dir string) error {
	if dir == "." {
		return nil
	}
	if fi, err := root.Stat(dir); err == nil && fi.IsDir() {
		return nil
	}
	if err := mkdirAll(root, filepath.Dir(dir)); err != nil {
		return err
	}
	if err := root.Mkdir(dir, 0755); err != nil {
		return err
	}
	return root.Chmod(dir, 0755)
}

// safeParent rejects a path that is, or lies below, a link or a file of the sysroot.
func safeParent(root *os.Root, parent string) bool {
	for p := parent; p != "."; p = filepath.Dir(p) {
		fi, err := root.Lstat(p)
		if !os.IsNotExist(err) && (err != nil || !fi.IsDir()) {
			return false
		}
	}
	return true
}
