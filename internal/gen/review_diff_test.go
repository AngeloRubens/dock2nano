package gen

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/trace"
)

var apacheEnv = []string{
	"APACHE_RUN_USER=www-data", "APACHE_RUN_GROUP=www-data",
	"APACHE_PID_FILE=/var/run/apache2/apache2.pid", "APACHE_RUN_DIR=/var/run/apache2",
	"APACHE_LOCK_DIR=/var/lock/apache2", "APACHE_LOG_DIR=/var/log/apache2",
}

const oldApacheCaveat = "measured on one image only, php:7.2-apache, which answered 200 on nanos with this command; an image with an entrypoint of its own that checks the command (nextcloud) was tried once with the same command, apache started and exited again and again, and the cause is not known"
const oldHttpdCaveat = "measured on one image only, httpd:2.4-alpine replaced by httpd:2.4 (glibc) by the libc twin: run 48319330608 with the command httpd -DONE_PROCESS and run 48347603892 with httpd -DONE_PROCESS -DFOREGROUND (the one suggested here) answered 200 in 3 of 3 trials each, and run 48316697525 without the argument never answered in 3 of 3; the log directives of the image (/proc/self/fd/2) are rewritten in the package by this tool, see the item apache logs; other httpd images were not measured"

func oldApacheAdvice(program string, argv []string) (oldAdvice, bool) {
	if len(argv) == 0 {
		return oldAdvice{}, false
	}
	// the program itself, not only argv[0]: busybox runs "httpd" as an applet, with no -DONE_PROCESS
	name := path.Base(argv[0])
	if (name != "apache2" && name != "httpd") || path.Base(program) != name {
		return oldAdvice{}, false
	}
	args := argv[1:]
	for _, a := range args {
		if a == "-X" || a == "-DONE_PROCESS" {
			return oldAdvice{}, false
		}
	}
	adv := oldAdvice{Server: "apache"}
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
		adv.Caveat = oldHttpdCaveat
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
	adv.Caveat = oldApacheCaveat
	adv.Assumed = "environment values (user, group and directories)"
	adv.Command = append(append([]string{"env"}, apacheEnv...), "apache2", "-DONE_PROCESS", "-DFOREGROUND")
	return adv, true
}

func (g *generator) oldSingleProcessNote(s *compose.Service, obs *observe.Result) string {
	adv, ok := oldSingleProcess(obs.Program, obs.Argv)
	if !ok {
		return ""
	}
	if adv.Withheld {
		return adv.Reason + "; " + trace.WithheldWith(adv.Unknown)
	}
	if len(adv.Command) == 0 {
		return adv.Reason + "; no command is suggested"
	}
	words := adv.Command
	var img *docker.ImageConfig
	if in, ok := g.in.Services[s.Name]; ok {
		img = in.Image
	}
	lookup := g.in.HostEnv
	if lookup == nil {
		lookup = func(string) (string, bool) { return "", false }
	}
	ep, cmd, err := EffectiveCommand(s, img, lookup)
	all := append(append([]string{}, derefWords(ep)...), cmd...)
	// a console script started through its shebang line (/usr/local/bin/python3 /usr/local/bin/uvicorn
	// app:app) is the command of the service as it is written (uvicorn app:app)
	observed := obs.Argv
	if err == nil && shebangOf(observed, all) {
		if len(words) >= 2 && words[0] == observed[0] && words[1] == observed[1] {
			words = append([]string{all[0]}, words[2:]...)
		}
		observed = append([]string{all[0]}, observed[2:]...)
	}
	entrypointStays := false
	switch {
	case err != nil:
		return adv.Reason + "; no command is suggested, because the entrypoint of the service could not be read"
	case adv.Requires != "" && !slices.ContainsFunc(all, func(w string) bool {
		// a word of its own: not a piece of a shell script
		return path.Base(w) == adv.Requires && !strings.ContainsAny(w, " \t\n;&|$")
	}):
		return adv.Reason + "; no command is suggested, because the service does not start the program through " + adv.Requires + ", which the command was written for"
	case ep != nil && len(*ep) == 1 && adv.Server == "apache" && path.Base((*ep)[0]) == "docker-php-entrypoint":
		// the entrypoint stays and runs the command: measured with this one
		entrypointStays = true
	case ep != nil && len(*ep) > 0:
		if !slices.Equal(words[:min(len(*ep), len(words))], *ep) {
			return adv.Reason + "; no command string is given, because the service has an entrypoint that the observed command does not start with: --command replaces the command and keeps the entrypoint, so a command written after the entrypoint may still work if the entrypoint execs its arguments, but that was not checked"
		}
		words = words[len(*ep):]
	}
	quoted, ok := trace.QuoteWords(words)
	if name, nameOK := trace.QuoteWords([]string{s.Name}); !ok || !nameOK || name != s.Name {
		return adv.Reason + "; no command is suggested, because a word of it cannot be quoted safely for a shell, so write it by hand"
	}
	tool := g.in.ToolName
	if tool == "" {
		tool = "{tool}"
	}
	msg := fmt.Sprintf("%s; to run it in one process, try: %s convert ... --command '%s=%s'", adv.Reason, tool, s.Name, quoted)
	if adv.Assumed != "" {
		msg += fmt.Sprintf(" (the %s of this command were assumed, not found in the command line)", adv.Assumed)
	}
	if entrypointStays {
		msg += " (the entrypoint docker-php-entrypoint of the service stays and runs this command: --command replaces only the command)"
	}
	if adv.Caveat != "" {
		msg += " (" + adv.Caveat + ")"
	}
	if adv.Server == "gunicorn" {
		msg += " (settings of the configuration file (environment, working directory, application, worker class) are not carried; gunicorn also reads gunicorn.conf.py in the working directory and GUNICORN_CMD_ARGS)"
		if slices.Contains(adv.Command, "--app-dir") {
			msg += " (--chdir was written as --app-dir, which does not change the working directory: the service must run in that directory, for example with working_dir, for relative paths)"
		}
	}
	rest := all
	if entrypointStays {
		// the entrypoint was named above: what remains is the command
		rest = all[len(*ep):]
	}
	if len(all) > 0 && !slices.Equal(rest, observed) {
		through := "another command"
		if w, ok := firstDifference(rest, observed); ok {
			through = fmt.Sprintf("%q", w)
		}
		msg += fmt.Sprintf(". The service starts this program through %s; what that does before it (and any wrapper) is left out of the suggestion", through)
	}
	return msg + ". This is a guess made from the observed command line: review it; nothing was changed"
}

type oldAdvice struct {
	Server, Requires, Caveat string
	Command                  []string
	Reason                   string
	Withheld                 bool
	Unknown, Assumed         string
}

func oldSingleProcess(program string, argv []string) (oldAdvice, bool) {
	if a, ok := oldApacheAdvice(program, argv); ok {
		return a, true
	}
	a, ok := trace.SingleProcess(program, argv)
	if !ok {
		return oldAdvice{}, false
	}
	return oldAdvice{Server: a.Server, Command: a.Command, Reason: a.Reason, Withheld: a.Withheld, Unknown: a.Unknown, Assumed: a.Assumed}, true
}

func TestReviewDifferential(t *testing.T) {
	programs := []string{"", "apache2", "httpd", "/usr/sbin/apache2", "/usr/sbin/apache2/", "/usr/local/apache2/bin/httpd", "/usr/sbin/httpd", "/bin/busybox", "/bin/busybox-extras", "/usr/sbin/other", "/usr/sbin/Apache2", "/usr/local/bin/python3", "/usr/local/bin/gunicorn"}
	var argvs [][]string
	argvs = append(argvs, nil, []string{}, []string{""}, []string{"Apache2", "-DFOREGROUND"}, []string{"other", "-DFOREGROUND"})
	for _, n := range []string{"apache2", "httpd", "/usr/sbin/apache2", "/x/httpd"} {
		for _, a := range []string{"", "-DFOREGROUND", "-X", "-DONE_PROCESS", "-k", "-k start", "-DFOREGROUND -X", "-X -DFOREGROUND", "-DFOREGROUND -DONE_PROCESS", "-DFOREGROUND -DFOREGROUND", "-f /a -DFOREGROUND", "-DFOREGROUND -f /a", "-D FOREGROUND", "-DFOREGROUND manage.py runserver", "-m uvicorn a:b --workers 3", "-x", "-DFOREGROUND=1"} {
			argvs = append(argvs, append([]string{n}, strings.Fields(a)...))
		}
		argvs = append(argvs, []string{n, ""}, []string{n, "-DFOREGROUND", ""}, []string{n, "-DFOREGROUND "}, []string{n, "-c", "SetEnv P 'x y'"})
	}
	for _, a := range []string{"python manage.py runserver 0.0.0.0:8000", "uvicorn app:app --workers 4", "gunicorn -k uvicorn.workers.UvicornWorker app:app", "gunicorn app:app", "gunicorn --chdir /x -k uvicorn.workers.UvicornWorker app:app", "/usr/local/bin/python3 /usr/local/bin/uvicorn app:app --reload"} {
		argvs = append(argvs, strings.Fields(a))
	}
	eps := [][]string{nil, {}, {"docker-php-entrypoint"}, {"/usr/local/bin/docker-php-entrypoint"}, {"docker-php-entrypoint", "-x"}, {"apache2-foreground"}, {"httpd-foreground"}, {"apache2"}, {"apache2", "-DFOREGROUND"}, {"env"}, {"/entrypoint.sh"}, {"httpd"}, {"uvicorn"}, {""}}
	cmds := [][]string{nil, {"apache2-foreground"}, {"httpd-foreground"}, {"/usr/local/bin/apache2-foreground"}, {"/bin/sh", "-c", "apache2-foreground"}, {"apache2", "-DFOREGROUND"}, {"httpd", "-DFOREGROUND"}, {"uvicorn", "app:app", "--reload"}}
	shell := func(s string) *compose.Command { return &compose.Command{Shell: s, Set: true} }
	exec := func(w ...string) *compose.Command { return &compose.Command{Exec: w, Set: true} }
	over := []*compose.Command{nil, shell("apache2-foreground"), shell("httpd-foreground"), shell(""), exec(), exec("apache2-foreground"), exec("docker-php-entrypoint"), shell("sh -c 'x; y'"), shell("\"unterminated")}
	seen := map[string]bool{}
	total, env, stays, bad := 0, 0, 0, 0
	for _, program := range programs {
		for _, argv := range argvs {
			if _, ok := oldApacheAdvice(program, argv); ok {
				if a, ok := trace.SingleProcessIn(program, argv, "", nil); ok {
					t.Errorf("trace advice for apache line %q %q: %+v", program, argv, a)
				}
			}
			obs := &observe.Result{Program: program, Argv: argv}
			// cheap skip of lines that neither version reads
			if _, ok := oldSingleProcess(program, argv); !ok && len(argv) > 0 {
				if _, ok2 := singleProcessPlan(obs); !ok2 {
					continue
				}
			}
			for _, ep := range eps {
				for _, cmd := range cmds {
					for _, c := range over {
						for _, e := range over {
							g := &generator{}
							g.in.Services = map[string]ServiceInput{"web": {Image: &docker.ImageConfig{Entrypoint: ep, Cmd: cmd}}}
							g.in.ToolName = "dock2nano"
							s := &compose.Service{Name: "web"}
							if c != nil {
								s.Command = *c
							}
							if e != nil {
								s.Entrypoint = *e
							}
							want := g.oldSingleProcessNote(s, obs)
							got := g.singleProcessNote(s, obs)
							total++
							if strings.Contains(got, "env APACHE") {
								env++
							}
							if strings.Contains(got, "stays and runs") {
								stays++
							}
							seen[got] = true
							if want != got && bad < 20 {
								bad++
								t.Errorf("program %q argv %q ep %q cmd %q c %+v e %+v\n old %q\n new %q", program, argv, ep, cmd, c, e, want, got)
							}
						}
					}
				}
			}
		}
	}
	t.Logf("compared %d cases, %d distinct texts, %d with env, %d with entrypoint stays", total, len(seen), env, stays)
}
