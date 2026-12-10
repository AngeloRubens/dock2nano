package trace

import (
	"strings"
	"testing"
)

// on the command line an option of gunicorn that the code does not know withholds
// the command (--certfile), but the same setting in the configuration file is dropped and a plain
// HTTP command is built: the service moves from HTTPS to HTTP.
func TestGunicornConfUnknownSettingWithholds(t *testing.T) {
	files := map[string]string{
		"/app/gunicorn.conf.py": "bind = \"0.0.0.0:8443\"\nworker_class = \"uvicorn.workers.UvicornWorker\"\ncertfile = \"/certs/cert.pem\"\nkeyfile = \"/certs/key.pem\"\n",
	}
	read := func(p string) ([]byte, bool) { d, ok := files[p]; return []byte(d), ok }
	// the command line form is withheld
	cli, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "--certfile", "/certs/cert.pem", "app:app"}, "/app", nil)
	if len(cli.Command) != 0 {
		t.Fatalf("precondition: the command line form is built: %q", cli.Command)
	}
	adv, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
	if len(adv.Command) != 0 {
		t.Errorf("certfile and keyfile of the configuration file are dropped and a command is built: %q", adv.Command)
	}
}

func TestReadGunicornConfNamesWhatItDoesNotKnow(t *testing.T) {
	tests := []struct {
		name, src string
		want      []string
	}{
		{"known and harmless settings", "import multiprocessing\nfrom os import environ\nbind = \"0.0.0.0:8000\"\nworkers = multiprocessing.cpu_count() * 2\nthreads = 2\ntimeout = 30\nloglevel = 'info'\naccesslog = \"-\"\nerrorlog = \"-\"\ncapture_output = True\npreload_app = True\nworker_class = \"sync\"\nworker_tmp_dir = \"/dev/shm\"\n", nil},
		{"certfile and keyfile", "certfile = \"/c.pem\"\nkeyfile = \"/k.pem\"\nbind = \"0.0.0.0:8443\"\n", []string{"the setting certfile", "the setting keyfile"}},
		{"raw_env pythonpath forwarded_allow_ips", "raw_env = [\"A=1\"]\npythonpath = \"/x\"\nforwarded_allow_ips = \"*\"\n", []string{"the setting raw_env", "the setting pythonpath", "the setting forwarded_allow_ips"}},
		{"a hook", "def on_starting(server):\n    print('x')\n\nbind = \"0.0.0.0:80\"\n", []string{"the statement def"}},
		{"a condition", "import os\nif os.environ.get('X'):\n    bind = \"0.0.0.0:81\"\n", []string{"the statement if"}},
		{"a call", "print('x')\n", []string{"the statement print"}},
		{"a second statement after a semicolon", "bind = \"0.0.0.0:80\"; certfile = \"/c\"\nworkers = 2; daemon = True\n", []string{"a line with ; after bind", "a line with ; after workers"}},
		{"a variable of the user", "cores = 4\n", []string{"the setting cores"}},
		{"indented lines belong to the statement before", "bind = [\n    \"0.0.0.0:80\",\n]\nworkers = 2\n", nil},
		{"a comment and blank lines", "# certfile = \"x\"\n\n   # indented comment\n", nil},
	}
	for _, tt := range tests {
		_, got := ReadGunicornConf(tt.src)
		if len(got) != len(tt.want) {
			t.Errorf("%s: unknown = %q, want %q", tt.name, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("%s: unknown = %q, want %q", tt.name, got, tt.want)
				break
			}
		}
	}
}

// a setting the code does not know withholds the command and the item names it, with the file
func TestGunicornConfUnknownSettingNamed(t *testing.T) {
	files := map[string]string{"/app/gunicorn.conf.py": "worker_class = \"uvicorn.workers.UvicornWorker\"\nraw_env = [\"X=secret\"]\n"}
	read := func(p string) ([]byte, bool) { d, ok := files[p]; return []byte(d), ok }
	adv, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
	if !adv.Withheld || adv.Unknown != "the setting raw_env of the configuration file /app/gunicorn.conf.py" {
		t.Errorf("withheld = %v, unknown = %q", adv.Withheld, adv.Unknown)
	}
	if got := WithheldWith(adv.Unknown); !strings.Contains(got, "(not known: the setting raw_env") || strings.Contains(got, "X=secret") {
		t.Errorf("WithheldWith = %q", got)
	}
	// harmless settings do not withhold
	files["/app/gunicorn.conf.py"] = "worker_class = \"uvicorn.workers.UvicornWorker\"\nworkers = 3\nloglevel = \"debug\"\n"
	adv, _ = SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
	if adv.Withheld || len(adv.Command) == 0 {
		t.Errorf("harmless settings: %+v", adv)
	}
}

// an explicit -c that cannot be read is said, not silently skipped
func TestGunicornConfUnreadableIsSaid(t *testing.T) {
	read := func(string) ([]byte, bool) { return nil, false }
	adv, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "/etc/g.py", "app:app"}, "/app", read)
	if !strings.Contains(adv.Reason, "/etc/g.py could not be read") {
		t.Errorf("reason = %q", adv.Reason)
	}
	// the default file that is missing is not worth a word
	adv, _ = SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "app:app"}, "/app", read)
	if strings.Contains(adv.Reason, "could not be read") {
		t.Errorf("default file: %q", adv.Reason)
	}
}

// the report names the option, never the value
func TestWithheldNamesTheOption(t *testing.T) {
	tests := []struct {
		name    string
		program string
		argv    []string
		want    string
	}{
		{"uvicorn", "/usr/local/bin/python3", []string{"uvicorn", "app:app", "--workers", "2", "--ssl-keyfile-password=hunter2"}, "--ssl-keyfile-password"},
		{"gunicorn", "/usr/local/bin/python3", []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "--certfile", "hunter2", "app:app"}, "--certfile"},
		{"django", "/usr/local/bin/python3", []string{"python3", "manage.py", "runserver", "--settings=hunter2"}, "--settings"},
		{"apache2", "/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND", "-c", "SetEnv P hunter2"}, "arguments other than -DFOREGROUND"},
	}
	for _, tt := range tests {
		adv, ok := SingleProcess(tt.program, tt.argv)
		if !ok || !adv.Withheld || adv.Unknown != tt.want {
			t.Errorf("%s: ok %v, withheld %v, unknown %q; want %q", tt.name, ok, adv.Withheld, adv.Unknown, tt.want)
		}
		if strings.Contains(WithheldWith(adv.Unknown), "hunter2") {
			t.Errorf("%s: the value is in the text", tt.name)
		}
	}
	if WithheldWith("") != WithheldText {
		t.Errorf("WithheldWith of nothing: %q", WithheldWith(""))
	}
}
