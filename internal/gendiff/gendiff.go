// Package gendiff makes random inputs for the differential tests of the review.
package gendiff

import (
	"math/rand/v2"
	"strings"
)

func Pick(r *rand.Rand, s []string) string { return s[r.IntN(len(s))] }

var heads = [][]string{
	{"gunicorn"}, {"/usr/local/bin/gunicorn"}, {"uvicorn"}, {"/usr/bin/uvicorn"}, {"django-admin"},
	{"python", "manage.py"}, {"python3", "/app/manage.py"}, {"python3.12", "-u", "manage.py"},
	{"python", "-m", "gunicorn"}, {"python", "-m", "uvicorn"}, {"python", "-m", "django"},
	{"python", "-W", "ignore", "-m", "gunicorn"}, {"/usr/local/bin/python3", "/usr/local/bin/gunicorn"},
	{"/usr/local/bin/python3", "/usr/local/bin/uvicorn"}, {"pypy", "manage.py"}, {"node", "manage.py"},
	{"python", "-m"}, {"python", "-c"}, {"python", "-X"}, {"python"}, {}, {"apache2"}, {"haproxy", "-W"},
}

var toks = []string{
	"-m", "-c", "-W", "-X", "-u", "--", "-", "", "django", "uvicorn", "gunicorn", "manage.py",
	"runserver", "runserver", "--noreload", "--insecure", "0.0.0.0:8000", "8000", "[::]:80", "-6", "--settings=hunter2",
	"--reload", "--reload=1", "--reload-dir", "src", "--reload-delay=1", "--workers", "--workers", "--workers=2", "--workers=1",
	"1", "4", "two", "-1", "+3", "--factory", "--factory=1", "--backlog", "--backlog=5", "--backlog=x", "--host", "--host=0.0.0.0",
	"--port", "--port=1", "app:app", "app:app", "app:app", "app:create()", "main:app", "--header", "x:y",
	"-k", "-kuvicorn.workers.UvicornWorker", "-k=uvicorn.workers.UvicornH11Worker", "uvicorn.workers.UvicornWorker",
	"uvicorn.workers.UvicornWorker", "uvicorn_worker.UvicornH11Worker", "sync", "--worker-class=uvicorn_worker.UvicornWorker",
	"--worker-class", "-b", "--bind", "--bind=:81", ":80", "unix:/x", "fd://3", "/s", "a:b:c", ":0", ":99999", "[::1]", "[::1]:9",
	"127.0.0.1:9000", "localhost", "-b=:81", "-b:82", "--chdir", "--chdir=/srv", "--chdir=.", "--chdir=", ".", "/app", "/srv", "..",
	"-c", "--config", "--config=g.py", "-cg.py", "python:conf", "file:gunicorn.conf.py", "file:", "gunicorn.conf.py", "g.py",
	"$X.py", "a:b.py", "missing.py", "dir", "big.py", "out.py", "/srv/c.py", "-e", "A=hunter2", "--preload", "--preload=1",
	"--daemon", "-z", "--certfile", "--certfile=hunter2", "secret", "-w", "-w4", "--user=x", "-uroot", "--timeout", "30",
}

func Argv(r *rand.Rand) []string {
	var a []string
	if r.IntN(20) != 0 {
		a = append(a, heads[r.IntN(len(heads))]...)
	}
	n := r.IntN(7)
	if r.IntN(2) == 0 && len(a) > 0 {
		// a command that reaches the deep paths
		switch {
		case strings.Contains(a[len(a)-1], "gunicorn"):
			a = append(a, "-k", "uvicorn.workers.UvicornWorker", "app:app")
			n = r.IntN(4)
		case strings.Contains(a[len(a)-1], "uvicorn"):
			a = append(a, "app:app", "--workers", "4")
			n = r.IntN(4)
		case strings.Contains(a[len(a)-1], "manage"), strings.Contains(a[len(a)-1], "django"):
			a = append(a, "runserver")
			n = r.IntN(3)
		}
	}
	for range n {
		a = append(a, Pick(r, toks))
	}
	return a
}

var programs = []string{"/usr/local/bin/python3", "/usr/local/bin/python3.12", "/usr/local/bin/gunicorn", "/usr/local/bin/uvicorn", "/usr/bin/node", "", "python", "/usr/sbin/apache2", "/usr/sbin/haproxy"}

func Program(r *rand.Rand) string { return Pick(r, programs) }

var envs = []string{
	"GUNICORN_CMD_ARGS=", "GUNICORN_CMD_ARGS=--x", "GUNICORN_CMD_ARGS", "UVICORN_X=", "UVICORN_X=1", "UVICORN_WORKERS=2",
	"UVICORN_NOEQ", "UVICORN_=1", "PORT=", "PORT=abc", "PORT=0", "PORT=5000", "PORT=6000", "PORT=65536", "PORT=65535", "PORT=08",
	"PORT=+8", "PORT=-1", "PORT= 80", "PORT", "WEB_CONCURRENCY=", "WEB_CONCURRENCY=4", "A=b", "=x", "",
}

func Env(r *rand.Rand) []string {
	if r.IntN(3) == 0 {
		return nil
	}
	e := []string{}
	for range r.IntN(4) {
		e = append(e, Pick(r, envs))
	}
	return e
}

var cwds = []string{"", "/", "/app", "/app", "/app", "app", "/app/", "/app/../app", "/srv", "."}

func Cwd(r *rand.Rand) string { return Pick(r, cwds) }

var lines = []string{
	"worker_class = \"uvicorn.workers.UvicornWorker\"", "worker_class = \"uvicorn.workers.UvicornWorker\"", "worker_class = 'sync'",
	"bind = \"0.0.0.0:9000\"", "bind = ':81'", "bind = 'unix:/run/s'", "bind = ['0.0.0.0:80']", "bind = ['0.0.0.0:80', ':81']",
	"bind = ''", "bind = os.environ.get('B')", "wsgi_app = 'main:app'", "wsgi_app = 'x()'", "chdir = '/app'", "chdir = '/srv'",
	"chdir = '.'", "chdir = ''", "workers = 4", "workers = multiprocessing.cpu_count() * 2 + 1", "certfile = '/c'", "raw_env = ['A=1']",
	"import os", "import multiprocessing", "from os import environ", "from x import certfile", "from builtins import exec as int",
	"def on_starting(s):", "    pass", "if True:", "  x = 1", "# coding: utf-7", "# c", "a = 1; b = 2", "\"\"\"doc", "\"\"\"",
	"x = (", ")", "workers = 2 \\", "bind =\\", "  \fworkers = 2", "workers = (a := 1)", "proc_name = 'a;b#c'", "", "\x00",
}

var pieces = []string{"a", "bind", "=", "'", "\"", "\"\"\"", "'''", "(", ")", "[", "]", "{", "}", ",", ";", "#", "\\", "\n", "\r", "\f", " ", "\t", ".", ":", "f", "r", "int", "os", "getenv", "import ", "from ", " as ", "*", "0.0.0.0:80", "uvicorn.workers.UvicornWorker", "worker_class", "chdir", "wsgi_app", "\x00", "coding:", "<", "!", "==", "exec", "lambda", "é"}

func Conf(r *rand.Rand) string {
	var b strings.Builder
	if r.IntN(5) == 0 {
		for range r.IntN(20) {
			b.WriteString(Pick(r, pieces))
		}
		return b.String()
	}
	for range r.IntN(6) {
		b.WriteString(Pick(r, lines))
		b.WriteString(Pick(r, []string{"\n", "\n", "\n", "\r\n", "\r", ""}))
	}
	return b.String()
}
