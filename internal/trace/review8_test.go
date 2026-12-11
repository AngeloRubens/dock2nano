package trace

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
	adv, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
	if slices.Contains(adv.Command, "8000") {
		t.Errorf("gunicorn binds 0.0.0.0:9000 (the second bind is at the top level), and the command binds 8000: %q", adv.Command)
	}
}

// argparse reads -b=VALUE as -b VALUE (an option string with = is split when the part before it
// is an option): gunicorn -b=0.0.0.0:9000 binds 0.0.0.0:9000. The code takes "=0.0.0.0" as the
// host, and the command it builds cannot bind. Checked with argparse of CPython 3.10.
func TestGunicornShortOptionWithEquals(t *testing.T) {
	argv := []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b=0.0.0.0:9000", "app:app"}
	adv, _ := SingleProcessIn("/usr/local/bin/python3", argv, "/app", nil)
	for _, w := range adv.Command {
		if strings.HasPrefix(w, "=") {
			t.Errorf("-b=0.0.0.0:9000 gives a word with the = of the option: %q", adv.Command)
		}
	}
}
