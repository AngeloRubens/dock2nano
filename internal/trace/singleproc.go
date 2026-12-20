package trace

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Some servers start more than one process by default, and have an option, or a sibling program,
// that keeps one. SingleProcess knows three of them (the reloader of the development server of
// django, uvicorn with workers or the reloader, gunicorn) and says what to run instead. It reads
// the command line only: what it gives is a guess for the user to review, never applied by itself.

// SingleProcessAdvice is what is known about running a multi-process program in one process.
type SingleProcessAdvice struct {
	// Server is "django", "uvicorn", "gunicorn" or "apache".
	Server string

	// Requires is the name of a program the service must start the observed program through for
	// Command to apply ("apache2-foreground"), or "".
	Requires string

	// Caveat says what was measured and what was not, for a suggestion that was run on few images.
	Caveat string

	// Command is the command that runs the program in one process, as words. It is empty when no
	// command could be built from the command line.
	Command []string

	// Reason says why the program starts more than one process, and what was changed.
	Reason string

	// Assumed says which values of the command were not found in the command line and were
	// assumed ("host and port"), or is "" when none was.
	Assumed string

	// Chdir is the directory gunicorn changes to (--chdir or the setting chdir), carried as
	// --app-dir, or "".
	Chdir string

	// Withheld is true when a command could have been built but a word of the command line is not
	// one the suggestion carries (an option that may hold a secret or is not known): nothing of the
	// command line is repeated then.
	Withheld bool

	// Unknown names the first option (its name, never its value) or setting that made the command
	// withheld, or is "" when it is not one that can be named.
	Unknown string
}

// WithheldText is what the report says when Withheld is true.
const WithheldText = "no command is suggested: an option of the command line may hold a secret or is not known"

// WithheldWith is WithheldText that names the option or setting that is not known (the name only,
// never a value, which may be a secret).
func WithheldWith(unknown string) string {
	if unknown == "" {
		return WithheldText
	}
	return WithheldText + " (not known: " + unknown + ")"
}

// WithheldEnv is what the report says when the environment variable name (never its value) is read
// by the program as an option that the row does not know.
func WithheldEnv(name string) string {
	return "no command is suggested: the environment variable " + name + " is read by the program as an option that the row does not know"
}

// WithheldSubcommand is what the report says when the command line has a subcommand other than the
// one the row was measured for (cause comes from the row and never holds a word of the command line).
func WithheldSubcommand(cause string) string {
	return "no command is suggested: " + cause + "; the row rewrites one subcommand only"
}

// optionName is the name of an option word without its value: --name=value gives --name, and
// -pVALUE gives -p... . A word that is not an option gives "an argument that is not an option".
func optionName(a string) string {
	switch {
	case strings.HasPrefix(a, "--"):
		n, _, _ := strings.Cut(a, "=")
		return n
	case strings.HasPrefix(a, "-") && len(a) > 2:
		// -kVALUE: the value may be a secret
		return a[:2] + "..."
	case strings.HasPrefix(a, "-") && len(a) > 1:
		return a
	}
	return "an argument that is not an option"
}

var (
	pythonName = regexp.MustCompile(`^python(\d+(\.\d+)*)?$`)
	appSpec    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*:[A-Za-z_][A-Za-z0-9_]*$`)
	bindPort   = regexp.MustCompile(`^[0-9]{1,5}$`)
)

// serverInvocation reads a command line that starts one of the servers: the server, the words that
// start it (the interpreter, its options, the script) and the arguments of the server.
func serverInvocation(program string, argv []string) (server string, prefix, args []string, ok bool) {
	if len(argv) == 0 {
		return "", nil, nil, false
	}
	known := func(name string) string {
		switch name {
		case "uvicorn", "gunicorn":
			return name
		case "django-admin":
			return "django"
		}
		return ""
	}
	if s := known(path.Base(argv[0])); s != "" {
		return s, argv[:1], argv[1:], true
	}
	if !pythonName.MatchString(path.Base(argv[0])) && !pythonName.MatchString(path.Base(program)) {
		return "", nil, nil, false
	}
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "-m":
			if i+1 >= len(argv) {
				return "", nil, nil, false
			}
			mod := argv[i+1]
			if mod == "django" {
				return "django", argv[:i+2], argv[i+2:], true
			}
			if s := known(mod); s != "" && s != "django" {
				return s, argv[:i+2], argv[i+2:], true
			}
			return "", nil, nil, false
		case a == "-c" || a == "-" || a == "--":
			return "", nil, nil, false
		case a == "-W" || a == "-X":
			// the value is the next word
			i++
		case strings.HasPrefix(a, "-"):
		default:
			b := path.Base(a)
			if b == "manage.py" {
				return "django", argv[:i+1], argv[i+1:], true
			}
			if s := known(b); s == "uvicorn" || s == "gunicorn" {
				return s, argv[:i+1], argv[i+1:], true
			}
			return "", nil, nil, false
		}
	}
	return "", nil, nil, false
}

// SingleProcess tells, for a program started as program with argv, how to run it in one process
// when it is one of the servers that start more than one: the development server of django
// (manage.py runserver without --noreload), uvicorn with --workers above 1 or --reload, and
// gunicorn. ok is false for any other program, and for these when they already run as one process.
// For gunicorn with the worker class of uvicorn the command runs uvicorn; with another worker class
// there is no command: gunicorn forks its workers, and the server has to be chosen by the user.
func SingleProcess(program string, argv []string) (SingleProcessAdvice, bool) {
	return SingleProcessIn(program, argv, "", nil)
}

// FileReader reads a file of the observed image by its path in the image (absolute); ok is false
// when there is none. A nil FileReader reads nothing. A file that exists and could not be read (too
// large, a link out of the copy, an error) is told from a missing one by data: ok is false and
// data is not nil.
type FileReader func(path string) (data []byte, ok bool)

// SingleProcessIn is SingleProcess with the working directory of the program and a reader for the
// files of the image: gunicorn reads its settings (bind, worker_class, wsgi_app) from the
// configuration file it was given with -c, or gunicorn.conf.py of the working directory.
func SingleProcessIn(program string, argv []string, cwd string, read FileReader) (SingleProcessAdvice, bool) {
	if adv, ok := apacheAdvice(program, argv); ok {
		return adv, true
	}
	server, prefix, args, ok := serverInvocation(program, argv)
	if !ok {
		return SingleProcessAdvice{}, false
	}
	switch server {
	case "django":
		return djangoAdvice(prefix, args)
	case "uvicorn":
		return uvicornAdvice(prefix, args)
	}
	return gunicornAdvice(args, cwd, read)
}

// apacheEnv is the environment that apache2-foreground of the Debian images sets, from
// /etc/apache2/envvars, before it runs apache2 -DFOREGROUND. It is a fixed list: nothing of the
// command line or of the environment of the user is copied into it.
var apacheEnv = []string{
	"APACHE_RUN_USER=www-data", "APACHE_RUN_GROUP=www-data",
	"APACHE_PID_FILE=/var/run/apache2/apache2.pid", "APACHE_RUN_DIR=/var/run/apache2",
	"APACHE_LOCK_DIR=/var/lock/apache2", "APACHE_LOG_DIR=/var/log/apache2",
}

// ApacheCaveat says how far the suggestion for apache2 was measured.
const ApacheCaveat = "measured on one image only, php:7.2-apache, which answered 200 on nanos with this command; an image with an entrypoint of its own that checks the command (nextcloud) was tried once with the same command, apache started and exited again and again, and the cause is not known"

// HttpdCaveat says how far the suggestion for httpd was measured.
const HttpdCaveat = "measured on one image only, httpd:2.4-alpine replaced by httpd:2.4 (glibc) by the libc twin: run 48319330608 with the command httpd -DONE_PROCESS and run 48347603892 with httpd -DONE_PROCESS -DFOREGROUND (the one suggested here) answered 200 in 3 of 3 trials each, and run 48316697525 without the argument never answered in 3 of 3; the log directives of the image (/proc/self/fd/2) are rewritten in the package by this tool, see the item apache logs; other httpd images were not measured"

// apacheAdvice reads the command line of apache2 or httpd as apache2-foreground / httpd-foreground
// start it (-DFOREGROUND). apache starts several processes (fork, prefork); -DONE_PROCESS keeps
// one. For apache2 of the Debian images the command is the one measured, with the environment that
// apache2-foreground sets; for httpd the command is httpd -DONE_PROCESS -DFOREGROUND, the one that was measured. The arguments are never repeated: only
// their number is told.
func apacheAdvice(program string, argv []string) (SingleProcessAdvice, bool) {
	if len(argv) == 0 {
		return SingleProcessAdvice{}, false
	}
	// the program itself, not only argv[0]: busybox runs "httpd" as an applet, with no -DONE_PROCESS
	name := path.Base(argv[0])
	if (name != "apache2" && name != "httpd") || path.Base(program) != name {
		return SingleProcessAdvice{}, false
	}
	args := argv[1:]
	for _, a := range args {
		if a == "-X" || a == "-DONE_PROCESS" {
			return SingleProcessAdvice{}, false
		}
	}
	adv := SingleProcessAdvice{Server: "apache"}
	if name == "httpd" {
		adv.Reason = "httpd starts several processes (fork, prefork); the option -DONE_PROCESS keeps one"
		if len(args) != 1 || args[0] != "-DFOREGROUND" {
			count := "without arguments"
			if len(args) == 1 {
				count = "with 1 argument"
			} else if len(args) > 1 {
				count = fmt.Sprintf("with %d arguments", len(args))
			}
			adv.Reason += "; httpd was started " + count + " that are not the ones of httpd-foreground"
			adv.Withheld = true
			adv.Unknown = "arguments other than -DFOREGROUND"
			return adv, true
		}
		adv.Requires = "httpd-foreground"
		adv.Caveat = HttpdCaveat
		adv.Command = []string{"httpd", "-DONE_PROCESS", "-DFOREGROUND"}
		return adv, true
	}
	adv.Reason = "apache2 starts several processes (fork, prefork); -DONE_PROCESS keeps one, and apache2-foreground sets an environment (from /etc/apache2/envvars) that the command has to write out"
	if len(args) != 1 || args[0] != "-DFOREGROUND" {
		count := "without arguments"
		if len(args) == 1 {
			count = "with 1 argument"
		} else if len(args) > 1 {
			count = fmt.Sprintf("with %d arguments", len(args))
		}
		adv.Reason += "; apache2 was started " + count + " that are not the ones of apache2-foreground"
		adv.Withheld = true
		adv.Unknown = "arguments other than -DFOREGROUND"
		return adv, true
	}
	adv.Requires = "apache2-foreground"
	adv.Caveat = ApacheCaveat
	adv.Assumed = "environment values (user, group and directories)"
	adv.Command = append(append([]string{"env"}, apacheEnv...), "apache2", "-DONE_PROCESS", "-DFOREGROUND")
	return adv, true
}

func withPrefix(prefix []string, rest ...string) []string {
	out := append([]string{}, prefix...)
	return append(out, rest...)
}

// djangoFlags are the options of runserver that the suggestion carries (they take no value).
var djangoFlags = map[string]bool{
	"--insecure": true, "--nothreading": true, "--ipv6": true, "-6": true, "--nostatic": true,
	"--skip-checks": true, "--noreload": true,
}

// djangoAddrport is the optional argument of runserver: [ADDR:]PORT, with an IPv6 address in
// brackets or a name.
var djangoAddrport = regexp.MustCompile(`^[A-Za-z0-9._:\[\]-]+$`)

func djangoAdvice(prefix, args []string) (SingleProcessAdvice, bool) {
	if len(args) == 0 || args[0] != "runserver" {
		return SingleProcessAdvice{}, false
	}
	for _, a := range args {
		if a == "--noreload" {
			return SingleProcessAdvice{}, false
		}
		if a == "--" {
			return SingleProcessAdvice{}, false
		}
	}
	adv := SingleProcessAdvice{
		Server: "django",
		Reason: "the development server of django starts a second process that reloads the code; --noreload keeps one",
	}
	addrport := false
	for _, a := range args[1:] {
		switch {
		case djangoFlags[a]:
		case !strings.HasPrefix(a, "-") && !addrport && djangoAddrport.MatchString(a):
			addrport = true
		default:
			adv.Withheld = true
			adv.Unknown = optionName(a)
			return adv, true
		}
	}
	adv.Command = withPrefix(prefix, append(append([]string{}, args...), "--noreload")...)
	return adv, true
}

// uvicornFlags are the options of uvicorn that the suggestion carries and that take no value;
// uvicornValues take one (the next word, or after =). Any other option makes the command withheld:
// it may hold a secret (a key password, a header) or not be known.
var uvicornFlags = map[string]bool{
	"--factory": true, "--proxy-headers": true, "--no-proxy-headers": true, "--no-access-log": true,
	"--access-log": true, "--no-server-header": true, "--no-date-header": true,
}

var uvicornValues = map[string]bool{
	"--host": true, "--port": true, "--uds": true, "--fd": true, "--app-dir": true,
	"--root-path": true, "--forwarded-allow-ips": true, "--log-level": true, "--loop": true,
	"--http": true, "--ws": true, "--lifespan": true, "--interface": true,
}

// uvicornNumbers are harmless options that take a number (the next word, or after =); the value is
// checked, and any other text withholds the command.
var uvicornNumbers = map[string]bool{
	"--timeout-keep-alive": true, "--limit-concurrency": true, "--backlog": true,
	"--limit-max-requests": true, "--timeout-graceful-shutdown": true,
	"--h11-max-incomplete-event-size": true,
}

var digits = regexp.MustCompile(`^[0-9]{1,18}$`)

// uvicornReloadValues are the options of the reloader; they are left out together with --reload.
// UVICORN_RELOAD and UVICORN_WORKERS of the environment are not looked at here.
var uvicornReloadValues = map[string]bool{
	"--reload-dir": true, "--reload-include": true, "--reload-exclude": true, "--reload-delay": true,
}

func uvicornAdvice(prefix, args []string) (SingleProcessAdvice, bool) {
	var kept []string
	changed, hasApp := false, false
	unknown := ""
	mark := func(a string) {
		if unknown == "" {
			unknown = optionName(a)
		}
	}
	workersAt, lastWorkers := -1, 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, value, hasValue := a, "", false
		if strings.HasPrefix(a, "--") {
			name, value, hasValue = strings.Cut(a, "=")
		}
		switch {
		case name == "--reload" && !hasValue:
			changed = true
		case uvicornReloadValues[name]:
			if !hasValue {
				i++
			}
		case name == "--workers":
			if !hasValue {
				if i+1 >= len(args) {
					return SingleProcessAdvice{}, false
				}
				i++
				value = args[i]
			}
			n, err := strconv.Atoi(value)
			if err != nil {
				return SingleProcessAdvice{}, false
			}
			// click keeps the last value of an option given more than once
			lastWorkers = n
			if workersAt < 0 {
				workersAt = len(kept)
			}
		case uvicornFlags[name] && !hasValue:
			kept = append(kept, a)
		case uvicornNumbers[name]:
			word := a
			if !hasValue {
				if i+1 >= len(args) {
					mark(a)
					break
				}
				i++
				value = args[i]
				word = args[i]
			}
			if !digits.MatchString(value) {
				mark(a)
				break
			}
			if hasValue {
				kept = append(kept, word)
			} else {
				kept = append(kept, a, word)
			}
		case uvicornValues[name]:
			if hasValue {
				kept = append(kept, a)
				break
			}
			if i+1 >= len(args) {
				mark(a)
				break
			}
			i++
			kept = append(kept, a, args[i])
		case !strings.HasPrefix(a, "-") && !hasApp && appSpec.MatchString(a):
			hasApp = true
			kept = append(kept, a)
		default:
			mark(a)
		}
	}
	if lastWorkers > 1 {
		changed = true
	}
	if !changed {
		return SingleProcessAdvice{}, false
	}
	adv := SingleProcessAdvice{
		Server: "uvicorn",
		Reason: "uvicorn starts one process per worker, and a reloader process with --reload; --workers (above 1) and --reload are left out, and --workers 1 is written because WEB_CONCURRENCY or UVICORN_WORKERS in the environment would start workers again; UVICORN_RELOAD in the environment is not covered by --workers 1, and uvicorn has no --no-reload",
	}
	if unknown != "" {
		adv.Withheld = true
		adv.Unknown = unknown
		return adv, true
	}
	// --workers 1 stands in place of the first --workers given, else at the end
	at := len(kept)
	if workersAt >= 0 {
		at = workersAt
	}
	kept = append(kept[:at:at], append([]string{"--workers", "1"}, kept[at:]...)...)
	adv.Command = withPrefix(prefix, kept...)
	return adv, true
}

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

func gunicornAdvice(args []string, cwd string, read FileReader) (SingleProcessAdvice, bool) {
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
			unknown = optionName(a)
		case app == "":
			app = a
		}
		if !parsed {
			break
		}
	}
	generic := SingleProcessAdvice{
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
	if !appSpec.MatchString(app) {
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
	adv := SingleProcessAdvice{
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

var gunicornConfCoding = regexp.MustCompile(`^[ \t\f]*#.*?coding[:=][ \t]*([-\w.]+)`)

// gunicornConfStdlib are the modules a configuration file may import: importing a module runs its
// code, which can set names of the file, so any other module is named and withholds.
var gunicornConfStdlib = map[string]bool{
	"os": true, "sys": true, "multiprocessing": true, "math": true, "platform": true,
	"socket": true, "logging": true, "json": true, "re": true, "pathlib": true, "time": true,
}

// gunicornConfCalled are the names a value calls (the first part of each of gunicornConfCallees).
var gunicornConfCalled = map[string]bool{}

func init() {
	for c := range gunicornConfCallees {
		gunicornConfCalled[strings.SplitN(c, ".", 2)[0]] = true
	}
}

var gunicornConfRead = map[string]bool{"bind": true, "worker_class": true, "wsgi_app": true, "chdir": true}
var gunicornConfString = regexp.MustCompile(`^(?:"([^"\\]*)"|'([^'\\]*)')$`)
var gunicornConfList = regexp.MustCompile(`^\[[ \t]*(?:"([^"\\]*)"|'([^'\\]*)')[ \t]*(?:,.*)?\]$`)
var gunicornConfListOne = regexp.MustCompile(`^\[[ \t]*(?:"[^"\\]*"|'[^'\\]*')[ \t]*,?[ \t]*\]$`)
var gunicornConfAssign = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)[ \t]*=([^=].*)?$`)
var gunicornConfWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*`)
var gunicornConfImport = regexp.MustCompile(`^import[ \t]+(.+)$`)
var gunicornConfFrom = regexp.MustCompile(`^from[ \t]+(\.*[A-Za-z_][A-Za-z0-9_.]*|\.+)[ \t]+import[ \t]+(.+)$`)
var gunicornConfModule = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*(?:[ \t]+as[ \t]+([A-Za-z_][A-Za-z0-9_]*))?$`)
var gunicornConfName = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)(?:[ \t]+as[ \t]+([A-Za-z_][A-Za-z0-9_]*))?$`)

// gunicornConfSettings are all the settings gunicorn knows: a name bound at the top level of the
// configuration file that is one of them and is neither read nor harmless changes what the server
// is (certfile, raw_env, user, ...).
var gunicornConfSettings = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`config bind backlog workers worker_class threads worker_connections
		max_requests max_requests_jitter timeout graceful_timeout keepalive limit_request_line
		limit_request_fields limit_request_field_size reload reload_engine reload_extra_files spew
		check_config print_config preload_app sendfile reuse_port chdir daemon raw_env pidfile
		worker_tmp_dir user group umask initgroups tmp_upload_dir secure_scheme_headers
		forwarded_allow_ips accesslog disable_redirect_access_to_syslog access_log_format errorlog
		loglevel capture_output logger_class logconfig logconfig_dict logconfig_json syslog_addr
		syslog syslog_prefix syslog_facility enable_stdio_inheritance statsd_host dogstatsd_tags
		statsd_prefix proc_name default_proc_name pythonpath paste on_starting on_reload when_ready
		pre_fork post_fork post_worker_init worker_int worker_abort pre_exec pre_request
		post_request child_exit worker_exit nworkers_changed on_exit ssl_version certfile keyfile
		cert_reqs ca_certs suppress_ragged_eof do_handshake_on_connect ciphers
		raw_paste_global_conf strip_header_spaces permit_unconventional_http_method
		permit_unconventional_http_version casefold_http_method header_map wsgi_app proxy_protocol
		proxy_allow_ips forwarder_headers`) {
		gunicornConfSettings[n] = true
	}
}

// gunicornConfCallees are the only functions a value may call: they bind no name.
var gunicornConfCallees = map[string]bool{
	"multiprocessing.cpu_count": true, "os.cpu_count": true, "os.getenv": true,
	"os.environ.get": true, "getenv": true, "environ.get": true, "int": true, "float": true,
	"str": true, "max": true, "min": true, "abs": true, "round": true, "len": true,
}

// gunicornConfStringEnd gives the index after the string literal that starts at s[i] (a quote),
// or -1 when it is not closed.
func gunicornConfStringEnd(s string, i int) int {
	q := string(s[i])
	if strings.HasPrefix(s[i:], strings.Repeat(q, 3)) {
		q = strings.Repeat(q, 3)
	}
	for j := i + len(q); j < len(s); {
		switch {
		case s[j] == '\\' && j+1 < len(s):
			j += 2
		case strings.HasPrefix(s[j:], q):
			return j + len(q)
		default:
			j++
		}
	}
	return -1
}

func gunicornConfIdent(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// gunicornConfSafeValue tells whether the text of a value is an expression that binds no name:
// literals, names, arithmetic and comparisons, subscripts, and calls of gunicornConfCallees only.
// An = that is not part of ==, <=, >= or !=, a :, a lambda, an exec and the like are not. Python
// binds a name inside an expression with := and with a chained assignment, and the value of a
// setting that is not looked at can set certfile.
func gunicornConfSafeValue(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	chain, prev := "", byte(0) // prev: the last token: 'i' a name, '.', ')' (also ]), 'o' other
	for i := 0; i < len(v); {
		c := v[i]
		switch {
		case c == ' ' || c == '\t':
			i++
		case c == '"' || c == '\'':
			e := gunicornConfStringEnd(v, i)
			if e < 0 {
				return false
			}
			i, prev = e, 'o'
		case c >= '0' && c <= '9':
			for i < len(v) && (gunicornConfIdent(v[i]) || v[i] == '.') {
				i++
			}
			prev = 'o'
		case gunicornConfIdent(c):
			j := i
			for j < len(v) && gunicornConfIdent(v[j]) {
				j++
			}
			word := v[i:j]
			if j < len(v) && (v[j] == '"' || v[j] == '\'') {
				return false // a prefixed string (an f-string can bind a name)
			}
			switch word {
			case "lambda", "exec", "eval", "yield", "await", "import", "global", "nonlocal":
				return false
			}
			if prev == '.' {
				chain += "." + word
			} else {
				chain = word
			}
			i, prev = j, 'i'
		case c == '(':
			if prev == 'i' && !gunicornConfCallees[chain] || prev == ')' {
				return false
			}
			i, prev = i+1, 'o'
		case c == '=' || c == '<' || c == '>' || c == '!':
			if i+1 < len(v) && v[i+1] == '=' {
				i += 2
			} else if c == '=' || c == '!' {
				return false
			} else {
				i++
			}
			prev = 'o'
		case c == '.':
			i, prev = i+1, '.'
		case c == ')' || c == ']':
			i, prev = i+1, ')'
		case strings.IndexByte("[,+-*/%&|^~", c) >= 0:
			i, prev = i+1, 'o'
		default:
			return false
		}
	}
	return true
}

// gunicornConfLiteralString says whether the logical line is one string literal and nothing else.
func gunicornConfLiteralString(line string) bool {
	line = strings.TrimSpace(line)
	if line != "" && strings.IndexByte("rRuU", line[0]) >= 0 {
		line = line[1:]
	}
	if line == "" || line[0] != '"' && line[0] != '\'' {
		return false
	}
	return gunicornConfStringEnd(line, 0) == len(line)
}

// gunicornConfHarmless are the settings of a gunicorn configuration file that are known and not
// carried because they do not change what the server is (how many workers, timeouts, logs): the
// command that is built says that only the bind, the application, the worker class and chdir are
// carried. Every other setting withholds the command.
var gunicornConfHarmless = map[string]bool{
	"workers": true, "threads": true, "timeout": true, "graceful_timeout": true, "keepalive": true,
	"loglevel": true, "accesslog": true, "errorlog": true, "access_log_format": true,
	"capture_output": true, "worker_connections": true, "max_requests": true,
	"max_requests_jitter": true, "backlog": true, "proc_name": true, "preload_app": true,
	"worker_tmp_dir": true, "pidfile": true,
}

// ParseGunicornConf reads the settings bind, worker_class, wsgi_app and chdir of a gunicorn
// configuration file (Python) when they are written at the top level as a text, and for bind also
// as a list of texts (the first is taken). Any other form (a variable, a call, an environment
// lookup) is not read, and the setting is absent from the result. The last assignment counts.
func ParseGunicornConf(src string) map[string]string {
	out, _ := ReadGunicornConf(src)
	return out
}

// ReadGunicornConf is ParseGunicornConf that also names the top-level statements it does not know:
// an assignment of a setting that is not one of the read ones or of gunicornConfHarmless
// (certfile, raw_env, pythonpath, forwarded_allow_ips, ...; given as "the setting NAME"), and any
// statement that is not an import, a comment or an assignment (a def, an if, a call). The file is
// read as Python reads it as far as the forms that matter go: a string (with its quotes, also
// triple-quoted) and a bracket keep a statement going over lines, a comment ends at the end of the
// line, a backslash at the end of a line joins it with the next, and a ; outside a string anywhere
// in the file is reported (a second statement could set anything), import lines included.
// Indented lines belong to the statement before them. The names are given once, in the order of the
// file.
func ReadGunicornConf(src string) (settings map[string]string, unknown []string) {
	out := map[string]string{}
	marks := 0
	mark := func(name string) {
		marks++
		if !slices.Contains(unknown, name) {
			unknown = append(unknown, name)
		}
	}
	// bindName is a name that an import binds at the top level: a setting that is not read and
	// not harmless changes what the server is, a read one is no longer the text that was seen, and
	// a name that a value calls (int, os, getenv, ...) is trusted by its name, so binding it to
	// anything else (from builtins import exec as int) lets a value run any statement. genuine is
	// set when the name is bound to what it names (import os, from os import environ).
	bindName := func(n string, genuine bool) {
		switch {
		case gunicornConfRead[n]:
			delete(out, n)
			mark("the setting " + n + " bound by an import")
		case gunicornConfSettings[n] && !gunicornConfHarmless[n]:
			mark("the setting " + n)
		case gunicornConfCalled[n] && !genuine:
			mark("the name " + n + " (a function the file calls) bound by an import")
		}
	}
	// the text is read as Python reads it: a carriage return alone ends a line as \n does, and
	// a NUL byte or an encoding other than utf-8 (PEP 263: utf-7 can spell a newline in ASCII) is
	// a file that is not read here
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	if strings.IndexByte(src, 0) >= 0 {
		mark("a NUL byte in the file")
	}
	head := strings.SplitN(src, "\n", 3)
	for _, l := range head[:min(2, len(head))] {
		if m := gunicornConfCoding.FindStringSubmatch(l); m != nil {
			switch strings.ToLower(m[1]) {
			case "utf-8", "utf8", "ascii":
			default:
				mark("a coding declaration (" + m[1] + ") that is not utf-8")
			}
		}
	}
	var logical []string
	var cur strings.Builder
	depth, quote := 0, ""
	for i := 0; i < len(src); {
		c := src[i]
		if quote != "" {
			cur.WriteByte(c)
			switch {
			case c == '\\' && i+1 < len(src):
				cur.WriteByte(src[i+1])
				i += 2
			case strings.HasPrefix(src[i:], quote):
				cur.WriteString(quote[1:])
				i += len(quote)
				quote = ""
			case c == '\n' && len(quote) == 1:
				// a string that is not closed on its line: Python stops reading there
				quote = ""
				i++
			default:
				i++
			}
			continue
		}
		switch {
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '"' || c == '\'':
			quote = string(c)
			if strings.HasPrefix(src[i:], strings.Repeat(string(c), 3)) {
				quote = strings.Repeat(string(c), 3)
			}
			cur.WriteString(quote)
			i += len(quote)
		case c == '\\' && strings.HasPrefix(src[i+1:], "\n"):
			cur.WriteByte(' ')
			i += 2
		case c == '\\' && strings.HasPrefix(src[i+1:], "\r\n"):
			cur.WriteByte(' ')
			i += 3
		case c == '\n':
			if depth == 0 {
				logical = append(logical, cur.String())
				cur.Reset()
			} else {
				cur.WriteByte(' ')
			}
			i++
		default:
			switch c {
			case ';':
				mark("a statement with ; (a second statement on a line)")
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				if depth > 0 {
					depth--
				}
			}
			cur.WriteByte(c)
			i++
		}
	}
	logical = append(logical, cur.String())
	// a ; outside a string is already named, and the command is withheld for it: the value of a
	// line that has one is not named a second time
	semicolon := len(unknown) > 0
	// an indented line is the body of the statement before it only when that one was named (an if,
	// a def, ...): Python rejects an indented line after any other statement, so naming it costs
	// nothing. The indentation is what follows the last form feed of the white space at the start
	// of the line, as the tokenizer of Python counts it.
	startMarks := marks
	for _, line := range logical {
		line = strings.TrimRight(line, " \t\r\f")
		white := line[:len(line)-len(strings.TrimLeft(line, " \t\f"))]
		if len(white) == len(line) {
			continue
		}
		if strings.ContainsAny(white[strings.LastIndexByte(white, '\f')+1:], " \t") {
			if marks == startMarks {
				mark("an indented line that follows no statement that was named")
			}
			continue
		}
		line = line[len(white):]
		startMarks = marks
		switch {
		case gunicornConfLiteralString(line):
			// a docstring: one string that is the whole statement sets nothing
			continue
		}
		if m := gunicornConfImport.FindStringSubmatch(line); m != nil {
			for _, part := range strings.Split(m[1], ",") {
				part = strings.TrimSpace(part)
				mm := gunicornConfModule.FindStringSubmatch(part)
				if mm == nil {
					mark("the statement import")
					continue
				}
				module, _, _ := strings.Cut(part, " ")
				module = strings.TrimSpace(module)
				if !gunicornConfStdlib[strings.SplitN(module, ".", 2)[0]] {
					mark("the import of the module " + module)
					continue
				}
				root := strings.SplitN(module, ".", 2)[0]
				if mm[1] != "" {
					bindName(mm[1], false)
				} else {
					bindName(root, true)
				}
			}
			continue
		}
		if m := gunicornConfFrom.FindStringSubmatch(line); m != nil {
			module := m[1]
			if !gunicornConfStdlib[strings.SplitN(module, ".", 2)[0]] {
				mark("the import of the module " + module)
				continue
			}
			names := strings.TrimSpace(m[2])
			if names == "*" {
				mark("the statement from " + module + " import *")
				continue
			}
			if strings.HasPrefix(names, "(") && strings.HasSuffix(names, ")") {
				names = strings.TrimSpace(names[1 : len(names)-1])
			}
			names = strings.TrimSuffix(strings.TrimSpace(names), ",")
			for _, part := range strings.Split(names, ",") {
				nm := gunicornConfName.FindStringSubmatch(strings.TrimSpace(part))
				if nm == nil {
					mark("the statement from " + module + " import")
					continue
				}
				if nm[2] != "" {
					bindName(nm[2], false)
				} else {
					bindName(nm[1], module == "os" && (nm[1] == "environ" || nm[1] == "getenv"))
				}
			}
			continue
		}
		a := gunicornConfAssign.FindStringSubmatch(line)
		if a == nil {
			if w := gunicornConfWord.FindString(line); w != "" {
				mark("the statement " + w)
			} else {
				mark("a statement that is not an assignment")
			}
			continue
		}
		name, value := a[1], strings.TrimSpace(a[2])
		switch {
		case gunicornConfRead[name]:
			if !gunicornConfSafeValue(value) {
				if !semicolon {
					mark("the value of the setting " + name)
				}
				delete(out, name)
			} else if v := gunicornConfString.FindStringSubmatch(value); v != nil {
				out[name] = v[1] + v[2]
			} else if l := gunicornConfList.FindStringSubmatch(value); l != nil && name == "bind" {
				out[name] = l[1] + l[2]
				if !gunicornConfListOne.MatchString(value) {
					mark("the value of the setting bind (several addresses: only the first is carried)")
				}
			} else {
				// a value that binds nothing and is not a text (a sum of texts, an environment lookup,
				// a tuple): gunicorn reads it, and the code does not
				delete(out, name)
				if !semicolon {
					mark("the value of the setting " + name + " is not a text")
				}
			}
		case gunicornConfHarmless[name]:
			if !gunicornConfSafeValue(value) && !semicolon {
				mark("the value of the setting " + name)
			}
		default:
			mark("the setting " + name)
		}
	}
	return out, unknown
}

// splitBind reads the value of --bind of gunicorn as a host and a port: HOST:PORT, :PORT, HOST
// (port 8000) and [IPV6]:PORT. A socket, a file descriptor or anything else gives false.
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

// safeWord is a word of a command that needs no quote.
var safeWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// QuoteWords writes words as the text of a command line that reads back as the same words, both in
// a shell and in the compose file, and that sits inside single quotes: a word with no special
// character is written as it is, any other is put in double quotes. It gives false for a word that
// cannot be written so (one with a quote, a backslash, a $, a backtick, a control character or any rune that is not printable):
// no command is made of it.
func QuoteWords(words []string) (string, bool) {
	out := make([]string, len(words))
	for i, w := range words {
		switch {
		case safeWord.MatchString(w):
			out[i] = w
		case strings.IndexFunc(w, func(r rune) bool {
			return !unicode.IsPrint(r) || r == '\'' || r == '"' || r == '\\' || r == '$' || r == '`'
		}) >= 0:
			return "", false
		default:
			out[i] = `"` + w + `"`
		}
	}
	return strings.Join(out, " "), true
}
