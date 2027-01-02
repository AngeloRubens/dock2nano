package cmd

import (
	"fmt"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// Snapshots of the start mode: the rows of TestStartModeReplacesEntrypointsAndRewritesOptions and
// TestStartModeReplacedCommandRows (the scenarios are the same, the golden files replace the checks of the text),
// and the httpd cases of the first tests of startmode_test.go.

func TestSnapshotStartModeEntrypointsAndOptions(t *testing.T) {
	python := "/usr/local/bin/python3.12"
	tests := []struct {
		name     string
		img      *docker.ImageConfig
		program  string
		argv     []string
		children int
		cwd      string
		files    map[string]string
		args     []string
	}{
		{"gunicorn as the entrypoint", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8000", "app:app"}}, python, []string{"python3.12", "/usr/local/bin/gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8000", "app:app"}, 2, "", nil, nil},
		{"gunicorn with a configuration file", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}}, python, []string{"python3.12", "/usr/local/bin/gunicorn", "-c", "gunicorn.conf.py", "app:app"}, 2, "/app", map[string]string{"app/gunicorn.conf.py": "bind = \"0.0.0.0:8000\"\nworkers = 3\nworker_class = \"uvicorn.workers.UvicornWorker\"\n"}, nil},
		{"gunicorn with a configuration file that has a sync worker", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}}, python, []string{"python3.12", "/usr/local/bin/gunicorn", "-c", "gunicorn.conf.py", "app:app"}, 2, "/app", map[string]string{"app/gunicorn.conf.py": "workers = 3\n"}, nil},
		{"haproxy with the entrypoint script of the official image", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/usr/local/etc/haproxy/haproxy.cfg"}}, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/usr/local/etc/haproxy/haproxy.cfg"}, 0, "", haproxyFiles, nil},
		{"haproxy with the entrypoint script of the official image given by its path", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"/usr/local/bin/docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}}, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "", haproxyFiles, nil},
		{"haproxy with an entrypoint script that is not in the copy of the image is not replaced", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}}, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "", nil, nil},
		{"haproxy with an entrypoint script that has arguments is not replaced", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh", "--extra"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}}, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "", haproxyFiles, nil},
		{"haproxy with an entrypoint script of the user that has the same name and does more", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}}, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "", map[string]string{"usr/local/bin/docker-entrypoint.sh": "#!/bin/sh\nset -e\nchown haproxy /data\nexec \"$@\"\n"}, nil},
		{"haproxy with an entrypoint script of the user is not replaced", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"/my-entry.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}}, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}, 0, "", haproxyFiles, nil},
		{"haproxy with an option the row does not know", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}}, "/usr/local/sbin/haproxy", []string{"haproxy", "-W", "-db", "-f", "/c.cfg", "-S", "/run/m.sock"}, 0, "", haproxyFiles, nil},
		{"haproxy without -W is left alone", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"haproxy", "-db", "-f", "/c.cfg"}}, "/usr/local/sbin/haproxy", []string{"haproxy", "-db", "-f", "/c.cfg"}, 0, "", nil, nil},
		{"apache2 of the php image: the entrypoint stays and receives the command", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}}, "/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, 5, "", nil, nil},
		{"puma run by ruby: the script has the row", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"puma", "-w", "2", "-t", "2:4", "-b", "tcp://0.0.0.0:9292", "config.ru"}}, "/usr/local/bin/ruby", []string{"ruby", "/usr/local/bundle/bin/puma", "-w", "2", "-t", "2:4", "-b", "tcp://0.0.0.0:9292", "config.ru"}, 2, "", nil, nil},
		{"puma with a configuration file keeps it and gets -w 0", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"puma", "-C", "puma.rb", "config.ru"}}, "/usr/local/bin/ruby", []string{"ruby", "/usr/local/bundle/bin/puma", "-C", "puma.rb", "config.ru"}, 2, "", nil, nil},
		{"puma with the long form of the configuration file", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"puma", "--config", "config/puma.rb"}}, "/usr/local/bin/ruby", []string{"ruby", "/usr/local/bundle/bin/puma", "--config", "config/puma.rb"}, 2, "", nil, nil},
		{"celery worker run by python gets the solo pool", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "worker", "--loglevel=info", "--concurrency=4"}}, python, []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker", "--loglevel=info", "--concurrency=4"}, 4, "", nil, nil},
		{"celery worker with a pool of its own is rewritten to solo", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "worker", "-P", "prefork", "-c", "2", "-l", "info"}}, python, []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker", "-P", "prefork", "-c", "2", "-l", "info"}, 2, "", nil, nil},
		{"celery worker with an option the row does not know is withheld", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"celery", "-A", "tasks", "worker", "--autoscale=4,1"}}, python, []string{"python3.12", "/usr/local/bin/celery", "-A", "tasks", "worker", "--autoscale=4,1"}, 4, "", nil, nil},
		{"uwsgi in the command", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"uwsgi", "--http", "0.0.0.0:8080", "--master", "--processes", "2", "--wsgi-file", "app.py"}}, "/usr/local/bin/uwsgi", []string{"uwsgi", "--http", "0.0.0.0:8080", "--master", "--processes", "2", "--wsgi-file", "app.py"}, 3, "", nil, nil},
		{"gunicorn with a configuration file that sets certfile and keyfile is withheld", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}}, python, []string{"python3.12", "/usr/local/bin/gunicorn", "-c", "gunicorn.conf.py", "app:app"}, 2, "/app", map[string]string{"app/gunicorn.conf.py": "bind = \"0.0.0.0:8443\"\nworker_class = \"uvicorn.workers.UvicornWorker\"\ncertfile = \"/certs/cert.pem\"\n"}, nil},
		{"apache2 with the environment read from the image", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}}, "/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, 5, "", map[string]string{"image:etc/apache2/envvars": ": ${APACHE_RUN_USER:=daemon}\nexport APACHE_RUN_USER\nexport APACHE_RUN_GROUP=daemon\nexport APACHE_PID_FILE=/var/run/apache2$SUFFIX/apache2.pid\nexport APACHE_RUN_DIR=/var/run/apache2$SUFFIX\nexport APACHE_LOCK_DIR=/var/lock/apache2$SUFFIX\nexport APACHE_LOG_DIR=/var/log/apache2$SUFFIX\n"}, nil},
		{"apache2 with envvars only in the sysroot is not read from there", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}}, "/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, 5, "", map[string]string{"sysroot:etc/apache2/envvars": "export APACHE_RUN_USER=daemon\n"}, nil},
		{"apache2 with envvars that exist and were not read", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}}, "/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, 5, "", map[string]string{"unreadable:etc/apache2/envvars": ""}, nil},
		{"uwsgi with a configuration file is not rewritten", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"uwsgi", "--ini", "app.ini"}}, "/usr/local/bin/uwsgi", []string{"uwsgi", "--ini", "app.ini"}, 3, "", nil, nil},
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
	}{
		{"django", djangoImg, python, djangoArgv, nil},
		{"gunicorn with uvicorn workers", gunicornImg, python, gunicornArgv, nil},
		{"gunicorn started through python", gunicornImg, python, []string{"python3", "/usr/local/bin/gunicorn", "-b", "0.0.0.0:8000", "-k", "uvicorn.workers.UvicornWorker", "app.main:app"}, nil},
		{"the user command wins (django)", djangoImg, python, djangoArgv, []string{"--command", "web=python3 manage.py runserver 0.0.0.0:8000"}},
		{"no hub (gunicorn)", gunicornImg, python, gunicornArgv, []string{"--no-hub"}},
		{"gunicorn with a worker class that is not uvicorn: nothing is built, and the report says so", gunicornImg, python, []string{"gunicorn", "-b", "0.0.0.0:8000", "app:app"}, nil},
		{"django with an option the table does not know: nothing is built, and the report says so", djangoImg, python, []string{"python3", "manage.py", "runserver", "0.0.0.0:8000", "--settings=x.y"}, nil},
		{"django with the entrypoint python3 of the image: the command is what follows it", djangoEntry, python, djangoArgv, nil},
		{"django with an entrypoint that the command line does not start with", otherEntry, python, djangoArgv, nil},
		{"django already without the reloader", djangoImg, python, []string{"python3", "manage.py", "runserver", "--noreload"}, nil},
		{"uvicorn with workers", djangoImg, "/usr/local/bin/python3.12", []string{"uvicorn", "app.main:app", "--workers", "2"}, nil},
		{"uvicorn with one worker is left alone", djangoImg, "/usr/local/bin/python3.12", []string{"uvicorn", "app.main:app", "--workers", "1"}, nil},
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
