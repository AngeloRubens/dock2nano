package trace

import "testing"

// Review round 6, major 1. gunicorn takes its settings from the names of the module of the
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
