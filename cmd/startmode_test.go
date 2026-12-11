package cmd

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// httpdHarness observes an httpd image: started with httpd -DFOREGROUND it forks (3 children), and
// started with -DONE_PROCESS in its command it does not.
func httpdHarness(t *testing.T, image *docker.ImageConfig) *hubHarness {
	t.Helper()
	h := newHubHarness(t, "httpd:2.4", nginxObserved(0))
	h.dock.images["httpd:2.4"] = image
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		h.observed = append(h.observed, o)
		sysroot := t.TempDir()
		argv := []string{"httpd", "-DFOREGROUND"}
		children := 3
		if len(o.Cmd) > 0 && o.Cmd[0] == "httpd" {
			argv = slices.Clone(o.Cmd)
			if slices.Contains(argv, "-DONE_PROCESS") {
				children = 0
			}
		}
		return &observe.Result{Sysroot: sysroot, Program: "/usr/local/apache2/bin/httpd", Argv: argv, Children: children, UID: -1, GID: -1}, nil
	}
	return h
}

var httpdImage = func() *docker.ImageConfig {
	return &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"httpd-foreground"}}
}

func TestStartModeObservesHttpdAgainWithTheArgumentOfTheTable(t *testing.T) {
	h := httpdHarness(t, httpdImage())
	h.mustRun(0, "convert")
	if len(h.observed) != 2 {
		t.Fatalf("observations: %d, want 2", len(h.observed))
	}
	if !slices.Equal(h.observed[0].Cmd, []string{"httpd-foreground"}) {
		t.Errorf("the first observation ran %q", h.observed[0].Cmd)
	}
	if want := []string{"httpd", "-DONE_PROCESS", "-DFOREGROUND"}; !slices.Equal(h.observed[1].Cmd, want) {
		t.Errorf("the second observation ran %q, want %q", h.observed[1].Cmd, want)
	}
	// the package runs what the second observation saw
	if m := h.plan.Services[0].Manifest; !slices.Contains(m.Args, "-DONE_PROCESS") || !slices.Contains(m.Args, "-DFOREGROUND") {
		t.Errorf("manifest args %q", m.Args)
	}
	out := h.stdout.String()
	for _, want := range []string{"start mode", "-DONE_PROCESS", "48316697525", "48319330608", "48347603892", "one image only", "--command", "--no-hub"} {
		if !strings.Contains(out, want) {
			t.Errorf("the report lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "to run it in one process, try") {
		t.Errorf("the suggestion is still printed:\n%s", out)
	}
}

func TestStartModeCommandOfTheUserWins(t *testing.T) {
	h := httpdHarness(t, httpdImage())
	h.mustRun(0, "convert", "--command", "web=httpd -DFOREGROUND")
	if len(h.observed) != 1 {
		t.Fatalf("observations: %d, want 1", len(h.observed))
	}
	if !slices.Equal(h.observed[0].Cmd, []string{"httpd", "-DFOREGROUND"}) {
		t.Errorf("the observation ran %q", h.observed[0].Cmd)
	}
	out := h.stdout.String()
	if !strings.Contains(out, "it was not applied: the service has a command") {
		t.Errorf("the report does not say the table was not applied:\n%s", out)
	}
}

func TestStartModeIsOffWithNoHub(t *testing.T) {
	h := httpdHarness(t, httpdImage())
	h.mustRun(0, "convert", "--no-hub")
	if len(h.observed) != 1 || !slices.Equal(h.observed[0].Cmd, []string{"httpd-foreground"}) {
		t.Fatalf("observations: %+v", h.observed)
	}
	if strings.Contains(h.stdout.String(), "start mode") {
		t.Errorf("the report has the start mode with --no-hub:\n%s", h.stdout)
	}
}

func TestStartModeNeedsNoEntrypointAndTheExactArguments(t *testing.T) {
	img := httpdImage()
	img.Entrypoint = []string{"/entrypoint.sh"}
	h := httpdHarness(t, img)
	h.mustRun(0, "convert")
	if len(h.observed) != 1 {
		t.Errorf("observations: %d, want 1 (an entrypoint is not measured)", len(h.observed))
	}
	if !strings.Contains(h.stdout.String(), "has an entrypoint") {
		t.Errorf("the report:\n%s", h.stdout)
	}
	// httpd observed with other arguments: the table does not apply
	h = httpdHarness(t, httpdImage())
	inner := h.app.Observe
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		r, err := inner(ctx, o)
		if r != nil {
			r.Argv = []string{"httpd", "-DFOREGROUND", "-c", "x"}
		}
		return r, err
	}
	h.mustRun(0, "convert")
	if len(h.observed) != 1 || strings.Contains(h.stdout.String(), "start mode") {
		t.Errorf("observations %d:\n%s", len(h.observed), h.stdout)
	}
}

// replacedHarness observes a server that starts child processes when it is started as the image
// starts it, and that does not when the command the table gives is used: the second observation
// (and any after it) runs the command it is given as the program, with no children.
func replacedHarness(t *testing.T, image *docker.ImageConfig, program string, argv []string) *hubHarness {
	t.Helper()
	return replacedHarnessWith(t, image, program, argv, 2, "", nil)
}

// replacedHarnessWith is replacedHarness with the number of children of the first observation, the
// working directory of the program and files of the image (by path in the image).
func replacedHarnessWith(t *testing.T, image *docker.ImageConfig, program string, argv []string, children int, cwd string, files map[string]string) *hubHarness {
	t.Helper()
	h := newHubHarness(t, "app:1", nginxObserved(0))
	h.dock.images["app:1"] = image
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		h.observed = append(h.observed, o)
		sysroot := t.TempDir()
		// a name with the prefix image: is a file of the container that the sysroot has not got
		// (the entrypoint script, /etc/apache2/envvars); unreadable: is one that exists and could not
		// be read
		inImage := map[string]observe.ImageFile{}
		for name, text := range files {
			if rest, ok := strings.CutPrefix(name, "image:"); ok {
				inImage["/"+rest] = observe.ImageFile{Data: []byte(text)}
				continue
			}
			if rest, ok := strings.CutPrefix(name, "noexec:"); ok {
				inImage["/"+rest] = observe.ImageFile{Data: []byte(text), NotExecutable: true}
				continue
			}
			if rest, ok := strings.CutPrefix(name, "unreadable:"); ok {
				inImage["/"+rest] = observe.ImageFile{Why: "it is not a regular file"}
				continue
			}
			if rest, ok := strings.CutPrefix(name, "sysroot:"); ok {
				// in the copy of the image only: what observe was not asked to read
				name = rest
			} else {
				inImage["/"+name] = observe.ImageFile{Data: []byte(text)}
			}
			full := filepath.Join(sysroot, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if len(h.observed) == 1 {
			// what observe reads from the running container: the files it was asked for
			imageFiles := map[string]observe.ImageFile{}
			for _, f := range o.ReadFiles {
				// the container resolves ./ and .. in the path it is given
				if got, ok := inImage[path.Clean(f)]; ok {
					imageFiles[f] = got
				}
			}
			return &observe.Result{Sysroot: sysroot, ImageFiles: imageFiles, Program: program, Argv: slices.Clone(argv), Children: children, WorkingDir: cwd, UID: -1, GID: -1}, nil
		}
		argv := slices.Clone(o.Cmd)
		if o.Entrypoint != nil {
			argv = append(slices.Clone(*o.Entrypoint), o.Cmd...)
		}
		return &observe.Result{Sysroot: sysroot, Program: "/usr/local/bin/" + argv[0], Argv: argv, WorkingDir: cwd, UID: -1, GID: -1}, nil
	}
	return h
}

// haproxyFiles is the image of haproxy: the entrypoint script of the official image.
var haproxyFiles = map[string]string{"usr/local/bin/docker-entrypoint.sh": officialHaproxyEntrypoint}

const officialHaproxyEntrypoint = `#!/bin/sh
set -e

# first arg is ` + "`-f`" + ` or ` + "`--some-option`" + `
if [ "${1#-}" != "$1" ]; then
	set -- haproxy "$@"
fi

if [ "$1" = 'haproxy' ]; then
	shift # "haproxy"
	# if the user wants "haproxy", let's add a couple useful flags
	#   -W  -- "master-worker mode" (similar to the old "haproxy-systemd-wrapper"; allows for reload via "SIGUSR2")
	#   -db -- disables background mode
	set -- haproxy -W -db "$@"
fi

exec "$@"
`

// The start mode replaces the ENTRYPOINT of the image when the row lists its name
// (start_entrypoints), reads gunicorn.conf.py, and rewrites the options of haproxy and uwsgi.
func TestStartModeReplacesEntrypointsAndRewritesOptions(t *testing.T) {
	python := "/usr/local/bin/python3.12"
	uv := []string{"uvicorn", "app:app", "--host", "0.0.0.0", "--port", "8000", "--workers", "1"}
	tests := []struct {
		name     string
		img      *docker.ImageConfig
		program  string
		argv     []string
		children int
		cwd      string
		files    map[string]string
		args     []string
		// wantEntry and wantCmd are the entrypoint and the command of the second observation; nil
		// wantEntry with nil wantCmd: no second observation
		wantEntry, wantCmd []string
		report             []string
	}{
		{"gunicorn as the entrypoint", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8000", "app:app"}},
			python, []string{"python3.12", "/usr/local/bin/gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8000", "app:app"}, 2, "", nil, nil,
			uv, nil, []string{"start mode", "REPLACES the entrypoint of the image (gunicorn -k", "clears the command", "an entrypoint: of the compose file keeps your entrypoint"}},
		{"gunicorn with a configuration file", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}},
			python, []string{"python3.12", "/usr/local/bin/gunicorn", "-c", "gunicorn.conf.py", "app:app"}, 2, "/app",
			map[string]string{"app/gunicorn.conf.py": "bind = \"0.0.0.0:8000\"\nworkers = 3\nworker_class = \"uvicorn.workers.UvicornWorker\"\n"}, nil,
			nil, uv, []string{"start mode", "REPLACES", "gunicorn.conf.py was read for bind, worker_class"}},
		{"gunicorn with a configuration file that has a sync worker", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}},
			python, []string{"python3.12", "/usr/local/bin/gunicorn", "-c", "gunicorn.conf.py", "app:app"}, 2, "/app",
			map[string]string{"app/gunicorn.conf.py": "workers = 3\n"}, nil,
			nil, nil, []string{"start mode", "it was not applied: no command that runs it in one process can be built"}},
		{"haproxy with the entrypoint script of the official image", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/usr/local/etc/haproxy/haproxy.cfg"}},
			"/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/usr/local/etc/haproxy/haproxy.cfg"}, 0, "", haproxyFiles, nil,
			[]string{"haproxy", "-db", "-f", "/usr/local/etc/haproxy/haproxy.cfg"}, nil, []string{"start mode", "REPLACES the entrypoint of the image (docker-entrypoint.sh)", "dropped: -W -Ws -D"}},
		{"haproxy with the entrypoint script of the official image given by its path", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"/usr/local/bin/docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}},
			"/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "", haproxyFiles, nil,
			[]string{"haproxy", "-db", "-f", "/c.cfg"}, nil, []string{"start mode", "REPLACES the entrypoint of the image (/usr/local/bin/docker-entrypoint.sh)"}},
		{"haproxy with an entrypoint script that is not in the copy of the image is not replaced", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}},
			"/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "", nil, nil,
			nil, nil, []string{"start mode", "it was not applied: the entrypoint script docker-entrypoint.sh of the image was not found in the observed container"}},
		{"haproxy with an entrypoint script that has arguments is not replaced", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh", "--extra"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}},
			"/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "", haproxyFiles, nil,
			nil, nil, []string{"start mode", "it was not applied: the entrypoint of the image (docker-entrypoint.sh --extra) has arguments of its own"}},
		{"haproxy with an entrypoint script of the user that has the same name and does more", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}},
			"/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "",
			map[string]string{"usr/local/bin/docker-entrypoint.sh": "#!/bin/sh\nset -e\nchown haproxy /data\nexec \"$@\"\n"}, nil,
			nil, nil, []string{"start mode", "it was not applied: the entrypoint script /usr/local/bin/docker-entrypoint.sh of the image does more than start the program (line 3"}},
		{"haproxy with an entrypoint script of the user is not replaced", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"/my-entry.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}},
			"/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "", haproxyFiles, nil,
			nil, nil, []string{"start mode", "it was not applied: the service has an entrypoint in its image (/my-entry.sh)", "the entrypoint is not one that the row replaces"}},
		{"haproxy with an option the row does not know", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}},
			"/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg", "-S", "/run/m.sock"}, 0, "", haproxyFiles, nil,
			nil, nil, []string{"start mode", "it was not applied: no command is suggested", "(not known: -S)"}},
		{"haproxy without -W is left alone", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"haproxy", "-db", "-f", "/c.cfg"}},
			"/usr/local/sbin/haproxy", []string{"haproxy", "-db", "-f", "/c.cfg"}, 0, "", nil, nil, nil, nil, nil},
		{"apache2 of the php image: the entrypoint stays and receives the command", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}},
			"/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, 5, "", nil, nil,
			[]string{"docker-php-entrypoint"}, []string{"env", "APACHE_RUN_USER=www-data", "APACHE_RUN_GROUP=www-data", "APACHE_PID_FILE=/var/run/apache2/apache2.pid", "APACHE_RUN_DIR=/var/run/apache2", "APACHE_LOCK_DIR=/var/lock/apache2", "APACHE_LOG_DIR=/var/log/apache2", "apache2", "-DONE_PROCESS", "-DFOREGROUND"},
			[]string{"start mode", "REPLACES the command", "written before the program: env APACHE_RUN_USER=www-data", "assumed: /etc/apache2/envvars could not be read from the observed container"}},
		{"puma run by ruby: the script has the row", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"puma", "-w", "2", "-t", "2:4", "-b", "tcp://0.0.0.0:9292", "config.ru"}},
			"/usr/local/bin/ruby", []string{"ruby", "/usr/local/bundle/bin/puma", "-w", "2", "-t", "2:4", "-b", "tcp://0.0.0.0:9292", "config.ru"}, 2, "", nil, nil,
			nil, []string{"ruby", "/usr/local/bundle/bin/puma", "-t", "2:4", "-b", "tcp://0.0.0.0:9292", "config.ru", "-w", "0"},
			[]string{"start mode", "REPLACES the command", "set: -w 0"}},
		{"puma with a configuration file keeps it and gets -w 0", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"puma", "-C", "puma.rb", "config.ru"}},
			"/usr/local/bin/ruby", []string{"ruby", "/usr/local/bundle/bin/puma", "-C", "puma.rb", "config.ru"}, 2, "", nil, nil,
			nil, []string{"ruby", "/usr/local/bundle/bin/puma", "-C", "puma.rb", "config.ru", "-w", "0"},
			[]string{"start mode", "REPLACES the command", "set: -w 0"}},
		{"puma with the long form of the configuration file", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"puma", "--config", "config/puma.rb"}},
			"/usr/local/bin/ruby", []string{"ruby", "/usr/local/bundle/bin/puma", "--config", "config/puma.rb"}, 2, "", nil, nil,
			nil, []string{"ruby", "/usr/local/bundle/bin/puma", "--config", "config/puma.rb", "-w", "0"},
			[]string{"start mode", "REPLACES the command"}},
		{"celery worker run by python gets the solo pool", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "worker", "--loglevel=info", "--concurrency=4"}},
			python, []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker", "--loglevel=info", "--concurrency=4"}, 4, "", nil, nil,
			nil, []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker", "--loglevel=info", "--pool", "solo"},
			[]string{"start mode", "REPLACES the command", "dropped: --concurrency -c --pool -P", "set: --pool solo"}},
		{"celery worker with a pool of its own is rewritten to solo", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "worker", "-P", "prefork", "-c", "2", "-l", "info"}},
			python, []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker", "-P", "prefork", "-c", "2", "-l", "info"}, 2, "", nil, nil,
			nil, []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker", "-l", "info", "--pool", "solo"},
			[]string{"start mode", "REPLACES the command"}},
		{"celery worker with an option the row does not know is withheld", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "worker", "--autoscale=4,1"}},
			python, []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker", "--autoscale=4,1"}, 4, "", nil, nil,
			nil, nil, []string{"start mode", "it was not applied: no command is suggested", "(not known: --autoscale)"}},
		{"syncthing: the entrypoint script stays and the command gets STNORESTART", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"/bin/entrypoint.sh"}, Cmd: []string{"/bin/syncthing"}},
			"/bin/syncthing", []string{"/bin/syncthing"}, 2, "", nil, nil,
			[]string{"/bin/entrypoint.sh"}, []string{"env", "STNORESTART=1", "/bin/syncthing"},
			[]string{"start mode", "REPLACES the command", "written before the program: env STNORESTART=1"}},
		{"syncthing with an option the row does not know is withheld", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"/bin/entrypoint.sh"}, Cmd: []string{"/bin/syncthing", "--home", "/h"}},
			"/bin/syncthing", []string{"/bin/syncthing", "--home", "/h"}, 2, "", nil, nil,
			nil, nil, []string{"start mode", "it was not applied: no command is suggested", "(not known: --home)"}},
		{"uwsgi in the command", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"uwsgi", "--http", "0.0.0.0:8080", "--master", "--processes", "2", "--wsgi-file", "app.py"}},
			"/usr/local/bin/uwsgi", []string{"uwsgi", "--http", "0.0.0.0:8080", "--master", "--processes", "2", "--wsgi-file", "app.py"}, 3, "", nil, nil,
			nil, []string{"uwsgi", "--http-socket", "0.0.0.0:8080", "--wsgi-file", "app.py", "--processes", "1", "--threads", "2"},
			[]string{"start mode", "REPLACES the command", "--http becomes --http-socket"}},
		{"gunicorn with a configuration file that sets certfile and keyfile is withheld", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}},
			python, []string{"python3.12", "/usr/local/bin/gunicorn", "-c", "gunicorn.conf.py", "app:app"}, 2, "/app",
			map[string]string{"app/gunicorn.conf.py": "bind = \"0.0.0.0:8443\"\nworker_class = \"uvicorn.workers.UvicornWorker\"\ncertfile = \"/certs/cert.pem\"\n"}, nil,
			nil, nil, []string{"start mode", "it was not applied: no command is suggested", "(not known: the setting certfile of the configuration file /app/gunicorn.conf.py)"}},
		{"apache2 with the environment read from the image", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}},
			"/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, 5, "",
			map[string]string{"image:etc/apache2/envvars": ": ${APACHE_RUN_USER:=daemon}\nexport APACHE_RUN_USER\nexport APACHE_RUN_GROUP=daemon\nexport APACHE_PID_FILE=/var/run/apache2$SUFFIX/apache2.pid\nexport APACHE_RUN_DIR=/var/run/apache2$SUFFIX\nexport APACHE_LOCK_DIR=/var/lock/apache2$SUFFIX\nexport APACHE_LOG_DIR=/var/log/apache2$SUFFIX\n"}, nil,
			[]string{"docker-php-entrypoint"}, []string{"env", "APACHE_RUN_USER=daemon", "APACHE_RUN_GROUP=daemon", "APACHE_PID_FILE=/var/run/apache2/apache2.pid", "APACHE_RUN_DIR=/var/run/apache2", "APACHE_LOCK_DIR=/var/lock/apache2", "APACHE_LOG_DIR=/var/log/apache2", "apache2", "-DONE_PROCESS", "-DFOREGROUND"},
			[]string{"start mode", "the 6 values of the environment were read from /etc/apache2/envvars of the image"}},
		{"apache2 with envvars only in the sysroot is not read from there", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}},
			"/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, 5, "",
			map[string]string{"sysroot:etc/apache2/envvars": "export APACHE_RUN_USER=daemon\n"}, nil,
			[]string{"docker-php-entrypoint"}, []string{"env", "APACHE_RUN_USER=www-data", "APACHE_RUN_GROUP=www-data", "APACHE_PID_FILE=/var/run/apache2/apache2.pid", "APACHE_RUN_DIR=/var/run/apache2", "APACHE_LOCK_DIR=/var/lock/apache2", "APACHE_LOG_DIR=/var/log/apache2", "apache2", "-DONE_PROCESS", "-DFOREGROUND"},
			[]string{"start mode", "assumed: /etc/apache2/envvars could not be read from the observed container"}},
		{"apache2 with envvars that exist and were not read", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}},
			"/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, 5, "",
			map[string]string{"unreadable:etc/apache2/envvars": ""}, nil,
			[]string{"docker-php-entrypoint"}, []string{"env", "APACHE_RUN_USER=www-data", "APACHE_RUN_GROUP=www-data", "APACHE_PID_FILE=/var/run/apache2/apache2.pid", "APACHE_RUN_DIR=/var/run/apache2", "APACHE_LOCK_DIR=/var/lock/apache2", "APACHE_LOG_DIR=/var/log/apache2", "apache2", "-DONE_PROCESS", "-DFOREGROUND"},
			[]string{"start mode", "assumed: /etc/apache2/envvars could not be read from the observed container"}},
		{"uwsgi with a configuration file is not rewritten", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"uwsgi", "--ini", "app.ini"}},
			"/usr/local/bin/uwsgi", []string{"uwsgi", "--ini", "app.ini"}, 3, "", nil, nil,
			nil, nil, []string{"start mode", "it was not applied: no command is suggested"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := replacedHarnessWith(t, tt.img, tt.program, tt.argv, tt.children, tt.cwd, tt.files)
			h.mustRun(0, append([]string{"convert"}, tt.args...)...)
			out := h.stdout.String()
			if tt.wantEntry == nil && tt.wantCmd == nil {
				if len(h.observed) != 1 {
					t.Fatalf("observations: %d, want 1\n%s", len(h.observed), out)
				}
			} else {
				if len(h.observed) != 2 {
					t.Fatalf("observations: %d, want 2\n%s", len(h.observed), out)
				}
				o := h.observed[1]
				var entry []string
				if o.Entrypoint != nil {
					entry = *o.Entrypoint
				}
				if tt.wantEntry != nil && !slices.Equal(entry, tt.wantEntry) || tt.wantEntry == nil && len(entry) != 0 {
					t.Errorf("the second observation ran the entrypoint %q, want %q", entry, tt.wantEntry)
				}
				if !slices.Equal(o.Cmd, tt.wantCmd) {
					t.Errorf("the second observation ran the command %q, want %q", o.Cmd, tt.wantCmd)
				}
			}
			for _, want := range tt.report {
				if !strings.Contains(out, want) {
					t.Errorf("the report lacks %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestStartModeReplacedCommandRows(t *testing.T) {
	djangoImg := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"python3", "manage.py", "runserver", "0.0.0.0:8000"}}
	gunicornImg := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "app.main:app"}}
	python := "/usr/local/bin/python3.12"
	djangoArgv := []string{"python3", "manage.py", "runserver", "0.0.0.0:8000"}
	gunicornArgv := []string{"gunicorn", "-b", "0.0.0.0:8000", "-k", "uvicorn.workers.UvicornWorker", "app.main:app"}
	djangoEntry := &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"python3"}, Cmd: []string{"manage.py", "runserver", "0.0.0.0:8000"}}
	otherEntry := &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"/entrypoint.sh"}, Cmd: []string{"manage.py", "runserver", "0.0.0.0:8000"}}
	tests := []struct {
		name    string
		img     *docker.ImageConfig
		program string
		argv    []string
		args    []string
		// want is the command of the second observation; nil: no second observation
		want []string
		// report are texts the report must have
		report []string
	}{
		{"django", djangoImg, python, djangoArgv, nil,
			[]string{"python3", "manage.py", "runserver", "0.0.0.0:8000", "--noreload"},
			[]string{"start mode", "REPLACES", "--noreload", "45078461680", "45079420874", "47304623700", "--command", "--no-hub"}},
		{"gunicorn with uvicorn workers", gunicornImg, python, gunicornArgv, nil,
			[]string{"uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "8000", "--workers", "1"},
			[]string{"start mode", "REPLACES", "uvicorn app.main:app --host 0.0.0.0 --port 8000 --workers 1", "44808943029", "45003684361", "45234242043", "47304623700"}},
		{"gunicorn started through python", gunicornImg, python, []string{"python3", "/usr/local/bin/gunicorn", "-b", "0.0.0.0:8000", "-k", "uvicorn.workers.UvicornWorker", "app.main:app"}, nil,
			[]string{"uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "8000", "--workers", "1"}, []string{"start mode", "REPLACES"}},
		{"the user command wins (django)", djangoImg, python, djangoArgv, []string{"--command", "web=python3 manage.py runserver 0.0.0.0:8000"},
			nil, []string{"start mode", "it was not applied: the service has a command"}},
		{"no hub (gunicorn)", gunicornImg, python, gunicornArgv, []string{"--no-hub"}, nil, nil},
		{"gunicorn with a worker class that is not uvicorn: nothing is built, and the report says so", gunicornImg, python,
			[]string{"gunicorn", "-b", "0.0.0.0:8000", "app:app"}, nil, nil,
			[]string{"start mode", "it was not applied: no command that runs it in one process can be built from the observed command line"}},
		{"django with an option the table does not know: nothing is built, and the report says so", djangoImg, python,
			[]string{"python3", "manage.py", "runserver", "0.0.0.0:8000", "--settings=x.y"}, nil, nil,
			[]string{"start mode", "it was not applied: no command is suggested: an option of the command line may hold a secret or is not known"}},
		{"django with the entrypoint python3 of the image: the command is what follows it", djangoEntry, python, djangoArgv, nil,
			[]string{"manage.py", "runserver", "0.0.0.0:8000", "--noreload"},
			[]string{"start mode", "REPLACES", "python3 manage.py runserver 0.0.0.0:8000 --noreload"}},
		{"django with an entrypoint that the command line does not start with", otherEntry, python, djangoArgv, nil, nil,
			[]string{"start mode", "it was not applied: the service has an entrypoint in its image (/entrypoint.sh)"}},
		{"django already without the reloader", djangoImg, python, []string{"python3", "manage.py", "runserver", "--noreload"}, nil, nil, nil},
		{"uvicorn with workers", djangoImg, "/usr/local/bin/python3.12", []string{"uvicorn", "app.main:app", "--workers", "2"}, nil,
			[]string{"uvicorn", "app.main:app", "--workers", "1"}, []string{"start mode", "REPLACES", "uvicorn app.main:app --workers 1"}},
		{"uvicorn with one worker is left alone", djangoImg, "/usr/local/bin/python3.12", []string{"uvicorn", "app.main:app", "--workers", "1"}, nil, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := replacedHarness(t, tt.img, tt.program, tt.argv)
			h.mustRun(0, append([]string{"convert"}, tt.args...)...)
			out := h.stdout.String()
			if tt.want == nil {
				if len(h.observed) != 1 {
					t.Fatalf("observations: %d, want 1", len(h.observed))
				}
				if len(tt.report) == 0 && strings.Contains(out, "start mode") {
					t.Errorf("the report has a start mode item:\n%s", out)
				}
			} else {
				if len(h.observed) != 2 {
					t.Fatalf("observations: %d, want 2", len(h.observed))
				}
				if !slices.Equal(h.observed[1].Cmd, tt.want) {
					t.Errorf("the second observation ran %q, want %q", h.observed[1].Cmd, tt.want)
				}
				// the package runs what the second observation saw
				m := h.plan.Services[0].Manifest
				full := append(slices.Clone(tt.img.Entrypoint), tt.want...)
				if len(m.Args) != len(full) || !slices.Equal(m.Args[1:], full[1:]) {
					t.Errorf("the package runs %q, want %q after the program", m.Args, full[1:])
				}
				if strings.Contains(out, "to run it in one process, try") {
					t.Errorf("the suggestion is still printed:\n%s", out)
				}
			}
			for _, want := range tt.report {
				if !strings.Contains(out, want) {
					t.Errorf("the report lacks %q:\n%s", want, out)
				}
			}
		})
	}
}

// The second observation of a start mode starts from the files of the user: what the first one
// wrote in the copy of a read-write bind is not there, and the stderr line says the extra time.
func TestStartModeSecondObservationGetsFreshBindCopies(t *testing.T) {
	h := httpdHarness(t, httpdImage())
	h.write("compose.yaml", "services:\n  web:\n    image: httpd:2.4\n    volumes:\n      - ./data:/data\n")
	h.write("data/seed", "x")
	inner := h.app.Observe
	var seen []bool
	h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
		host, _, _ := strings.Cut(o.Binds[0], ":")
		if _, err := os.Stat(filepath.Join(host, "written-by-the-first")); err == nil {
			seen = append(seen, true)
		} else {
			seen = append(seen, false)
		}
		if len(seen) == 1 {
			if err := os.WriteFile(filepath.Join(host, "written-by-the-first"), []byte("y"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return inner(ctx, o)
	}
	h.mustRun(0, "convert")
	if len(seen) != 2 || seen[0] || seen[1] {
		t.Errorf("the second observation saw the file of the first (seen %v)", seen)
	}
	if !strings.Contains(h.stderr.String(), "this adds one more observation of") {
		t.Errorf("stderr lacks the extra time:\n%s", h.stderr)
	}
}

// The report names the option that withheld the command, never its value, and says that the
// program has an option that starts several processes when no child process was seen.
func TestStartModeReportsTheOptionNotItsValue(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}}
	h := replacedHarnessWith(t, img, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg", "--secret-opt=hunter2"}, 0, "", haproxyFiles)
	h.mustRun(0, "convert")
	out := h.stdout.String()
	if !strings.Contains(out, "(not known: --secret-opt)") || strings.Contains(out, "not known: --secret-opt=") {
		t.Errorf("the item does not name the option alone:\n%s", out)
	}
	h = replacedHarnessWith(t, img, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "", haproxyFiles)
	h.mustRun(0, "convert")
	se := h.stderr.String()
	if !strings.Contains(se, "has an option that starts several processes (-W -db -f /c.cfg)") || strings.Contains(se, "was observed and started several processes") {
		t.Errorf("stderr for an option that starts processes:\n%s", se)
	}
	// with children seen, it is the observation that says so
	img = &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"uwsgi", "--http", ":8080", "--master", "--wsgi-file", "app.py"}}
	h = replacedHarnessWith(t, img, "/usr/local/bin/uwsgi", []string{"uwsgi", "--http", ":8080", "--master", "--wsgi-file", "app.py"}, 3, "", nil)
	h.mustRun(0, "convert")
	if se := h.stderr.String(); !strings.Contains(se, "uwsgi was observed and started several processes") {
		t.Errorf("stderr with children:\n%s", se)
	}
}

// sysrootReader does not read a file larger than the limit: the part that was read would be taken
// for the whole file
func TestSysrootReaderLimit(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "small"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "exact"), make([]byte, maxReadFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big"), make([]byte, maxReadFile+1), 0o644); err != nil {
		t.Fatal(err)
	}
	read := sysrootReader(dir)
	if d, ok := read("/small"); !ok || string(d) != "abc" {
		t.Errorf("small: %q, %v", d, ok)
	}
	if d, ok := read("/exact"); !ok || len(d) != maxReadFile {
		t.Errorf("exactly the limit: %d, %v", len(d), ok)
	}
	if d, ok := read("/big"); ok {
		t.Errorf("a file above the limit was read: %d bytes", len(d))
	}
	if _, ok := read("/missing"); ok {
		t.Errorf("a missing file was read")
	}
}

// only an entrypoint that a row replaces by name, and that is not the program of the row, is read;
// the places are those docker looks in: the file itself, relative to the working directory, or the
// PATH of the image in order
func TestEntrypointCandidates(t *testing.T) {
	cfg := func(wd string, env []string, e ...string) *docker.ImageConfig {
		return &docker.ImageConfig{WorkingDir: wd, Env: env, Entrypoint: e}
	}
	got := entrypointCandidates(cfg("", nil, "docker-entrypoint.sh"))
	want := []string{"/usr/local/sbin/docker-entrypoint.sh", "/usr/local/bin/docker-entrypoint.sh", "/usr/sbin/docker-entrypoint.sh", "/usr/bin/docker-entrypoint.sh", "/sbin/docker-entrypoint.sh", "/bin/docker-entrypoint.sh"}
	if !slices.Equal(got, want) {
		t.Errorf("default PATH: %q", got)
	}
	if got := entrypointCandidates(cfg("", []string{"A=1", "PATH=/opt/bin:/usr/bin", "B=2"}, "docker-entrypoint.sh")); !slices.Equal(got, []string{"/opt/bin/docker-entrypoint.sh", "/usr/bin/docker-entrypoint.sh"}) {
		t.Errorf("PATH of the image: %q", got)
	}
	if got := entrypointCandidates(cfg("/app", []string{"PATH=:/usr/bin"}, "docker-entrypoint.sh")); !slices.Equal(got, []string{"/app/docker-entrypoint.sh", "/usr/bin/docker-entrypoint.sh"}) {
		t.Errorf("an empty PATH entry is the working directory: %q", got)
	}
	if got := entrypointCandidates(cfg("", nil, "/opt/docker-entrypoint.sh")); !slices.Equal(got, []string{"/opt/docker-entrypoint.sh"}) {
		t.Errorf("absolute path: %q", got)
	}
	if got := entrypointCandidates(cfg("/app", nil, "./docker-entrypoint.sh")); !slices.Equal(got, []string{"/app/./docker-entrypoint.sh"}) {
		t.Errorf("relative path with a directory: %q", got)
	}
	if got := entrypointCandidates(cfg("", nil, "bin/docker-entrypoint.sh")); !slices.Equal(got, []string{"/bin/docker-entrypoint.sh"}) {
		t.Errorf("relative path, no working directory: %q", got)
	}
	// gunicorn is the program of its row: never read; a name no row replaces; arguments
	for _, e := range [][]string{nil, {"gunicorn"}, {"/my-entry.sh"}, {"docker-entrypoint.sh", "x"}} {
		if got := entrypointCandidates(cfg("", nil, e...)); len(got) != 0 {
			t.Errorf("%q: read %q", e, got)
		}
	}
	if got := entrypointCandidates(nil); got != nil {
		t.Errorf("no image: %q", got)
	}
	// the shell files of the rules are asked for as well
	if got := readFilesOf(cfg("", nil, "gunicorn")); !slices.Equal(got, []string{"/etc/apache2/envvars"}) {
		t.Errorf("readFilesOf: %q", got)
	}
}

// the script judged is the one docker runs: the first that exists; one that exists and could not
// be read is not replaced, and a later official script is not used in its place
func TestReplaceableEntrypointJudgesTheFirstExisting(t *testing.T) {
	img := &docker.ImageConfig{Env: []string{"PATH=/usr/bin:/usr/local/bin"}, Entrypoint: []string{"docker-entrypoint.sh"}}
	official := observe.ImageFile{Data: []byte(officialHaproxyEntrypoint)}
	user := observe.ImageFile{Data: []byte(userEntrypoint)}
	tests := []struct {
		name  string
		files map[string]observe.ImageFile
		want  string
	}{
		{"the first is the official one", map[string]observe.ImageFile{"/usr/bin/docker-entrypoint.sh": official, "/usr/local/bin/docker-entrypoint.sh": user}, ""},
		{"the first is a script of the user", map[string]observe.ImageFile{"/usr/bin/docker-entrypoint.sh": user, "/usr/local/bin/docker-entrypoint.sh": official}, "does more than start the program"},
		{"the first exists and was not read", map[string]observe.ImageFile{"/usr/bin/docker-entrypoint.sh": {Why: "it is not a regular file"}, "/usr/local/bin/docker-entrypoint.sh": official}, "exists and could not be read"},
		{"only the second exists", map[string]observe.ImageFile{"/usr/local/bin/docker-entrypoint.sh": official}, ""},
		{"none", nil, "was not found in the observed container (looked for in /usr/bin/docker-entrypoint.sh, /usr/local/bin/docker-entrypoint.sh)"},
	}
	for _, tt := range tests {
		got := replaceableEntrypoint(tt.files, img, "haproxy")
		if tt.want == "" && got != "" || tt.want != "" && !strings.Contains(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// the paths asked for are the ones written, not cleaned: the kernel resolves a link before a ..
func TestEntrypointCandidatesAreNotCleaned(t *testing.T) {
	cfg := &docker.ImageConfig{WorkingDir: "/app/sub", Entrypoint: []string{"../docker-entrypoint.sh"}}
	if got := entrypointCandidates(cfg); !slices.Equal(got, []string{"/app/sub/../docker-entrypoint.sh"}) {
		t.Errorf("relative with ..: %q", got)
	}
	cfg = &docker.ImageConfig{Entrypoint: []string{"/opt/../docker-entrypoint.sh"}}
	if got := entrypointCandidates(cfg); !slices.Equal(got, []string{"/opt/../docker-entrypoint.sh"}) {
		t.Errorf("absolute with ..: %q", got)
	}
}

// docker looks a bare entrypoint up as exec.LookPath does: a file without an execute bit is
// skipped and the next directory is tried; a path with a directory that has no execute bit is not
// run at all. A file that may exist (no answer) is said so.
func TestReplaceableEntrypointSkipsAFileWithoutAnExecuteBit(t *testing.T) {
	official := observe.ImageFile{Data: []byte(officialHaproxyEntrypoint)}
	userNoExec := observe.ImageFile{Data: []byte(userEntrypoint), NotExecutable: true}
	bare := &docker.ImageConfig{Entrypoint: []string{"docker-entrypoint.sh"}}
	if why := replaceableEntrypoint(map[string]observe.ImageFile{"/usr/local/bin/docker-entrypoint.sh": userNoExec, "/usr/bin/docker-entrypoint.sh": official}, bare, "haproxy"); why != "" {
		t.Errorf("a script without the bit in front of the official one is judged: %q", why)
	}
	// the first one has the bit and does more: it is the one docker runs
	user := observe.ImageFile{Data: []byte(userEntrypoint)}
	noexecOfficial := observe.ImageFile{Data: []byte(officialHaproxyEntrypoint), NotExecutable: true}
	if why := replaceableEntrypoint(map[string]observe.ImageFile{"/usr/local/bin/docker-entrypoint.sh": noexecOfficial, "/usr/bin/docker-entrypoint.sh": user}, bare, "haproxy"); !strings.Contains(why, "does more than start the program") {
		t.Errorf("the official one without the bit is judged instead of the user script docker runs: %q", why)
	}
	// only files without the bit: nothing runs, nothing is replaced, and the text says it
	if why := replaceableEntrypoint(map[string]observe.ImageFile{"/usr/local/bin/docker-entrypoint.sh": noexecOfficial}, bare, "haproxy"); !strings.Contains(why, "without an execute bit were skipped") {
		t.Errorf("only a file without the bit: %q", why)
	}
	withDir := &docker.ImageConfig{WorkingDir: "/app", Entrypoint: []string{"./docker-entrypoint.sh"}}
	if why := replaceableEntrypoint(map[string]observe.ImageFile{"/app/./docker-entrypoint.sh": noexecOfficial}, withDir, "haproxy"); !strings.Contains(why, "has no execute bit") {
		t.Errorf("a path with a directory and no bit: %q", why)
	}
	maybe := observe.ImageFile{Why: "it could not be asked for within 5s", Maybe: true}
	if why := replaceableEntrypoint(map[string]observe.ImageFile{"/usr/local/sbin/docker-entrypoint.sh": maybe}, bare, "haproxy"); !strings.Contains(why, "may exist and could not be asked for") || strings.Contains(why, "exists and could not be read") {
		t.Errorf("no answer: %q", why)
	}
}
