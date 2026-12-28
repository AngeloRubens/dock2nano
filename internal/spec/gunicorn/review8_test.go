package gunicorn

import (
	"slices"
	"strings"
	"testing"
)

// Python resets the indentation column at a form feed (CPython tokenizer: "Control-L (formfeed)",
// col = altcol = 0), so a line that starts with spaces or tabs and then a form feed is a statement
// at the top level, not the body of the statement before it. ReadGunicornConf skips every line that
// starts with a space or a tab as a body: the statement is hidden and the command drops it.
// Checked with CPython 3.10: "workers = 2\n    \fcertfile = '/x'\n" has certfile set, and
// "bind = '0.0.0.0:8000'\n\t\fbind = '0.0.0.0:9'\n" has bind 0.0.0.0:9.
func TestGunicornConfFormFeedAfterIndentIsTopLevel(t *testing.T) {
	for _, src := range []string{
		"workers = 2\n    \fcertfile = \"/c.pem\"\n",
		"workers = 2\n\t\fraw_env = [\"A=1\"]\n",
	} {
		if _, unknown := ReadGunicornConf(src); len(unknown) == 0 {
			t.Errorf("a top-level statement after spaces and a form feed is not named: %q", src)
		}
	}
	src := "bind = \"0.0.0.0:8000\"\n  \fbind = \"0.0.0.0:9000\"\nworker_class = \"uvicorn.workers.UvicornWorker\"\n"
	files := map[string]string{"/app/gunicorn.conf.py": src}
	read := func(p string) ([]byte, bool) {
		d, ok := files[p]
		if !ok {
			return nil, false
		}
		return []byte(d), true
	}
	adv, _ := adviceIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
	if slices.Contains(adv.Command, "8000") {
		t.Errorf("gunicorn binds 0.0.0.0:9000 (the second bind is at the top level), and the command binds 8000: %q", adv.Command)
	}
}

// argparse reads -b=VALUE as -b VALUE (an option string with = is split when the part before it
// is an option): gunicorn -b=0.0.0.0:9000 binds 0.0.0.0:9000. The code takes "=0.0.0.0" as the
// host, and the command it builds cannot bind. Checked with argparse of CPython 3.10.
func TestGunicornShortOptionWithEquals(t *testing.T) {
	argv := []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b=0.0.0.0:9000", "app:app"}
	adv, _ := adviceIn("/usr/local/bin/python3", argv, "/app", nil)
	for _, w := range adv.Command {
		if strings.HasPrefix(w, "=") {
			t.Errorf("-b=0.0.0.0:9000 gives a word with the = of the option: %q", adv.Command)
		}
	}
}

// an indented line is the body of a statement that was named (an if, a def); after any other
// statement Python rejects it, so it is named
func TestGunicornConfIndentedLineThatFollowsNoNamedStatement(t *testing.T) {
	for _, c := range []struct {
		name, src string
		unknown   bool
	}{
		{"after a clean assignment", "workers = 2\n    certfile = \"/c\"\n", true},
		{"at the start of the file", "  workers = 2\n", true},
		{"after a docstring", "\"\"\"doc\"\"\"\n    x = 1\n", true},
		{"the body of a def", "def on_starting(server):\n    print(1)\n    print(2)\n", true},
		{"the body of an if", "if True:\n    workers = 2\n", true},
		{"indentation that a form feed resets", "workers = 2\n  \fworkers = 3\n", false},
		{"spaces after a form feed are indentation", "workers = 2\n\f  workers = 3\n", true},
		{"a form feed alone", "workers = 2\n\fworkers = 3\n", false},
	} {
		got := func() []string { _, u := ReadGunicornConf(c.src); return u }()
		if (len(got) > 0) != c.unknown {
			t.Errorf("%s: %q: unknown = %q", c.name, c.src, got)
		}
	}
	// the body of a def adds nothing to the statement that was named
	if _, u := ReadGunicornConf("def f():\n    pass\n"); !slices.Equal(u, []string{"the statement def"}) {
		t.Errorf("def: %q", u)
	}
	if _, u := ReadGunicornConf("workers = 2\n    x = 1\n"); !slices.Equal(u, []string{"an indented line that follows no statement that was named"}) {
		t.Errorf("indented: %q", u)
	}
}

// a bind that is not host:port, several binds and a default file of "/" are not turned into TCP
// 0.0.0.0:8000 without a word
func TestGunicornBindThatIsNotHostPortWithholds(t *testing.T) {
	uv := "uvicorn.workers.UvicornWorker"
	for _, c := range []struct {
		name string
		argv []string
		want string
	}{
		{"unix socket", []string{"gunicorn", "-k", uv, "-b", "unix:/run/app.sock", "app:app"}, "a unix socket"},
		{"file descriptor", []string{"gunicorn", "-k", uv, "--bind=fd://3", "app:app"}, "a file descriptor"},
		{"several -b", []string{"gunicorn", "-k", uv, "-b", ":80", "-b", ":81", "app:app"}, "more than once"},
		{"a port out of range", []string{"gunicorn", "-k", uv, "-b", ":99999", "app:app"}, "not host:port"},
	} {
		adv, _ := adviceIn("/usr/local/bin/python3", c.argv, "/app", nil)
		if len(adv.Command) != 0 || !adv.Withheld || !strings.Contains(adv.Unknown, c.want) {
			t.Errorf("%s: %+v", c.name, adv)
		}
		if strings.Contains(adv.Unknown, "run/app.sock") {
			t.Errorf("%s: the path is in the text: %q", c.name, adv.Unknown)
		}
	}
	if _, u := ReadGunicornConf("bind = ['0.0.0.0:80', '0.0.0.0:81']\n"); len(u) == 0 {
		t.Errorf("a bind list of two addresses is not named")
	}
	if _, u := ReadGunicornConf("bind = ['0.0.0.0:80',]\n"); len(u) != 0 {
		t.Errorf("a bind list of one address is named: %q", u)
	}
}

// with no working directory known gunicorn.conf.py of "/" is the default file
func TestGunicornDefaultConfigOfTheRoot(t *testing.T) {
	files := map[string]string{"/gunicorn.conf.py": "certfile = \"/c.pem\"\n"}
	read := func(p string) ([]byte, bool) {
		d, ok := files[p]
		if !ok {
			// missing: nil, as the readers of the commands give it
			return nil, false
		}
		return []byte(d), true
	}
	argv := []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b", ":80", "app:app"}
	adv, _ := adviceIn("/usr/local/bin/python3", argv, "", read)
	if len(adv.Command) != 0 || !adv.Withheld {
		t.Errorf("gunicorn.conf.py of / sets certfile: %+v", adv)
	}
}

// -c with a : or a $ in the path is a file that is not looked for, and the command is withheld
func TestGunicornConfPathWithColonOrDollarWithholds(t *testing.T) {
	missing := func(string) ([]byte, bool) { return nil, false }
	for _, conf := range []string{"/etc/${CONF}.py", "$CONF", "/etc/a:b.py"} {
		argv := []string{"gunicorn", "-c", conf, "-k", "uvicorn.workers.UvicornWorker", "-b", ":80", "app:app"}
		adv, _ := adviceIn("/usr/local/bin/python3", argv, "/app", missing)
		if len(adv.Command) != 0 || !adv.Withheld || !strings.Contains(adv.Unknown, "not read") {
			t.Errorf("-c %s: %+v", conf, adv)
		}
	}
}

// a path with a : or a $ is not asked to the reader, so a file that exists under that name is not
// read either
func TestGunicornConfPathWithColonOrDollarIsNotReadWhenItExists(t *testing.T) {
	exists := func(string) ([]byte, bool) {
		return []byte("worker_class = \"uvicorn.workers.UvicornWorker\"\n"), true
	}
	for _, conf := range []string{"/etc/a:b.py", "/etc/${CONF}.py"} {
		argv := []string{"gunicorn", "-c", conf, "-k", "uvicorn.workers.UvicornWorker", "-b", ":80", "app:app"}
		adv, _ := adviceIn("/usr/local/bin/python3", argv, "/app", exists)
		if len(adv.Command) != 0 || !adv.Withheld || !strings.Contains(adv.Unknown, "(not read)") {
			t.Errorf("-c %s: %+v", conf, adv)
		}
	}
}

// the other short options with an attached value lose the = of the option as well
func TestGunicornAttachedShortOptionsWithEquals(t *testing.T) {
	argv := []string{"gunicorn", "-k=uvicorn.workers.UvicornWorker", "-b=:9000", "app:app"}
	adv, _ := adviceIn("/usr/local/bin/python3", argv, "/app", nil)
	if !slices.Equal(adv.Command, []string{"uvicorn", "app:app", "--host", "0.0.0.0", "--port", "9000", "--workers", "1"}) {
		t.Errorf("command %q", adv.Command)
	}
}
