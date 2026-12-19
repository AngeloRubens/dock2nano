package gen

import (
	"fmt"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// Snapshots of Generate: the inputs of singleproc_test.go (the item processes), the launchers and
// supervisors of gen_test.go (R80-R88, R109), the notes of observed (R110) and the credentials
// of the packages of the hub (R113). The checks of the text are the golden files.

func TestSnapshotProcessesItemSuggestsTheCommand(t *testing.T) {
	uv := "uvicorn.workers.UvicornWorker"
	tests := []struct {
		name    string
		program string
		argv    []string
		want    []string
		not     []string
	}{
		{"django", "/usr/local/bin/python3", []string{"python", "manage.py", "runserver", "0.0.0.0:8000"},
			[]string{"{tool} convert ... --command 'web=python manage.py runserver 0.0.0.0:8000 --noreload'", "review it", "nothing was changed"}, []string{"assumed"}},
		{"uvicorn", "/usr/local/bin/uvicorn", []string{"uvicorn", "app:app", "--workers", "4", "--port", "80"},
			[]string{"--command 'web=uvicorn app:app --workers 1 --port 80'", "review it"}, []string{"--workers 4"}},
		{"gunicorn with the worker of uvicorn", "/usr/local/bin/gunicorn", []string{"gunicorn", "-k", uv, "-b", "0.0.0.0:5000", "main:app"},
			[]string{"--command 'web=uvicorn main:app --host 0.0.0.0 --port 5000 --workers 1'", "review it"}, []string{"assumed"}},
		{"gunicorn without a bind", "/usr/local/bin/gunicorn", []string{"gunicorn", "-k", uv, "main:app"},
			[]string{"--command 'web=uvicorn main:app --host 0.0.0.0 --port 8000 --workers 1'", "the host and port of this command were assumed"}, nil},
		{"gunicorn with another worker class", "/usr/local/bin/gunicorn", []string{"gunicorn", "-k", "gevent", "main:app"},
			[]string{"gunicorn forks its workers", "waitress, uvicorn, hypercorn", "no command is suggested"}, []string{"--command '"}},
		{"a word with a space", "/usr/local/bin/python3", []string{"python", "/my app/manage.py", "runserver"},
			[]string{"--command 'web=python \"/my app/manage.py\" runserver --noreload'"}, nil},
		{"a word with a single quote", "/usr/local/bin/python3", []string{"python", "/it's/manage.py", "runserver"},
			[]string{"no command is suggested", "cannot be quoted safely"}, []string{"--command '"}},
		{"a word with a dollar", "/usr/local/bin/python3", []string{"python", "/$X/manage.py", "runserver"},
			[]string{"no command is suggested"}, []string{"--command '"}},
		{"gunicorn with --chdir", "/usr/local/bin/gunicorn", []string{"gunicorn", "-k", uv, "-b", ":80", "--chdir", "/my app", "main:app"},
			[]string{"--command 'web=uvicorn main:app --host 0.0.0.0 --port 80 --app-dir \"/my app\" --workers 1'", "--chdir was written as --app-dir, which does not change the working directory", "working_dir"}, nil},
		{"gunicorn with a configuration file", "/usr/local/bin/gunicorn", []string{"gunicorn", "-k", uv, "-c", "conf.py", "main:app"},
			[]string{gunicornConfigText, "were assumed"}, nil},
		{"gunicorn with no -c says it too", "/usr/local/bin/gunicorn", []string{"gunicorn", "-k", uv, "-b", ":80", "main:app"},
			[]string{gunicornConfigText}, []string{"--chdir was written as --app-dir"}},
		{"uvicorn has no gunicorn text", "/usr/local/bin/uvicorn", []string{"uvicorn", "app:app", "--workers", "4"},
			nil, []string{"gunicorn.conf.py"}},
	}
	for i, tt := range tests {
		snapGen(t, fmt.Sprintf("processes-%02d-%s", i, slug(tt.name)), processesInput(t, tt.program, tt.argv))
	}
}

func TestSnapshotProcessesItemWithASecret(t *testing.T) {
	for i, c := range []struct {
		name    string
		program string
		argv    []string
	}{
		{"password", "/usr/local/bin/uvicorn", []string{"uvicorn", "app:app", "--workers", "4", "--ssl-keyfile-password", "hunter2"}},
		{"header", "/usr/local/bin/uvicorn", []string{"uvicorn", "app:app", "--reload", "--header", "X-Token:hunter2"}},
		{"django", "/usr/local/bin/python3", []string{"python", "manage.py", "runserver", "--settings=hunter2"}},
	} {
		snapGen(t, fmt.Sprintf("processes-secret-%02d-%s", i, slug(c.name)), processesInput(t, c.program, c.argv))
	}
}

func TestSnapshotProcessesItemThroughAnotherProgram(t *testing.T) {
	django := []string{"python", "manage.py", "runserver"}
	build := func(mut func(in *Input)) Input {
		in := processesInput(t, "/usr/local/bin/python3", django)
		mut(&in)
		return in
	}
	image := func(img *docker.ImageConfig) func(in *Input) {
		return func(in *Input) {
			si := in.Services["web"]
			si.Image = img
			in.Services["web"] = si
		}
	}
	snapGen(t, "processes-through-sh-c", build(func(in *Input) {
		in.Project.Services[0].Command = compose.Command{Shell: `sh -c "python manage.py migrate && python manage.py runserver"`, Set: true}
	}))
	snapGen(t, "processes-through-entrypoint-and-start-py", build(image(&docker.ImageConfig{Entrypoint: []string{"python"}, Cmd: []string{"start.py"}})))
	snapGen(t, "processes-starts-the-observed-command", build(image(&docker.ImageConfig{Cmd: []string{"python", "manage.py", "runserver"}})))
	snapGen(t, "processes-through-another-command", build(image(&docker.ImageConfig{Cmd: []string{"python", "-u", "manage.py", "runserver"}})))
	snapGen(t, "processes-entrypoint-python", build(image(&docker.ImageConfig{Entrypoint: []string{"python"}})))
	snapGen(t, "processes-tool-name", build(func(in *Input) { in.ToolName = "mytool" }))
	shebang := []string{"/usr/local/bin/python3", "/usr/local/bin/uvicorn", "app:app", "--workers", "4"}
	in := processesInput(t, "/usr/local/bin/python3", shebang)
	si := in.Services["web"]
	si.Image = &docker.ImageConfig{Cmd: []string{"uvicorn", "app:app", "--workers", "4"}}
	in.Services["web"] = si
	snapGen(t, "processes-shebang-line", in)
	in = processesInput(t, "/usr/local/bin/python3", shebang)
	si = in.Services["web"]
	si.Image = &docker.ImageConfig{Entrypoint: []string{"uvicorn"}, Cmd: []string{"app:app", "--workers", "4"}}
	in.Services["web"] = si
	snapGen(t, "processes-shebang-line-with-entrypoint", in)
	in2 := processesInput(t, "/usr/local/bin/gunicorn", []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "main:app"})
	si = in2.Services["web"]
	si.Image = &docker.ImageConfig{Entrypoint: []string{"gunicorn"}}
	in2.Services["web"] = si
	snapGen(t, "processes-gunicorn-entrypoint-not-the-start", in2)
}

func TestSnapshotProcessesItemOtherPrograms(t *testing.T) {
	for i, c := range []struct {
		name    string
		program string
		argv    []string
	}{
		{"nginx", "/usr/sbin/nginx", []string{"nginx", "-g", "daemon off;"}},
		{"django without a reloader", "/usr/local/bin/python3", []string{"python", "manage.py", "runserver", "--noreload"}},
		{"uvicorn with one worker", "/usr/local/bin/uvicorn", []string{"uvicorn", "app:app"}},
		{"a script", "/usr/local/bin/python3", []string{"python", "app.py"}},
	} {
		snapGen(t, fmt.Sprintf("processes-other-%02d-%s", i, slug(c.name)), processesInput(t, c.program, c.argv))
	}
	in, _ := launcherInput(t, "/usr/local/bin/python3", []string{"python", "manage.py", "runserver"}, "")
	snapGen(t, "processes-no-children", in)
}

func TestSnapshotApache(t *testing.T) {
	foreground := []string{"apache2", "-DFOREGROUND"}
	tests := []struct {
		name string
		argv []string
		img  *docker.ImageConfig
		cmd  *compose.Command
	}{
		{"php image with the entrypoint", foreground, &docker.ImageConfig{Entrypoint: []string{"docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}}, nil},
		{"apache2 started by the service itself", foreground, &docker.ImageConfig{Cmd: []string{"apache2", "-DFOREGROUND"}}, nil},
		{"another entrypoint", foreground, &docker.ImageConfig{Entrypoint: []string{"/entrypoint.sh"}, Cmd: []string{"apache2-foreground"}}, nil},
		{"no entrypoint", foreground, &docker.ImageConfig{Cmd: []string{"apache2-foreground"}}, nil},
		{"arguments are not echoed", []string{"apache2", "-DFOREGROUND", "-c", "SetEnv DB_PASSWORD hunter2"}, &docker.ImageConfig{Cmd: []string{"apache2-foreground"}}, nil},
		{"httpd through httpd-foreground", []string{"httpd", "-DFOREGROUND"}, &docker.ImageConfig{Cmd: []string{"httpd-foreground"}}, nil},
		{"httpd started by the service itself", []string{"httpd", "-DFOREGROUND"}, &docker.ImageConfig{Cmd: []string{"httpd", "-DFOREGROUND"}}, nil},
		{"foreground script inside sh -c (shell form)", foreground, nil, &compose.Command{Shell: "sh -c 'chown -R www-data /var/www && exec /usr/local/bin/apache2-foreground'", Set: true}},
		{"foreground script inside sh -c (exec form)", foreground, nil, &compose.Command{Exec: []string{"sh", "-c", "chown -R www-data /var/www && exec /usr/local/bin/apache2-foreground"}, Set: true}},
	}
	for i, tt := range tests {
		in := apacheInput(t, tt.argv, tt.img)
		if tt.cmd != nil {
			in.Project.Services[0].Command = *tt.cmd
		}
		snapGen(t, fmt.Sprintf("apache-%02d-%s", i, slug(tt.name)), in)
	}
}

// R84, R85 and R109: the supervisors of node, the tools of s6 and runit, and the names that need a service each.
func TestSnapshotSupervisors(t *testing.T) {
	for _, name := range []string{"nodemon", "ts-node-dev", "node-dev", "pm2-runtime", "pm2", "forever", "concurrently", "npm-run-all", "run-p", "run-s"} {
		in, _ := launcherInput(t, "/usr/local/bin/node", []string{"node", "/app/node_modules/.bin/" + name, "server.js"}, "")
		snapGen(t, "supervisor-node-"+slug(name), in)
	}
	in, _ := launcherInput(t, "/usr/local/bin/node", []string{"node", "/usr/src/app/node_modules/.bin/nodemon", "--exec", "npm start"}, "")
	snapGen(t, "supervisor-node-nodemon-exec", in)
	for _, name := range []string{"s6-supervise", "s6-log", "runsv"} {
		in, _ := launcherInput(t, "/command/"+name, []string{name, "web"}, "")
		snapGen(t, "supervisor-s6-tool-"+slug(name), in)
	}
	for _, name := range []string{"s6-svscan", "runsvdir", "supervisord"} {
		in, _ := launcherInput(t, "/usr/bin/"+name, []string{name}, "")
		snapGen(t, "supervisor-process-"+slug(name), in)
	}
	in, _ = launcherInput(t, "/usr/bin/s6-svscan", []string{"/usr/bin/s6-svscan", "/etc/s6"}, "")
	snapGen(t, "supervisor-s6-svscan-with-path", in)
}

func TestSnapshotLaunchers(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		pkg  string
	}{
		{"npm run dev", npmRunDev, ""},
		{"npm start without scripts", []string{"node", "/usr/local/bin/npm", "start"}, `{"scripts":{}}`},
		{"npm restart without scripts", []string{"node", "/usr/local/bin/npm", "restart"}, `{"scripts":{}}`},
		{"yarn script", []string{"node", "/opt/yarn-v1.22.19/bin/yarn.js", "foo"}, `{"scripts":{}}`},
		{"yarn start", []string{"node", "/opt/yarn-v1.22.19/bin/yarn.js", "start"}, `{"scripts":{}}`},
		{"pnpm script", []string{"node", "/usr/local/lib/node_modules/pnpm/bin/pnpm.cjs", "foo"}, `{"scripts":{}}`},
		{"pnpm run script", []string{"node", "/usr/local/lib/node_modules/pnpm/bin/pnpm.cjs", "run", "foo"}, `{"scripts":{}}`},
		{"pnpm start", []string{"node", "/usr/local/lib/node_modules/pnpm/bin/pnpm.cjs", "start"}, `{"scripts":{}}`},
		{"npx", []string{"node", "/usr/local/lib/node_modules/npm/bin/npx-cli.js", "serve"}, ""},
		{"npm run dev with a script", npmRunDev, `{"name":"x","scripts":{"start":"react-scripts start","dev":"nodemon index.js"}}`},
	}
	for i, tt := range tests {
		in, _ := launcherInput(t, "/usr/local/bin/node", tt.argv, tt.pkg)
		snapGen(t, fmt.Sprintf("launcher-%02d-%s", i, slug(tt.name)), in)
		in, _ = launcherInput(t, "/usr/local/bin/node", tt.argv, tt.pkg)
		in.Services["web"].Observed.Children = 2
		snapGen(t, fmt.Sprintf("launcher-%02d-%s-with-children", i, slug(tt.name)), in)
	}
	in, _ := launcherInput(t, "/usr/local/bin/node", []string{"node", "server.js"}, "")
	in.Services["web"].Observed.PassedOver = []string{"npm start"}
	snapGen(t, "launcher-passed-over", in)
}

// R110: the notes of observed that name a program in their text; the decision is on the fields of the observation.
func TestSnapshotObservedNotes(t *testing.T) {
	in, _ := launcherInput(t, "/usr/local/bin/node", []string{"node", "server.js"}, "")
	o := in.Services["web"].Observed
	o.TmpMade = true
	o.ApacheLogs = []observe.ApacheLog{{File: "/usr/local/apache2/conf/httpd.conf", Directive: "ErrorLog", Old: "/proc/self/fd/2", New: "logs/error_log"}, {File: "/usr/local/apache2/logs", Directive: "link", Old: "/dev/stdout"}}
	o.MachineFiles = []string{"/proc/cpuinfo", "/proc/self/stat"}
	snapGen(t, "observed-notes-node", in)
	in, _ = launcherInput(t, "/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, "")
	o = in.Services["web"].Observed
	o.TmpMade = true
	o.ApacheLogs = []observe.ApacheLog{{File: "/etc/apache2/apache2.conf", Directive: "ErrorLog", Old: "/proc/self/fd/2", New: "logs/error_log"}}
	o.MachineFiles = []string{"/dev/shm"}
	snapGen(t, "observed-notes-apache", in)
}

// R113: the credentials said for the packages that were tried.
func TestSnapshotHubCredentials(t *testing.T) {
	rows := []struct{ ns, name, version string }{
		{"francescolavra", "postgres", "16.0"},
		{"francescolavra", "postgres", "16.2"},
		{"eyberg", "mysql", "5.7.29"},
		{"francescolavra", "postgres", "16.3"},
		{"eyberg", "postgresql", "11.3.0"},
		{"eyberg", "postgresql", "11.4.0"},
		{"eyberg", "mysql", "8.0.1"},
	}
	for _, r := range rows {
		u := hubWholeUse(hub.Exact, r.version, r.version)
		u.Package.Namespace, u.Package.Name = r.ns, r.name
		snapItems(t, "hub-credentials-"+slug(r.ns+"-"+r.name+"-"+r.version), ApplyHubWhole(u, hubWholeObs()))
	}
}
