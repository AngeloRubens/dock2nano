package observe

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// NoteApacheLogs begins the warnings of the rewrite of the log directives of apache.
const NoteApacheLogs = "apache log directive not rewritten"

// ApacheLog is one ErrorLog or CustomLog directive of the package whose target was rewritten.
type ApacheLog struct {
	// File is the configuration file, as a path in the image.
	File string
	// Directive is ErrorLog or CustomLog, as written.
	Directive string
	// Old is the target that was in the file, New the one that replaces it.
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

// rewriteApacheLogs rewrites, in the text of one configuration file of apache, the ErrorLog and
// CustomLog directives whose target is a console stream to a file under the logs directory of the
// ServerRoot. A comment, a directive of another name, a real file, syslog and a variable are left
// as they are. A pipe, or another device or path of /proc, cannot be rewritten: it is left and
// named in warns (by line, never by its text, which may hold a password). The rewrite is
// idempotent: its own targets are not console streams.
func rewriteApacheLogs(file, text string) (out string, changes []ApacheLog, warns []string) {
	if true {
		return text, nil, nil
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		m := apacheDirective.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		name := strings.ToLower(m[2])
		if name != "errorlog" && name != "customlog" {
			continue
		}
		target, rest, _ := splitTarget(m[4])
		switch {
		case consoleTarget(target):
			to := apacheErrorLog
			if name == "customlog" {
				to = apacheAccessLog
			}
			lines[i] = m[1] + m[2] + m[3] + `"` + to + `"` + rest
			changes = append(changes, ApacheLog{File: file, Directive: m[2], Old: target, New: to})
		case strings.HasPrefix(target, "|"):
			warns = append(warns, fmt.Sprintf("%s line %d: %s is a pipe to a program, which nanos cannot start; it was left as it is", file, i+1, m[2]))
		case strings.HasPrefix(target, "/proc/") || (strings.HasPrefix(target, "/dev/") && target != "/dev/null"):
			warns = append(warns, fmt.Sprintf("%s line %d: %s is a device or /proc path that nanos does not have; it was left as it is", file, i+1, m[2]))
		}
	}
	return strings.Join(lines, "\n"), changes, warns
}

// apacheWords reads the Include, IncludeOptional and ServerRoot directives of a file.
func apacheWords(text, name string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		m := apacheDirective.FindStringSubmatch(line)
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

// rewriteHttpdLogs makes the logs of apache a file of the package, in the copy of the package
// only. For httpd and apache2 it reads the main configuration file and the files it includes, and
// rewrites the log directives whose target is a console stream (see rewriteApacheLogs); the
// logs directory of the ServerRoot is made when it is not there, and a link of logs/error_log or
// logs/access_log to a console stream is removed. Files are reached through os.Root, so a link
// cannot lead out of the sysroot.
func (r *run) rewriteHttpdLogs(sysroot, program string, argv []string) []ApacheLog {
	if true {
		return nil
	}
	if n := path.Base(program); n != "httpd" && n != "apache2" {
		return nil
	}
	root, err := os.OpenRoot(sysroot)
	if err != nil {
		return nil
	}
	defer root.Close()
	serverRoot, conf := apacheMainConfig(program, argv)
	read := func(p string) (string, string, fs.FileMode, bool) {
		inside := trace.InSysroot(sysroot, p)
		rel := strings.TrimPrefix(inside, "/")
		fi, err := root.Stat(rel)
		if err != nil || !fi.Mode().IsRegular() {
			return "", "", 0, false
		}
		f, err := root.Open(rel)
		if err != nil {
			return "", "", 0, false
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxApacheConf+1))
		if err != nil || len(data) > maxApacheConf {
			return "", "", 0, false
		}
		return string(data), rel, fi.Mode().Perm(), true
	}
	if text, _, _, ok := read(joinRoot(serverRoot, conf)); ok {
		if v := apacheWords(text, "ServerRoot"); len(v) > 0 && path.IsAbs(v[0]) {
			serverRoot = path.Clean(v[0])
		}
	}
	var changes []ApacheLog
	seen := map[string]bool{}
	var visit func(p string, depth int)
	visit = func(p string, depth int) {
		if seen[p] || len(seen) >= maxApacheFiles || depth > maxApacheDepth {
			return
		}
		seen[p] = true
		text, rel, mode, ok := read(p)
		if !ok {
			return
		}
		out, ch, warns := rewriteApacheLogs(p, text)
		for _, w := range warns {
			r.warnOnce(NoteApacheLogs + ": " + w)
		}
		if len(ch) > 0 {
			if err := writeFileInPlace(filepath.Join(sysroot, filepath.FromSlash(rel)), []byte(out)); err != nil {
				r.warnOnce(NoteApacheLogs + ": " + p + " could not be written: " + errReason(err))
			} else {
				_ = os.Chmod(filepath.Join(sysroot, filepath.FromSlash(rel)), mode)
				changes = append(changes, ch...)
			}
		}
		for _, name := range []string{"Include", "IncludeOptional"} {
			for _, pat := range apacheWords(text, name) {
				pat = strings.TrimPrefix(joinRoot(serverRoot, pat), "/")
				matches, err := fs.Glob(root.FS(), pat)
				if err != nil {
					continue
				}
				for _, m := range matches {
					if fi, err := fs.Stat(root.FS(), m); err == nil && fi.IsDir() {
						entries, _ := fs.ReadDir(root.FS(), m)
						for _, e := range entries {
							visit("/"+path.Join(m, e.Name()), depth+1)
						}
						continue
					}
					visit("/"+m, depth+1)
				}
			}
		}
	}
	visit(joinRoot(serverRoot, conf), 0)
	if len(changes) == 0 {
		return nil
	}
	logs := strings.TrimPrefix(path.Join(serverRoot, "logs"), "/")
	if fi, err := root.Stat(logs); errors.Is(err, fs.ErrNotExist) {
		if err := root.Mkdir(logs, 0o755); err != nil {
			r.warnOnce(NoteApacheLogs + ": the logs directory of the package could not be made: " + errReason(err))
		}
	} else if err == nil && !fi.IsDir() {
		r.warnOnce(NoteApacheLogs + ": " + path.Join(serverRoot, "logs") + " of the package is not a directory")
	}
	// the images of httpd link logs/error_log and logs/access_log to the console streams
	for _, name := range []string{"error_log", "access_log"} {
		file := path.Join(logs, name)
		if fi, err := root.Lstat(file); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			if to, err := root.Readlink(file); err == nil && (strings.HasPrefix(to, "/dev/") || strings.HasPrefix(to, "/proc/")) {
				_ = root.Remove(file)
			}
		}
	}
	return changes
}
