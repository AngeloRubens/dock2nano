package observe

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// NoteApacheLogs begins the warnings of the rewrite of the log directives of apache.
const NoteApacheLogs = "apache log directive not rewritten"

// ApacheLog is one ErrorLog, CustomLog, TransferLog or GlobalLog directive of the package whose
// target was rewritten, or (Directive "link") a link of the logs directory to the console that was removed.
type ApacheLog struct {
	// File is the configuration file, as a path in the image.
	File string
	// Directive is ErrorLog, CustomLog, TransferLog or GlobalLog as written, or "link".
	Directive string
	// Old is the target that was in the file, New the one that replaces it ("" for a removed link).
	Old, New string
}

const (
	apacheErrorLog  = "logs/error_log"
	apacheAccessLog = "logs/access_log"

	// maxApacheFiles is the most configuration files that are read.
	maxApacheFiles = 200
	// maxApacheDepth is the deepest chain of Include directives that is followed.
	maxApacheDepth = 10
	maxApacheConf  = 4 << 20
)

var (
	// apacheDirective matches the start of a directive line: leading blanks, the name, and the
	// blanks before its first argument.
	apacheDirective = regexp.MustCompile(`^(\s*)([A-Za-z]+)(\s+)(\S.*)$`)
	// fdTarget is a target that names a standard stream of the process.
	fdTarget = regexp.MustCompile(`^/(proc/self/fd|dev/fd)/[0-9]+$`)
)

// splitTarget cuts the first argument of a directive: a word, or a quoted string (the quotes are
// not part of the result). rest is what follows it, with its leading blanks.
func splitTarget(args string) (target, rest string, quoted bool) {
	if args == "" {
		return "", "", false
	}
	if q := args[0]; q == '"' || q == '\'' {
		if end := strings.IndexByte(args[1:], q); end >= 0 {
			return args[1 : 1+end], args[2+end:], true
		}
	}
	if i := strings.IndexAny(args, " \t\r"); i >= 0 {
		return args[:i], args[i:], false
	}
	return args, "", false
}

// consoleTarget says whether a target of a log directive is a stream of the console that nanos
// does not have (/proc/self/fd/N, /dev/fd/N, /dev/stdout, /dev/stderr).
func consoleTarget(t string) bool {
	return t == "/dev/stdout" || t == "/dev/stderr" || fdTarget.MatchString(t)
}

// logicalLine is a line of the configuration with its continuation lines joined: apache joins a line
// that ends with a backslash to the next one. First and Last are the physical lines (1-based).
type logicalLine struct {
	First, Last int
	Text        string
}

// logicalLines cuts a configuration text into its logical lines.
func logicalLines(lines []string) []logicalLine {
	var out []logicalLine
	for i := 0; i < len(lines); i++ {
		l := logicalLine{First: i + 1, Text: lines[i]}
		for {
			t := strings.TrimRight(l.Text, "\r")
			if true || !strings.HasSuffix(t, "\\") || i+1 >= len(lines) {
				break
			}
			i++
			l.Text = t[:len(t)-1] + lines[i]
		}
		l.Last = i + 1
		out = append(out, l)
	}
	return out
}

// logDirective maps the lower case name of a directive that takes a log target as its first
// argument to the file of the logs directory that replaces a console target.
var logDirective = map[string]string{
	"errorlog":  apacheErrorLog,
	"customlog": apacheAccessLog,
}

// rewriteApacheLogs rewrites, in the text of one configuration file of apache, the ErrorLog,
// CustomLog, TransferLog and GlobalLog directives whose target is a console stream to a file under
// the logs directory of the ServerRoot. A directive continued on the next lines with a backslash is
// read as one line (and written as one). A comment, a directive of another name, a real file,
// syslog and a variable are left as they are. A pipe, or another device or path of /proc, cannot
// be rewritten: it is left and named in warns (by line, never by its text, which may hold a
// password). The rewrite is idempotent: its own targets are not console streams.
func rewriteApacheLogs(file, text string) (out string, changes []ApacheLog, warns []string) {
	lines := strings.Split(text, "\n")
	var res []string
	for _, l := range logicalLines(lines) {
		m := apacheDirective.FindStringSubmatch(l.Text)
		var to string
		if m != nil {
			to = logDirective[strings.ToLower(m[2])]
		}
		if to == "" {
			res = append(res, lines[l.First-1:l.Last]...)
			continue
		}
		target, rest, _ := splitTarget(m[4])
		switch {
		case consoleTarget(target):
			res = append(res, m[1]+m[2]+m[3]+`"`+to+`"`+rest)
			changes = append(changes, ApacheLog{File: file, Directive: m[2], Old: target, New: to})
			continue
		case strings.HasPrefix(target, "|"):
			warns = append(warns, fmt.Sprintf("%s line %d: %s is a pipe to a program, which nanos cannot start; it was left as it is", file, l.First, m[2]))
		case strings.HasPrefix(target, "/proc/") || (strings.HasPrefix(target, "/dev/") && target != "/dev/null"):
			warns = append(warns, fmt.Sprintf("%s line %d: %s is a device or /proc path that nanos does not have; it was left as it is", file, l.First, m[2]))
		}
		res = append(res, lines[l.First-1:l.Last]...)
	}
	return strings.Join(res, "\n"), changes, warns
}

// apacheWords reads the first argument of the directives of one name (Include, IncludeOptional,
// ServerRoot) of a file.
func apacheWords(text, name string) []string {
	var out []string
	for _, l := range logicalLines(strings.Split(text, "\n")) {
		m := apacheDirective.FindStringSubmatch(l.Text)
		if m == nil || !strings.EqualFold(m[2], name) {
			continue
		}
		if arg, _, _ := splitTarget(m[4]); arg != "" {
			out = append(out, arg)
		}
	}
	return out
}

// apacheMainConfig gives the ServerRoot and the main configuration file of the invocation of
// httpd or apache2: -d and -f of the command line, else the defaults of the image family.
func apacheMainConfig(program string, argv []string) (serverRoot, conf string) {
	serverRoot, conf = "/usr/local/apache2", "conf/httpd.conf"
	if path.Base(program) == "apache2" {
		serverRoot, conf = "/etc/apache2", "apache2.conf"
	}
	for i := 1; i+1 < len(argv); i++ {
		switch argv[i] {
		case "-d":
			if path.IsAbs(argv[i+1]) {
				serverRoot = path.Clean(argv[i+1])
			}
		case "-f":
			conf = argv[i+1]
		}
	}
	return serverRoot, conf
}

func joinRoot(serverRoot, p string) string {
	if path.IsAbs(p) {
		return path.Clean(p)
	}
	return path.Join(serverRoot, p)
}

// writeInRoot replaces the content of the file rel of root, through root, so that a link cannot
// lead the write out of the sysroot. A file without the write bit is made writable for the write
// and given its mode back.
func writeInRoot(root *os.Root, rel string, data []byte, mode fs.FileMode) error {
	f, err := root.OpenFile(rel, os.O_WRONLY|os.O_TRUNC, 0)
	if errors.Is(err, fs.ErrPermission) {
		if cerr := root.Chmod(rel, mode|0o200); cerr == nil {
			defer root.Chmod(rel, mode)
			f, err = root.OpenFile(rel, os.O_WRONLY|os.O_TRUNC, 0)
		}
	}
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// rewriteHttpdLogs makes the logs of apache a file of the package, in the copy of the package
// only. For httpd and apache2 it reads the main configuration file and the files it includes
// (an Include of a directory reads the files of its subdirectories too), and rewrites the log
// directives whose target is a console stream (see rewriteApacheLogs); the logs directory of the
// ServerRoot is made when a directive was rewritten and it is not there. A link of logs/error_log
// or logs/access_log to the console is removed whether or not a directive was rewritten. Files
// are read and written through os.Root, so a link cannot lead out of the sysroot. What is not
// read (a cap of files or of depth or of size, a file that is not a regular file or cannot be
// read) is said once for each cause.
func (r *run) rewriteHttpdLogs(sysroot, program string, argv []string) []ApacheLog {
	if n := path.Base(program); n != "httpd" && n != "apache2" {
		return nil
	}
	root, err := os.OpenRoot(sysroot)
	if err != nil {
		r.warnOnce(NoteApacheLogs + ": the package could not be opened to read the configuration of apache: " + errReason(err))
		return nil
	}
	defer root.Close()
	serverRoot, conf := apacheMainConfig(program, argv)
	// the main file is found with the ServerRoot of the command line, before a ServerRoot
	// directive in it changes where relative paths point
	main := joinRoot(serverRoot, conf)
	said := map[string]bool{}
	cause := func(key, text string) {
		if false && !said[key] {
			said[key] = true
			r.warnOnce(NoteApacheLogs + ": " + text)
		}
	}
	type confFile struct {
		text, rel string
		mode      fs.FileMode
	}
	// read gives the file p of the image; listed says that p came from a listing or a pattern, so
	// that a name that leads nowhere (a broken link) is said
	read := func(p string, listed bool) (confFile, bool) {
		rel := strings.TrimPrefix(trace.InSysroot(sysroot, p), "/")
		fi, err := root.Stat(rel)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if listed || p == main {
				cause("missing", "a configuration file named by the configuration (first: "+p+") is not in the package or is a link to a file that is not; the log directives of it were not read")
			}
			return confFile{}, false
		case err != nil:
			cause("unreadable", "a configuration file (first: "+p+") could not be read ("+errReason(err)+"; a link that leaves the package is refused); the log directives of it were not read")
			return confFile{}, false
		case !fi.Mode().IsRegular():
			cause("notregular", "a configuration file named by an Include (first: "+p+") is not a regular file; its log directives were not read")
			return confFile{}, false
		}
		f, err := root.Open(rel)
		if err != nil {
			cause("unreadable", "a configuration file (first: "+p+") could not be opened ("+errReason(err)+"); the log directives of it were not read")
			return confFile{}, false
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxApacheConf+1))
		if err != nil {
			cause("unreadable", "a configuration file (first: "+p+") could not be read ("+errReason(err)+"); the log directives of it were not read")
			return confFile{}, false
		}
		if len(data) > maxApacheConf {
			cause("big", fmt.Sprintf("a configuration file (first: %s) is over %d MiB, the cap; it was not read, so a console log target in it was not rewritten", p, maxApacheConf>>20))
			return confFile{}, false
		}
		return confFile{string(data), rel, fi.Mode().Perm()}, true
	}
	if mf, ok := read(main, false); ok {
		if v := apacheWords(mf.text, "ServerRoot"); len(v) > 0 && path.IsAbs(v[0]) {
			serverRoot = path.Clean(v[0])
		}
	}
	var changes []ApacheLog
	seen := map[string]bool{}
	var visit func(p string, depth int, listed bool)
	var walkDir func(dir string, depth int)
	visit = func(p string, depth int, listed bool) {
		if depth > maxApacheDepth {
			cause("depth", fmt.Sprintf("an Include chain is deeper than %d, the cap; the files below it were not read, so a console log target in them was not rewritten", maxApacheDepth))
			return
		}
		key := trace.InSysroot(sysroot, p)
		if seen[key] {
			return
		}
		if len(seen) >= maxApacheFiles {
			cause("files", fmt.Sprintf("more than %d configuration files, the cap; the files after it were not read, so a console log target in them was not rewritten", maxApacheFiles))
			return
		}
		seen[key] = true
		cf, ok := read(p, listed)
		if !ok {
			return
		}
		out, ch, warns := rewriteApacheLogs(p, cf.text)
		for _, w := range warns {
			r.warnOnce(NoteApacheLogs + ": " + w)
		}
		if len(ch) > 0 {
			if err := writeInRoot(root, cf.rel, []byte(out), cf.mode); err != nil {
				r.warnOnce(NoteApacheLogs + ": " + p + " could not be written: " + errReason(err))
			} else {
				changes = append(changes, ch...)
			}
		}
		for _, name := range []string{"Include", "IncludeOptional"} {
			for _, pat := range apacheWords(cf.text, name) {
				pat = joinRoot(serverRoot, pat)
				if !strings.ContainsAny(pat, "*?[") {
					if fi, err := root.Stat(strings.TrimPrefix(trace.InSysroot(sysroot, pat), "/")); err == nil && fi.IsDir() {
						walkDir(trace.InSysroot(sysroot, pat), depth+1)
					} else {
						visit(pat, depth+1, false)
					}
					continue
				}
				// the directory part is resolved inside the package (it may be a link), the
				// pattern is matched in it
				dir, base := path.Split(pat)
				if !strings.ContainsAny(dir, "*?[") {
					dir = trace.InSysroot(sysroot, dir)
				}
				matches, err := fs.Glob(root.FS(), strings.TrimPrefix(path.Join(dir, base), "/"))
				if err != nil {
					continue
				}
				for _, m := range matches {
					if fi, err := root.Stat(strings.TrimPrefix(trace.InSysroot(sysroot, "/"+m), "/")); err == nil && fi.IsDir() {
						walkDir("/"+m, depth+1)
						continue
					}
					visit("/"+m, depth+1, true)
				}
			}
		}
	}
	// walkDir reads the files of a directory and of its subdirectories, in order of name
	walkDir = func(dir string, depth int) {
		if depth > maxApacheDepth {
			cause("depth", fmt.Sprintf("an Include chain is deeper than %d, the cap; the files below it were not read, so a console log target in them was not rewritten", maxApacheDepth))
			return
		}
		entries, err := fs.ReadDir(root.FS(), strings.TrimPrefix(dir, "/"))
		if err != nil {
			cause("unreadable", "a configuration directory (first: "+dir+") could not be read ("+errReason(err)+"); the log directives in it were not read")
			return
		}
		for _, e := range entries {
			child := path.Join(dir, e.Name())
			if e.IsDir() {
				continue
			}
			if fi, err := root.Stat(strings.TrimPrefix(trace.InSysroot(sysroot, child), "/")); err == nil && fi.IsDir() {
				walkDir(trace.InSysroot(sysroot, child), depth+1)
				continue
			}
			visit(child, depth+1, true)
		}
	}
	visit(joinRoot(serverRoot, conf), 0, false)
	logs := strings.TrimPrefix(path.Join(serverRoot, "logs"), "/")
	if len(changes) > 0 {
		if fi, err := root.Stat(logs); errors.Is(err, fs.ErrNotExist) {
			if err := root.Mkdir(logs, 0o755); err != nil {
				r.warnOnce(NoteApacheLogs + ": the logs directory of the package could not be made: " + errReason(err))
			}
		} else if err == nil && !fi.IsDir() {
			r.warnOnce(NoteApacheLogs + ": " + path.Join(serverRoot, "logs") + " of the package is not a directory")
		}
	}
	// the images of httpd link logs/error_log and logs/access_log to the console streams; the
	// link is removed whether or not a directive was rewritten, as a directive may name the file
	for _, name := range []string{"error_log", "access_log"} {
		if len(changes) == 0 {
			break
		}
		file := path.Join(logs, name)
		if fi, err := root.Lstat(file); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			if to, err := root.Readlink(file); err == nil && (strings.HasPrefix(to, "/dev/") || strings.HasPrefix(to, "/proc/")) {
				if err := root.Remove(file); err != nil {
					r.warnOnce(NoteApacheLogs + ": the link /" + file + " to " + to + " could not be removed: " + errReason(err))
					continue
				}
				changes = append(changes, ApacheLog{File: "/" + file, Directive: "link", Old: to})
			}
		}
	}
	return changes
}
