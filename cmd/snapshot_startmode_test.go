package cmd

import (
	"fmt"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// Snapshots of the start mode: the rows of TestStartModeReplacesEntrypointsAndRewritesOptions and
// TestStartModeReplacedCommandRows (the data is copied, the checks of the text are the golden files),
// and the httpd cases of the first tests of startmode_test.go.

func TestSnapshotStartModeEntrypointsAndOptions(t *testing.T) {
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
			[]string{"start mode", "REPLACES the command", "dropped: --concurrency -c -P", "set: --pool solo"}},
		{"celery worker with a pool of its own is rewritten to solo", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "worker", "-P", "prefork", "-c", "2", "-l", "info"}},
			python, []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker", "-P", "prefork", "-c", "2", "-l", "info"}, 2, "", nil, nil,
			nil, []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker", "-l", "info", "--pool", "solo"},
			[]string{"start mode", "REPLACES the command"}},
		{"celery worker with an option the row does not know is withheld", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "worker", "--autoscale=4,1"}},
			python, []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker", "--autoscale=4,1"}, 4, "", nil, nil,
			nil, nil, []string{"start mode", "it was not applied: no command is suggested", "(not known: --autoscale)"}},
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
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := replacedHarnessWith(t, tt.img, tt.program, tt.argv, tt.children, tt.cwd, tt.files)
			h.snapshot(t, fmt.Sprintf("startmode-entry-%02d-%s", i, slug(tt.name)), 0, append([]string{"convert"}, tt.args...), h.hubSections)
		})
	}
}

func TestSnapshotStartModeReplacedCommandRows(t *testing.T) {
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
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := replacedHarness(t, tt.img, tt.program, tt.argv)
			h.snapshot(t, fmt.Sprintf("startmode-replaced-%02d-%s", i, slug(tt.name)), 0, append([]string{"convert"}, tt.args...), h.hubSections)
		})
	}
}

func TestSnapshotStartModeHttpd(t *testing.T) {
	entry := httpdImage()
	entry.Entrypoint = []string{"/entrypoint.sh"}
	for _, tc := range []struct {
		name string
		img  *docker.ImageConfig
		args []string
	}{
		{"table argument", httpdImage(), nil},
		{"command of the user wins", httpdImage(), []string{"--command", "web=httpd -DFOREGROUND"}},
		{"no hub", httpdImage(), []string{"--no-hub"}},
		{"entrypoint is not measured", entry, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := httpdHarness(t, tc.img)
			h.snapshot(t, "startmode-httpd-"+slug(tc.name), 0, append([]string{"convert"}, tc.args...), h.hubSections)
		})
	}
}
