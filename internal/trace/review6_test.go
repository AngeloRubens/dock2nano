package trace

import (
	"slices"
	"testing"
)

// gunicorn takes its settings from the names of the module of the
// configuration file (vars of the module), and a from-import binds names in it: these files set
// certfile and keyfile (HTTPS) through an import, ReadGunicornConf skips every import line, and the
// command is built as plain HTTP with the setting dropped without a word.
func TestGunicornConfSettingSetByAnImport(t *testing.T) {
	for _, c := range []struct{ name, src string }{
		{"star import", "from tls_settings import *\n"},
		{"named import", "from tls_settings import certfile, keyfile\n"},
		{"import with an alias", "from tls_settings import CERT as certfile\n"},
		{"import in brackets over lines", "from tls_settings import (\n    certfile,\n    keyfile,\n)\n"},
	} {
		files := map[string]string{
			"/app/gunicorn.conf.py": c.src + "bind = \"0.0.0.0:8443\"\nworker_class = \"uvicorn.workers.UvicornWorker\"\n",
		}
		read := func(p string) ([]byte, bool) { d, ok := files[p]; return []byte(d), ok }
		adv, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
		if len(adv.Command) != 0 {
			t.Errorf("%s: %q sets certfile, and a command is built that drops it: %q", c.name, c.src, adv.Command)
		}
	}
	// a from-import of names that are not settings stays harmless
	if _, unknown := ReadGunicornConf("from os import environ\nimport multiprocessing\n"); len(unknown) != 0 {
		t.Errorf("harmless imports reported: %q", unknown)
	}
}

// The value of an assignment to a harmless or a read setting, and a
// statement that the docstring rule takes for a bare string, are not looked at: a chained
// assignment, an assignment expression (:=) or a call inside them binds another setting at the top
// level of the module, and the command is built with that setting dropped.
func TestGunicornConfSettingSetInsideAValue(t *testing.T) {
	for _, c := range []struct{ name, src string }{
		{"chained assignment after a harmless setting", "timeout = certfile = \"/c.pem\"\n"},
		{"chained assignment after bind", "bind = certfile = \"/c.pem\"\nbind = \"0.0.0.0:8443\"\n"},
		{"assignment expression in a harmless value", "workers = (certfile := \"/c.pem\") and 2\n"},
		{"assignment expression between two strings", "\"\"\"a\"\"\" + (certfile := \"/c.pem\") + \"\"\"b\"\"\"\n"},
		{"exec between two strings", "'''a''' + str(exec(\"certfile = '/c.pem'\")) + '''b'''\n"},
	} {
		files := map[string]string{
			"/app/gunicorn.conf.py": c.src + "worker_class = \"uvicorn.workers.UvicornWorker\"\n",
		}
		read := func(p string) ([]byte, bool) { d, ok := files[p]; return []byte(d), ok }
		adv, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
		if len(adv.Command) != 0 {
			t.Errorf("%s: %q sets certfile, and a command is built that drops it: %q", c.name, c.src, adv.Command)
		}
	}
}

// what the reader accepts is a whitelist: imports that bind nothing that matters, settings with a
// value that binds no name, a docstring. Everything else is named and withholds.
func TestGunicornConfWhitelist(t *testing.T) {
	for _, c := range []struct {
		name, src string
		want      []string
	}{
		{"plain imports", "import os, multiprocessing as mp\nimport os.path\nfrom os import environ as env, getenv\n", nil},
		{"a docstring", "'''doc'''\nr\"\"\"raw doc\"\"\"\n", nil},
		{"values of expressions without a binding", "workers = multiprocessing.cpu_count() * 2 + 1\nthreads = int(os.getenv('T', '2'))\ntimeout = 30 if True else 60\nloglevel = os.environ['L']\n", nil},
		{"an import that binds a setting", "import os as certfile\n", []string{"the setting certfile"}},
		{"from import of a setting with an alias", "from os import environ as keyfile\n", []string{"the setting keyfile"}},
		{"from import of a name that is a setting", "from os import raw_env\n", []string{"the setting raw_env"}},
		{"star import of a module that is not known", "from tls import *\n", []string{"the import of the module tls"}},
		{"a relative star import", "from .tls import *\n", []string{"the import of the module .tls"}},
		{"an import that is not understood", "import a b\n", []string{"the statement import"}},
		{"a chained assignment", "workers = certfile = 'x'\n", []string{"the value of the setting workers"}},
		{"an assignment expression", "workers = (certfile := 'x') and 2\n", []string{"the value of the setting workers"}},
		{"an f-string", "proc_name = f'{x:=1}'\n", []string{"the value of the setting proc_name"}},
		{"a call that is not known", "workers = setup()\n", []string{"the value of the setting workers"}},
		{"a lambda", "workers = (lambda: 1)()\n", []string{"the value of the setting workers"}},
		{"two strings added with a binding between", "'a' + (certfile := 'x') + 'b'\n", []string{"a statement that is not an assignment"}},
		{"two strings side by side", "'a' 'b'\n", []string{"a statement that is not an assignment"}},
		{"an annotated assignment", "workers: int = 2\n", []string{"the statement workers"}},
		{"an augmented assignment", "workers += 1\n", []string{"the statement workers"}},
		{"a value of bind that is not understood", "bind = x = '0.0.0.0:80'\n", []string{"the value of the setting bind"}},
	} {
		_, got := ReadGunicornConf(c.src)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q: unknown = %q, want %q", c.name, c.src, got, c.want)
		}
	}
	// a read setting that an import rebinds is no longer the text that was seen
	if set, _ := ReadGunicornConf("bind = \"0.0.0.0:80\"\nfrom os import bind\n"); len(set) != 0 {
		t.Errorf("bind rebound by an import: %v", set)
	}
}
