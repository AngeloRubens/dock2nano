package trace

import (
	"slices"
	"testing"
)

func TestParseGunicornConf(t *testing.T) {
	src := "import multiprocessing\nbind = \"0.0.0.0:9000\"  # the port\nworkers = multiprocessing.cpu_count()\nworker_class = 'uvicorn.workers.UvicornWorker'\n    chdir = \"/indented\"\nwsgi_app = os.environ['APP']\n"
	got := ParseGunicornConf(src)
	if got["bind"] != "0.0.0.0:9000" || got["worker_class"] != "uvicorn.workers.UvicornWorker" {
		t.Errorf("got %v", got)
	}
	if _, ok := got["chdir"]; ok {
		t.Errorf("an indented line was read: %v", got)
	}
	if _, ok := got["wsgi_app"]; ok {
		t.Errorf("an environment lookup was read: %v", got)
	}
	if g := ParseGunicornConf("bind = ['0.0.0.0:80', '[::]:80']\n"); g["bind"] != "0.0.0.0:80" {
		t.Errorf("list: %v", g)
	}
	if g := ParseGunicornConf("bind = \"a\"\nbind = host()\n"); len(g) != 0 {
		t.Errorf("a later assignment that is not text must erase the setting: %v", g)
	}
}

func TestGunicornConfigFileSettings(t *testing.T) {
	files := map[string]string{
		"/app/gunicorn.conf.py": "bind = \"0.0.0.0:9000\"\nworker_class = \"uvicorn.workers.UvicornWorker\"\nworkers = 4\n",
		"/etc/g.py":             "worker_class = \"sync\"\n",
	}
	read := func(p string) ([]byte, bool) { d, ok := files[p]; return []byte(d), ok }
	argv := []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}
	adv, ok := SingleProcessIn("/usr/local/bin/python3", argv, "/app", read)
	want := []string{"uvicorn", "app:app", "--host", "0.0.0.0", "--port", "9000", "--workers", "1"}
	if !ok || !slices.Equal(adv.Command, want) {
		t.Fatalf("command %q, %v; want %q", adv.Command, ok, want)
	}
	// the default file of the working directory is read without -c
	adv, _ = SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "app:app"}, "/app", read)
	if !slices.Equal(adv.Command, want) {
		t.Errorf("default file: %q", adv.Command)
	}
	// the command line wins over the file
	adv, _ = SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-b", "0.0.0.0:7000", "app:app"}, "/app", read)
	if !slices.Contains(adv.Command, "7000") {
		t.Errorf("command line bind: %q", adv.Command)
	}
	// a sync worker in the file has no command
	adv, ok = SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "/etc/g.py", "app:app"}, "/app", read)
	if !ok || len(adv.Command) != 0 {
		t.Errorf("sync: %q, %v", adv.Command, ok)
	}
	// no reader: nothing is read, as SingleProcess did
	adv, _ = SingleProcessIn("/usr/local/bin/python3", argv, "/app", nil)
	if len(adv.Command) != 0 {
		t.Errorf("no reader: %q", adv.Command)
	}
}
