package gen

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// The branches of the suggestion for django, uvicorn and gunicorn that TestSnapshotProcessesItem*
// do not reach: the ways a server is launched, the options that already keep one process, the
// options and the binds that withhold the command. One file holds the item of every case, so that
// step 7 of interfaccia-specializzazioni.md can show that it changes nothing.
func TestSnapshotProcessesItemServerBranches(t *testing.T) {
	py := "/usr/local/bin/python3"
	uv := func(more ...string) []string {
		return append([]string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker"}, more...)
	}
	cases := []struct {
		program string
		argv    string
		words   []string
	}{
		{program: py, argv: "django-admin runserver"},
		{program: py, argv: "python -m django runserver 8000"},
		{program: py, argv: "python -W ignore -X dev -u manage.py runserver"},
		{program: py, argv: "python -m uvicorn app:app --workers=2"},
		{program: py, argv: "python -m gunicorn -k uvicorn.workers.UvicornWorker app:app"},
		{program: py, argv: "python -m pip install x"},
		{program: py, argv: "python -m"},
		{program: py, argv: "python -c pass"},
		{program: py, argv: "python - manage.py runserver"},
		{program: py, argv: "python -- manage.py runserver"},
		{program: py, argv: "python other.py"},
		{program: py, argv: "python -u"},
		{program: "/usr/bin/node", argv: "node manage.py runserver"},
		{program: py, argv: "python manage.py migrate"},
		{program: py, argv: "python manage.py"},
		{program: py, argv: "python manage.py runserver -- x"},
		{program: py, argv: "python manage.py runserver 0.0.0.0:80 1.2.3.4:81"},
		{program: py, argv: "python manage.py runserver --nothreading -6 [::]:80"},
		{program: py, argv: "python manage.py runserver -vhunter2"},
		{program: py, argv: "uvicorn app:app --reload --reload-dir src --reload-delay=1"},
		{program: py, argv: "uvicorn app:app --workers"},
		{program: py, argv: "uvicorn app:app --workers two"},
		{program: py, argv: "uvicorn app:app --workers 4 --workers 1"},
		{program: py, argv: "uvicorn --workers 1 app:app --workers 4"},
		{program: py, argv: "uvicorn app:app --workers 4 --factory --backlog 100 --limit-concurrency=5"},
		{program: py, argv: "uvicorn app:app --workers 4 --backlog hunter2"},
		{program: py, argv: "uvicorn app:app --workers 4 --backlog"},
		{program: py, argv: "uvicorn app:app --workers 4 --host=0.0.0.0 --port"},
		{program: py, argv: "uvicorn app:app other:app --workers 4"},
		{program: py, words: []string{"gunicorn", "-kuvicorn.workers.UvicornH11Worker", "-b=[::1]:81", "app:app"}},
		{program: py, words: []string{"gunicorn", "--worker-class=uvicorn_worker.UvicornWorker", "--preload", "-b", "localhost", "app:app"}},
		{program: py, words: uv("-b", "unix:/run/g.sock", "app:app")},
		{program: py, words: uv("-b", "fd://3", "app:app")},
		{program: py, words: uv("-b", "/run/g.sock", "app:app")},
		{program: py, words: uv("-b", "a:b:c", "app:app")},
		{program: py, words: uv("-b", ":0", "app:app")},
		{program: py, words: uv("-b", ":80", "-b", ":81", "app:app")},
		{program: py, words: uv("-b")},
		{program: py, words: uv("--user", "hunter2", "app:app")},
		{program: py, words: uv("--certfile=hunter2", "app:app")},
		{program: py, words: uv("-z", "app:app")},
		{program: py, words: uv("app:create()")},
		{program: py, words: uv()},
		{program: py, words: uv("-c", "python:conf", "app:app")},
	}
	var b strings.Builder
	for _, c := range cases {
		argv := c.words
		if argv == nil {
			argv = strings.Fields(c.argv)
		}
		in := processesInput(t, c.program, argv)
		b.WriteString("=== " + strings.Join(argv, " ") + " ===\n")
		b.WriteString(goldenJSON(itemsOf(mustGen(t, in), "web", plan.Unsupported, "processes")))
		b.WriteString("\n")
	}
	checkGolden(t, "server-branches", b.String())
}
