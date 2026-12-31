// Package gunicorn is the card of gunicorn. gunicorn forks its workers: with the worker class of
// uvicorn the same application runs under uvicorn in one process, and with another one there is no
// command. The card reads the command line and the configuration file (conf.go), and before the
// command is replaced it checks the environment and the working directory of the observation
// (docs/spec.md).
package gunicorn

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
	"github.com/AngeloRubens/dock2nano/internal/spec/pyserver"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// ID is the name of the card.
const ID = "gunicorn"

// Row is the key of the row of the catalog that the card reads.
const Row = "single_process.gunicorn"

// Card is the card of gunicorn.
func Card() spec.Card {
	return card(pyserver.TableLookup)
}

func card(lookup pyserver.Lookup) spec.Card {
	match := pyserver.Match(ID, "gunicorn", Row)
	return spec.Card{
		ID:      ID,
		Family:  spec.Server,
		Rows:    []string{Row},
		Applies: spec.Matcher{Func: match},
		Impl:    planner{match: match, lookup: lookup},
	}
}

type planner struct {
	match  func(spec.Subject) (spec.Match, bool)
	lookup pyserver.Lookup
}

// PlanStart is the plan that replaces the observed command line of gunicorn by the one of Advise,
// read with the configuration file of the copy of the image, when the row of the card is in the
// table. A command that the environment or the working directory would make different from what
// gunicorn does is not given.
func (p planner) PlanStart(s spec.Subject) (spec.StartPlan, bool) {
	m, ok := p.match(s)
	if !ok {
		return spec.StartPlan{}, false
	}
	res := s.Obs
	adv, ok := Advise(res.Program, res.Argv, res.WorkingDir, sysrootReader(res.Sysroot))
	if !ok {
		return spec.StartPlan{}, false
	}
	mode, ok := pyserver.Row(m, p.lookup)
	if !ok {
		return spec.StartPlan{}, false
	}
	assumed := checkEnvironment(&adv, res.Env, res.WorkingDir)
	plan := pyserver.Plan(adv, m, mode)
	plan.Assumed = assumed
	return plan, true
}

// Suggest is the plan that the report tells for a program started as program with argv: from the
// command line only, with no file of the image and no environment. It is false for any other
// program.
func Suggest(program string, argv []string) (spec.StartPlan, bool) {
	adv, ok := Advise(program, argv, "", nil)
	if !ok {
		return spec.StartPlan{}, false
	}
	return pyserver.Suggestion(adv, Row), true
}

// Advise says how to run gunicorn in one process, with the working directory of the program and a
// reader for the files of the image: gunicorn reads its settings (bind, worker_class, wsgi_app) from
// the configuration file it was given with -c, or gunicorn.conf.py of the working directory.
func Advise(program string, argv []string, cwd string, read trace.FileReader) (pyserver.Advice, bool) {
	server, _, args, ok := pyserver.Invocation(program, argv)
	if !ok || server != ID {
		return pyserver.Advice{}, false
	}
	return gunicornAdvice(args, cwd, read)
}

// checkEnvironment withholds the command of adv when the environment env or the working directory
// cwd of the program make it different from what gunicorn does, sets in it the port of PORT when no
// bind was given, and returns what the report says about a bind that was assumed. An advice with no
// command is left as it is.
func checkEnvironment(adv *pyserver.Advice, env []string, cwd string) string {
	assumed := ""
	if len(adv.Command) == 0 || adv.Withheld {
		return assumed
	}
	withhold := func(why string) {
		adv.Command = nil
		adv.Withheld = true
		adv.Unknown = why
	}
	if hasEnvValue(env, "GUNICORN_CMD_ARGS") {
		// gunicorn reads options from this variable as if they were on its command line
		// (--certfile, -e, ...) and uvicorn does not: they are not carried, and the value is not told
		withhold("the environment variable GUNICORN_CMD_ARGS (its options are not carried)")
	} else if name := uvicornEnvName(env); name != "" {
		// uvicorn reads UVICORN_* (UVICORN_SSL_CERTFILE, UVICORN_ROOT_PATH, ...) and gunicorn does not
		withhold("the environment variable " + name + " (the replacement reads it, gunicorn does not)")
	} else if dir := adv.Chdir; dir != "" && !sameDir(dir, cwd) {
		// gunicorn changes the working directory to DIR; uvicorn --app-dir only adds DIR to
		// sys.path, so the relative paths of the application would be read from another directory
		withhold("--chdir or chdir " + dir + " (gunicorn changes the working directory to it, observed " + cwd + "; uvicorn --app-dir does not)")
	} else if adv.Assumed != "" {
		// no bind was given: gunicorn binds 0.0.0.0:$PORT when PORT is in the environment (even
		// empty, and then it fails: "is not a valid port number"), else its default 127.0.0.1:8000
		if port, set := lastEnv(env, "PORT"); set {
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
	if _, set := nonEmptyEnv(env, "WEB_CONCURRENCY"); set && !adv.Withheld {
		adv.Reason += "; WEB_CONCURRENCY in the environment sets the number of workers of gunicorn, and the command runs one worker (--workers 1)"
	}
	return assumed
}

var bindPort = regexp.MustCompile(`^[0-9]{1,5}$`)

// gunicornFlags are the options of gunicorn that take no value; gunicornValues take the next
// argument. Any other option stops the reading: the application could be taken for a value.
var gunicornFlags = map[string]bool{
	"--preload": true, "--reload": true, "-D": true, "--daemon": true, "--capture-output": true,
	"--check-config": true, "--print-config": true, "-R": true, "--enable-stdio-inheritance": true,
	"--reuse-port": true, "--no-sendfile": true, "--sendfile": true,
}

// gunicornWithhold are the options of gunicorn with a value that change what runs (the environment,
// the user and group, the proxies that are trusted): a command that left them out would not be the
// one of the service, so the command is withheld, as for the same settings of a configuration file.
var gunicornWithhold = map[string]bool{
	"-e": true, "--env": true, "-u": true, "--user": true, "-g": true, "--group": true,
	"--forwarded-allow-ips": true,
}

var gunicornValues = map[string]bool{
	"-b": true, "--bind": true, "-w": true, "--workers": true, "-k": true, "--worker-class": true,
	"-c": true, "--config": true, "-t": true, "--timeout": true, "--threads": true, "-n": true,
	"--name": true, "--log-level": true, "--access-logfile": true, "--error-logfile": true,
	"--chdir": true, "-u": true, "--user": true, "-g": true, "--group": true, "-p": true,
	"--pid": true, "--worker-connections": true, "--max-requests": true,
	"--max-requests-jitter": true, "--keep-alive": true, "--graceful-timeout": true, "-e": true,
	"--env": true, "--forwarded-allow-ips": true, "--worker-tmp-dir": true, "--backlog": true,
	"--access-logformat": true, "--log-file": true,
}

// uvicornWorkers are the worker classes of gunicorn that run uvicorn.
var uvicornWorkers = map[string]bool{
	"uvicorn.workers.UvicornWorker":    true,
	"uvicorn.workers.UvicornH11Worker": true,
	"uvicorn_worker.UvicornWorker":     true,
	"uvicorn_worker.UvicornH11Worker":  true,
}

func gunicornAdvice(args []string, cwd string, read trace.FileReader) (pyserver.Advice, bool) {
	var class, app, bind, chdir, confArg, unknown string
	parsed := true
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, hasValue := a, "", false
		if strings.HasPrefix(a, "--") {
			name, value, hasValue = strings.Cut(a, "=")
		} else if len(a) > 2 && a[0] == '-' && gunicornValues[a[:2]] {
			// -kuvicorn.workers.UvicornWorker; argparse also reads -b=VALUE as -b VALUE
			name, value, hasValue = a[:2], strings.TrimPrefix(a[2:], "="), true
		}
		switch {
		case gunicornWithhold[name]:
			parsed = false
			unknown = name
		case gunicornValues[name]:
			if !hasValue {
				if i+1 >= len(args) {
					parsed = false
					unknown = name
					break
				}
				i++
				value = args[i]
			}
			switch name {
			case "-k", "--worker-class":
				class = value
			case "-b", "--bind":
				if bind != "" {
					parsed = false
					unknown = name + " given more than once (only one address is carried)"
				} else {
					bind = value
				}
			case "--chdir":
				chdir = value
			case "-c", "--config":
				confArg = value
			}
		case gunicornFlags[name] && !hasValue:
		case strings.HasPrefix(a, "-"):
			parsed = false
			unknown = pyserver.OptionName(a)
		case app == "":
			app = a
		}
		if !parsed {
			break
		}
	}
	generic := pyserver.Advice{
		Server: "gunicorn",
		Reason: "gunicorn forks its workers, so it always starts more than one process; a server that runs in one process (waitress, uvicorn, hypercorn) has to be chosen by you",
	}
	conf, confNote := "", ""
	// -c python:MODULE is a module and -c file:PATH is a path (gunicorn load_config_from_module_name_or_filename)
	if strings.HasPrefix(confArg, "python:") && parsed {
		parsed = false
		unknown = "-c python: (a configuration module is not read)"
	}
	confArg = strings.TrimPrefix(confArg, "file:")
	if read != nil && parsed {
		conf = confArg
		if conf == "" {
			// gunicorn loads gunicorn.conf.py of the working directory, "/" when none is known
			conf = "gunicorn.conf.py"
			if cwd == "" {
				cwd = "/"
			}
		}
		if conf != "" && !strings.Contains(conf, ":") && !strings.Contains(conf, "$") {
			if !path.IsAbs(conf) {
				conf = path.Join(cwd, conf)
			}
			if data, ok := read(conf); ok {
				settings, unknownSettings := ReadGunicornConf(string(data))
				if len(unknownSettings) > 0 && parsed {
					// a setting the code does not know may change what the server is (certfile:
					// HTTPS, raw_env, pythonpath, hooks): as on the command line, nothing is carried
					parsed = false
					unknown = unknownSettings[0] + " of the configuration file " + conf
				}
				if class == "" {
					class = settings["worker_class"]
				}
				if app == "" {
					app = settings["wsgi_app"]
				}
				if bind == "" {
					bind = settings["bind"]
				}
				if chdir == "" {
					chdir = settings["chdir"]
				}
			} else {
				switch {
				case confArg != "":
					confNote = "the configuration file " + conf + " could not be read from the copy of the image (it is missing, not a plain file, or larger than 1 MiB), so its settings are not known"
					parsed, unknown = false, "the configuration file "+conf+" (not read)"
				case data != nil:
					// the default file exists and gunicorn loads it
					confNote = "the configuration file " + conf + " exists and could not be read from the copy of the image (not a plain file, or larger than 1 MiB), so its settings are not known"
					parsed, unknown = false, "the configuration file "+conf+" (not read)"
				}
				conf = ""
			}
		} else {
			if confArg != "" {
				// a path with a : or a $ is not looked for
				parsed, unknown = false, "the configuration file "+confArg+" (not read)"
			}
			conf = ""
		}
	}
	if confNote != "" {
		generic.Reason += "; " + confNote
	}
	if !uvicornWorkers[class] {
		return generic, true
	}
	if !parsed {
		generic.Withheld = true
		generic.Unknown = unknown
		return generic, true
	}
	if !pyserver.IsAppSpec(app) {
		// a factory or a missing application: nothing is invented
		return generic, true
	}
	host, port, assumed := "0.0.0.0", "8000", false
	if bind != "" {
		h, p, ok := splitBind(bind)
		if !ok {
			// a unix socket, a file descriptor or a form that is not host:port is not TCP 0.0.0.0:8000
			generic.Withheld = true
			generic.Unknown = "the bind of gunicorn (" + bindKind(bind) + ")"
			return generic, true
		}
		host, port = h, p
	} else {
		assumed = true
	}
	command := []string{"uvicorn", app, "--host", host, "--port", port}
	if chdir != "" {
		command = append(command, "--app-dir", chdir)
	}
	// --workers 1 is explicit: WEB_CONCURRENCY or UVICORN_WORKERS would start workers again
	command = append(command, "--workers", "1")
	adv := pyserver.Advice{
		Server:  "gunicorn",
		Command: command,
		Chdir:   chdir,
		Reason:  "gunicorn forks its workers; with the worker class of uvicorn the same application runs under uvicorn in one process (only the bind, the application and --chdir, carried as --app-dir, are read from the command line: the other options of gunicorn are not carried); UVICORN_RELOAD in the environment is not covered by --workers 1, and uvicorn has no --no-reload",
	}
	if assumed {
		adv.Assumed = "host and port"
	}
	if confNote != "" {
		adv.Reason += "; " + confNote
	}
	if conf != "" {
		adv.Reason += "; the configuration file " + conf + " was read for bind, worker_class, wsgi_app and chdir, and only for values written as text in it: workers and the other settings are not carried"
	}
	return adv, true
}

// bindKind says what kind of bind a text that is not host:port is, without the text.
func bindKind(b string) string {
	switch {
	case strings.HasPrefix(b, "unix:"):
		return "a unix socket"
	case strings.HasPrefix(b, "fd://"):
		return "a file descriptor"
	case strings.Contains(b, "/"):
		return "a path"
	}
	return "a form that is not host:port"
}

// splitBind reads the value of --bind of gunicorn as a host and a port: HOST:PORT, :PORT, HOST
// (port 8000) and [IPV6]:PORT. A socket, a file descriptor or anything else gives false.
func splitBind(b string) (host, port string, ok bool) {
	if strings.Contains(b, "/") {
		return "", "", false
	}
	port = "8000"
	switch {
	case strings.HasPrefix(b, "["):
		h, rest, found := strings.Cut(b[1:], "]")
		if !found || h == "" {
			return "", "", false
		}
		host = h
		if rest != "" {
			p, found := strings.CutPrefix(rest, ":")
			if !found {
				return "", "", false
			}
			port = p
		}
	case strings.Count(b, ":") == 1:
		h, p, _ := strings.Cut(b, ":")
		host, port = h, p
		if host == "" {
			host = "0.0.0.0"
		}
	case strings.Contains(b, ":"):
		return "", "", false
	default:
		host = b
	}
	if host == "" || !bindPort.MatchString(port) {
		return "", "", false
	}
	if n, _ := strconv.Atoi(port); n < 1 || n > 65535 {
		return "", "", false
	}
	return host, port, true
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
