package trace

import "testing"

// Review round 6, minor 1. The value of an assignment to a harmless or a read setting, and a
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
