package cmd

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unicode"

	"github.com/AngeloRubens/dock2nano/internal/diagnose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/gen"
	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/output"
	"github.com/AngeloRubens/dock2nano/internal/plan"
	"github.com/AngeloRubens/dock2nano/internal/textclean"
)

// Version is the version printed by the version command. A release build
// replaces it with -ldflags "-X <module>/cmd.Version=...".
var Version = "dev"

// defaultSeconds is how long each service is observed unless --seconds says
// otherwise.
const defaultSeconds = 30

// composeNames are the compose files looked for in the current directory when -f
// is not given, in the order of docker compose (compose-go DefaultFileNames).
var composeNames = []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"}

// defaultOutDir is where compose.yaml and the scripts go without -o, relative to the current
// directory: a folder of their own, so that docker compose keeps reading the file of the user.
const defaultOutDir = "nanos"

// usageText is the help text; {tool} stands for ToolName.
const usageText = `Usage:
  {tool} convert [flags]
  {tool} diagnose --console FILE [flags]
  {tool} version

convert reads a docker-compose.yml (or one Dockerfile), builds the images,
observes each service while it runs and writes one nanos package per service
and a compose.yaml for "ops compose". What it writes is what was observed:
review it. What could not be converted is printed, never dropped in silence.

Flags of convert:
  -f FILE            the compose file; default: the first of compose.yaml,
                     compose.yml, docker-compose.yml, docker-compose.yaml in the
                     current directory only, in the order of docker compose;
                     a compose file of ops found there is skipped
  --dockerfile FILE  convert one Dockerfile as a single service instead of a
                     compose file (cannot be used with -f)
  --context DIR      build context with --dockerfile; default: the directory
                     of the Dockerfile
  --name NAME        service and project name with --dockerfile; default: the
                     name of the context directory
  -o DIR             directory where compose.yaml and the scripts go, relative to the current
                     directory; default: nanos (created if it is missing). Not the project
                     directory, so that docker compose keeps reading your compose file.
                     The input file is never overwritten, even with --force
  --ops-home DIR     like the OPS_HOME variable of ops: the folder that holds .ops;
                     default: $OPS_HOME, then the home folder of the user
  --seconds N        how long each service is observed; default: 30
  --build-arg NAME=VALUE
                     a build argument for the Dockerfile of --dockerfile (can be repeated);
                     with a compose file the build arguments are given in it (build.args)
  --pull             pull the images that are missing on this machine
  --force            replace package folders, a compose.yaml of ops and the scripts of an earlier
                     run (a compose.yaml that is not of ops, and a create-volumes.sh or post-up
                     script that the tool did not write, are never replaced)
  --strict           exit with status 2 if the report has an unsupported item
  --volumes          keep the data of named volumes of the compose file in ops volumes: writes
                     Mounts in package.manifest and create-volumes.sh next to compose.yaml, which
                     you run before "ops compose up". A volume starts from the data written while
                     the image was observed. Only for a volume of one service, on the directory
                     the program was seen writing; the report says each one that is not kept
  --short-names      writes dns_search: [service] in compose.yaml, so that a service is reached by
                     the package name (db; the compose name only when it equals it) and not only
                     as db.service. Read only by an ops that includes nanovms/ops#1815 (ops master
                     since 2177c54), which already uses that search line by default; a released ops
                     (up to 0.1.47, read from its source, not run) ignores it, so write <pkg>.service there
  --exercise [SVC=]REQ  ask the program for something once it is up, so that the files it opens
                     only to answer are carried: /health is asked of the first port the image
                     exposes, http://container:9000/ping names the port (can be repeated); with
                     SVC= only that service is asked
  --exercise-host [SVC=]HOST  send HOST as the Host header of the requests of --exercise, in place
                     of the address of the container: for a framework that answers 400 to a host it
                     does not allow (Django ALLOWED_HOSTS) before it loads the code that serves a
                     valid request. At most one per service; one without SVC= is for the services
                     that have none of their own. The front page request keeps the address of
                     the container as Host. --exercise-cmd is not touched
  --exercise-cmd [SVC=]CMD  run a command here once the program is up, for one that does not speak
                     HTTP; it sees DOCK2NANO_HOST and DOCK2NANO_PORT
  --with SERVICE     start this service for the observation of the others, as if each of them
                     had it in depends_on (can be repeated): for a program that needs a database
                     the compose file does not say it needs; the service is also listed before
                     them in compose.yaml
  --command SVC=CMD  replace the command of this service before the observation, so that the
                     observation and the generated package run CMD (read as a command given as a
                     string in the file; $VAR in it is taken from the environment of the tool at
                     conversion time, and $$ escapes it); the file is not changed. For a program
                     that forks (gunicorn workers) and is run in a single process instead. An
                     entrypoint of the service, from the file or from the image, stays and
                     receives CMD as arguments. For a service whose package is taken whole from the
                     hub the package does not run CMD: the report says so. The report names the
                     program and the number of arguments of the old and the new command, not the
                     arguments (can be repeated, once for each service)
  --no-with          do not start any service for the observation of another: neither those of
                     depends_on nor those of --with. Without it, the services a service lists in
                     depends_on run during its observation (the report names them). A service that
                     lists no depends_on and stops with an error is observed once more with
                     others running, starting at most 5 containers for it (each candidate counted
                     with what it needs); if it then does not stop, the report suggests the
                     depends_on to add (nothing is changed in the output). With --no-with a stop
                     with an error of a service whose depends_on were not started does not read
                     the hub
  --no-jdk-libs      carry only the .so files of the JDK that the observation opened. Without
                     this flag, when the program is the java of a JDK (<home>/bin/java), every
                     .so file of the layouts handled is carried: <home>/lib and <home>/lib/server
                     (JDK 9 and later), <home>/lib/<arch> and <home>/lib/<arch>/server (JRE 8),
                     <home>/jre/lib/<arch> and <home>/jre/lib/<arch>/server (JDK 8). None of the
                     JDK 8 layouts was measured on a run. A code path
                     that the observation did not run can load another one (libextnet.so, which
                     Netty loads on nanos and not on docker); the report says how many files
  --no-libc-swap     keep an Alpine image as it is. Without this flag an image whose tag is
                     Alpine-based (redis:7-alpine, python:3.12-alpine, nginx:alpine) is observed
                     and packaged as the glibc image of the same tag without the Alpine part (redis:7, python:3.12,
                     nginx:latest), found by a docker manifest check among the same tag without
                     the Alpine part and the same tag with -bookworm, -slim and -bookworm-slim;
                     the report says each swap. It applies to the image: of a service and to
                     the FROM lines of a Dockerfile, built from a copy (the file is not changed).
                     A stage whose RUN uses apk or another Alpine-only command is kept, and so
                     is a stage that has no twin; both are said. The image alpine has no twin
  --no-jvm-swap      keep a Java image on Alpine (musl) as it is. Without this flag a Java image
                     (JAVA_HOME or JAVA_VERSION in its environment, or an entrypoint or command that
                     runs java) that is still Alpine after the libc twin rule, because it has no twin,
                     is replaced by a derived image built on the glibc eclipse-temurin:<major>-jre (-jdk
                     when the image has javac): the files of the application, the user, the
                     environment, WORKDIR, EXPOSE, ENTRYPOINT and CMD of the original are put on it.
                     The report says the base, the paths copied, the environment kept or left out,
                     the user, the difference of JVM and every copied file linked to musl. It is an
                     approximation to be reviewed. --no-libc-swap turns this off as well
  --carry-copied     also put in the package what the COPY and ADD of the Dockerfile put in the
                     built image (the stage that is built and the stages it is built FROM), even
                     when the observation did not use it. A directory of the system (/, /usr,
                     /etc, /usr/local/bin ...) is not carried whole, only the files the sources
                     name; links that lead outside, /proc, /sys, /dev and mounts are left out;
                     at most 10000 files and 512 MiB for a service. The report lists what was
                     added and what was not. Files made by RUN are not covered unless they are
                     under such a destination
  --service NAME     convert only this service (can be repeated)
  --no-hub           never read the hub of ops packages (https://repo.ops.city). Without this
                     flag the hub is read only for a program that did not start as one process
                     (the container stopped with an error, or the program started child
                     processes). From the package of the same program that is the closest in
                     version only its environment variables are taken. The directives that make
                     the program run as one process come from a table of this tool and are set
                     in the copy of your configuration in the package. The files stay the ones
                     of your image, and the report names the package, its digest and how its
                     version differs from yours. --no-hub turns the table off too

Environment:
  DOCK2NANO_KEEP_TRACE=DIR  keep the raw strace output of each observation in DIR, one file
                     SERVICE.strace per service. The directory must exist. The files hold the
                     command lines, file paths and link targets the program used, not the values
                     of environment variables or the contents of files. A service observed more
                     than once keeps only the last trace, which may be the trace of a failed
                     second observation.

Exit status of convert: 0 on success, 1 on an error, 2 with --strict and an
unsupported item in the report.

diagnose reads the console of an instance, as "ops instance logs NAME" prints it
(a text file; the output of "ops compose up" has only lines of ops) and recognises the failures that are known: for each one it prints
the line of the console, what it means and what to do. It never runs ops. With
--repair it copies the files that the program could not find from the image into
the package; run ops again afterwards.

Flags of diagnose:
  --console FILE     the console text; - reads the standard input (required)
  --package DIR      a package folder made by convert (it holds sysroot/); with --repair
  --image IMAGE      the image the files are copied from; with --repair
  --repair           copy the missing files (a shared library, a file a JVM opened,
                     a library of the JDK) from --image into the sysroot of --package;
                     paths under /proc, /sys, /dev and paths with .. are refused

Exit status of diagnose: 0 when no known failure was found or every finding was repaired
(a file that was in the package already is not a repair); 1 when something remains (a finding
that cannot be repaired, a repair that did not work, or a repairable finding without --repair)
or when the console cannot be read; 2 for a usage error.
`

// Docker is what the conversion needs from Docker. *docker.Client implements it.
type Docker interface {
	Build(ctx context.Context, o docker.BuildOptions) error
	Pull(ctx context.Context, image string) error
	HasImage(ctx context.Context, image string) (bool, error)
	ManifestExists(ctx context.Context, image string) (bool, error)
	Inspect(ctx context.Context, image string) (*docker.ImageConfig, error)
	NetworkCreate(ctx context.Context, name string, labels ...string) error
	NetworkRemove(ctx context.Context, name string) error
}

// Stopper is a container that was started for the observation of another
// service. Stop removes it; it does not depend on the context of the run.
type Stopper interface {
	Stop(ctx context.Context) error
}

var _ Docker = (*docker.Client)(nil)

// App is the command line with everything it touches passed in, so that tests
// can replace it.
type App struct {
	// Docker builds, pulls and inspects images.
	Docker Docker
	// Files reads the files of an image without running it, for the JVM swap.
	// Nil turns the swap off.
	Files ImageFiles
	// Observe runs an image and reports what it did.
	Observe func(ctx context.Context, o observe.Options) (*observe.Result, error)
	// Start runs the image of a service that another one needs while it is
	// observed, and returns when it is ready.
	Start func(ctx context.Context, o observe.StartOptions) (Stopper, error)
	// Generate turns the project and the observations into a plan.
	Generate func(in gen.Input) (*plan.Plan, error)
	// Write puts the plan on disk.
	Write func(p *plan.Plan, o output.Options) ([]string, error)
	// Stdout receives the report and the next steps.
	Stdout io.Writer
	// Stderr receives the progress and the errors.
	Stderr io.Writer
	// LookupEnv reads a variable of the environment.
	LookupEnv func(string) (string, bool)
	// Getwd returns the current directory.
	Getwd func() (string, error)
	// Stat tells whether a path exists.
	Stat func(string) (fs.FileInfo, error)
	// SameFile tells whether the compose file to write is the input file; the default compares
	// the files on disk. It goes with Write: a writer that writes nothing overwrites nothing.
	SameFile func(input, output string) bool
	// ReadFile reads a file, for env_file.
	ReadFile func(string) ([]byte, error)
	// composeEnv finds a variable for the values of the compose file of this
	// run (the environment, then the .env beside it). load sets it; the .env
	// is read at the first use.
	composeEnv func(string) (string, bool)
	// mw collects the warnings of the expansion of the ports and volumes of one service.
	mw *mountWarn
	// imageUnset holds, per service, the variables of its image that are not set and have no default.
	imageUnset map[string][]string
	// OpenFile opens a file to read it in part, for the console of diagnose.
	OpenFile func(string) (io.ReadCloser, error)
	// UserHomeDir returns the home folder of the user.
	UserHomeDir func() (string, error)
	// RemoveAll removes the sysroots that are not used any more.
	RemoveAll func(string) error
	// Hub reads the hub of ops packages. It is not used with --no-hub.
	Hub hub.Source
	// HubRequired is the table of programs whose build of the hub must be used
	// whole.
	HubRequired []hub.Required
	// MkdirTemp makes the directory a package of the hub is written to; the
	// default is os.MkdirTemp.
	MkdirTemp func(dir, pattern string) (string, error)
	// Stdin is read by diagnose --console -.
	Stdin io.Reader
	// Images gives the files of an image to diagnose --repair; the default is Docker.
	Images diagnose.Docker
}

// Run runs the command line with the real Docker, the real observer and the
// real disk. args are the arguments after the program name. It returns the
// exit status.
func Run(args []string) int {
	ctx, stop := notifyContext(context.Background())
	defer stop()
	return newApp().Run(ctx, args)
}

// notifyContext returns a context that ends at the first SIGINT, SIGTERM or
// SIGHUP. The handler is removed BEFORE the context ends, so that a second
// signal, which may come at once, ends the process in the default way even
// when the cleanup is stuck.
func notifyContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		select {
		case <-ch:
			signal.Stop(ch)
			cancel()
		case <-ctx.Done():
			signal.Stop(ch)
		}
	}()
	return ctx, cancel
}

// newApp is the App that works on this machine.
func newApp() *App {
	d := docker.Default()
	a := &App{Docker: d, Files: dockerFiles{d}, Generate: gen.Generate, Write: output.Write}
	a.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		return observe.Observe(ctx, d, o)
	}
	a.Start = func(ctx context.Context, o observe.StartOptions) (Stopper, error) {
		r, err := observe.Start(ctx, d, o)
		if err != nil {
			return nil, err
		}
		return r, nil
	}
	a.Stdout = os.Stdout
	a.Stderr = os.Stderr
	a.LookupEnv = os.LookupEnv
	a.Getwd = os.Getwd
	a.Stat = os.Stat
	a.ReadFile = os.ReadFile
	a.OpenFile = func(name string) (io.ReadCloser, error) { return os.Open(name) }
	a.UserHomeDir = os.UserHomeDir
	a.RemoveAll = os.RemoveAll
	a.Hub = hub.NewClient(ToolName)
	// the table that ships in the binary is checked by a test
	a.HubRequired, _ = hub.DefaultRequired()
	a.MkdirTemp = os.MkdirTemp
	a.Stdin = os.Stdin
	a.Images = d
	return a
}

// options are the flags of convert.
type options struct {
	file          string
	dockerfile    string
	context       string
	name          string
	out           string
	opsHome       string
	seconds       int
	pull          bool
	force         bool
	strict        bool
	files         int      // the number of -f
	earlierFiles  []string // the -f before the last one, which are not read
	shortNames    bool
	volumes       bool
	noHub         bool
	noWith        bool
	noJDKLibs     bool
	noLibcSwap    bool
	noJvmSwap     bool
	carryCopied   bool
	exercise      []string
	exerciseCmd   []string
	exerciseHosts []exerciseHost
	with          []string
	commands      []commandOverride
	buildArgs     []buildArg
	services      []string
}

// buildArg is one --build-arg: the name and the value of a build argument.
type buildArg struct {
	name  string
	value string
}

// exerciseHost is one --exercise-host: the Host header and the service it is for ("" for all
// the services that have none of their own).
type exerciseHost struct {
	service string
	host    string
}

// commandOverride is one --command: the service and the command that replaces its own.
type commandOverride struct {
	service string
	command string
}

// Run runs the command line and returns the exit status.
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		a.usage(a.Stderr)
		return 1
	}
	switch args[0] {
	case "version", "--version", "-version":
		fmt.Fprintf(a.Stdout, "%s %s\n", ToolName, Version)
		return 0
	case "help", "-h", "--help", "-help":
		a.usage(a.Stdout)
		return 0
	case "convert":
		o, err := a.parseConvert(args[1:])
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		if err != nil {
			fmt.Fprintf(a.Stderr, "%s: %v\n", ToolName, err)
			return 1
		}
		code, err := a.convert(ctx, o)
		if err != nil {
			// the error can carry text of the compose file (the body of a bad ${...}, a service
			// name) and of docker: a control or format character would change what a terminal shows
			fmt.Fprintf(a.Stderr, "%s: %s\n", ToolName, textclean.Clean(err.Error(), true))
			return 1
		}
		return code
	case "diagnose":
		return a.diagnoseCmd(ctx, args[1:])
	}
	fmt.Fprintf(a.Stderr, "%s: unknown command %q\n\n", ToolName, args[0])
	a.usage(a.Stderr)
	return 1
}

func (a *App) usage(w io.Writer) {
	io.WriteString(w, strings.ReplaceAll(usageText, "{tool}", ToolName))
}

// parseConvert reads the flags of convert and checks that they fit together.
func (a *App) parseConvert(args []string) (*options, error) {
	o := &options{}
	set := flag.NewFlagSet(ToolName+" convert", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	// the last -f is the one read, as with a string flag; how many there were matters to --volumes
	set.Func("f", "", func(v string) error {
		// an empty one names no file
		if v == "" {
			return nil
		}
		if o.files > 0 {
			o.earlierFiles = append(o.earlierFiles, o.file)
		}
		o.file = v
		o.files++
		return nil
	})
	set.StringVar(&o.dockerfile, "dockerfile", "", "")
	set.StringVar(&o.context, "context", "", "")
	set.StringVar(&o.name, "name", "", "")
	set.StringVar(&o.out, "o", defaultOutDir, "")
	set.StringVar(&o.opsHome, "ops-home", "", "")
	set.IntVar(&o.seconds, "seconds", defaultSeconds, "")
	set.BoolVar(&o.pull, "pull", false, "")
	set.BoolVar(&o.force, "force", false, "")
	set.BoolVar(&o.strict, "strict", false, "")
	set.BoolVar(&o.shortNames, "short-names", false, "")
	set.BoolVar(&o.volumes, "volumes", false, "")
	set.BoolVar(&o.noHub, "no-hub", false, "")
	set.BoolVar(&o.noWith, "no-with", false, "")
	set.BoolVar(&o.noJDKLibs, "no-jdk-libs", false, "")
	set.BoolVar(&o.noLibcSwap, "no-libc-swap", false, "")
	set.BoolVar(&o.noJvmSwap, "no-jvm-swap", false, "")
	set.BoolVar(&o.carryCopied, "carry-copied", false, "")
	set.Func("with", "", func(v string) error {
		if v == "" {
			return errors.New("the service of --with is empty")
		}
		o.with = append(o.with, v)
		return nil
	})
	set.Func("command", "", func(v string) error {
		name, cmd, ok := strings.Cut(v, "=")
		switch {
		case !ok:
			return fmt.Errorf("--command %q: expected SERVICE=COMMAND", v)
		case name == "":
			return errors.New("the service of --command is empty")
		case strings.TrimSpace(cmd) == "":
			return fmt.Errorf("the command of --command %s is empty", name)
		}
		for _, c := range o.commands {
			if c.service == name {
				return fmt.Errorf("--command %s is given twice", name)
			}
		}
		o.commands = append(o.commands, commandOverride{service: name, command: cmd})
		return nil
	})
	set.Func("build-arg", "", func(v string) error {
		name, val, ok := strings.Cut(v, "=")
		switch {
		case !ok:
			return fmt.Errorf("--build-arg %q: expected NAME=VALUE", v)
		case name == "":
			return errors.New("the name of --build-arg is empty")
		case strings.IndexFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0:
			return fmt.Errorf("--build-arg %q: the name must not hold white space or control characters", name)
		}
		for _, b := range o.buildArgs {
			if b.name == name {
				return fmt.Errorf("--build-arg %s is given twice", name)
			}
		}
		o.buildArgs = append(o.buildArgs, buildArg{name: name, value: val})
		return nil
	})
	set.Func("exercise", "", func(v string) error {
		if v == "" {
			return errors.New("the request of --exercise is empty")
		}
		o.exercise = append(o.exercise, v)
		return nil
	})
	set.Func("exercise-host", "", func(v string) error {
		service, host := "", v
		if name, rest, ok := strings.Cut(v, "="); ok {
			if name == "" {
				return fmt.Errorf("--exercise-host %q: the service before = is empty", v)
			}
			service, host = name, rest
		}
		if host == "" {
			return errors.New("the host of --exercise-host is empty")
		}
		if !observe.ValidHost(host) {
			return fmt.Errorf("--exercise-host %q: %q is not a host a Host header can hold (host or host:port, without a path, a user or a space)", v, host)
		}
		for _, h := range o.exerciseHosts {
			if h.service == service {
				if service == "" {
					return errors.New("--exercise-host is given twice without a service")
				}
				return fmt.Errorf("--exercise-host is given twice for %s", service)
			}
		}
		o.exerciseHosts = append(o.exerciseHosts, exerciseHost{service: service, host: host})
		return nil
	})
	set.Func("exercise-cmd", "", func(v string) error {
		if v == "" {
			return errors.New("the command of --exercise-cmd is empty")
		}
		o.exerciseCmd = append(o.exerciseCmd, v)
		return nil
	})
	set.Func("service", "", func(v string) error {
		if v == "" {
			return errors.New("the service name is empty")
		}
		o.services = append(o.services, v)
		return nil
	})
	if err := set.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			a.usage(a.Stdout)
			return nil, err
		}
		return nil, fmt.Errorf("%v (see \"%s help\")", err, ToolName)
	}
	if set.NArg() > 0 {
		return nil, fmt.Errorf("unexpected argument %q (see \"%s help\")", set.Arg(0), ToolName)
	}
	if o.file != "" && o.dockerfile != "" {
		return nil, errors.New("-f and --dockerfile cannot be used together")
	}
	if o.dockerfile == "" && len(o.buildArgs) > 0 {
		return nil, errors.New("--build-arg goes with --dockerfile; with a compose file give the build arguments in it (build.args)")
	}
	if o.noWith && len(o.with) > 0 {
		return nil, errors.New("--no-with and --with cannot be used together")
	}
	if o.dockerfile == "" && (o.context != "" || o.name != "") {
		return nil, errors.New("--context and --name go with --dockerfile")
	}
	if o.seconds <= 0 {
		return nil, fmt.Errorf("--seconds must be greater than 0, not %d", o.seconds)
	}
	if o.out == "" {
		return nil, errors.New("-o is empty")
	}
	return o, nil
}
