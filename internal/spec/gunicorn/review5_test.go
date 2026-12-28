package gunicorn

import (
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/trace"
)

// docs/limits.md: "any top-level statement that is not an import, a comment or an assignment ...,
// and a line with ; withhold". These files set certfile (HTTPS) in a form that ReadGunicornConf
// does not see: the command would be built as plain HTTP, and the setting dropped without a word.
func TestGunicornConfSettingThatEvadesTheReader(t *testing.T) {
	for _, c := range []struct{ name, src string }{
		{"; after an import", "import os; certfile = \"/c.pem\"\n"},
		{"; after from import", "from os import environ; certfile = \"/c.pem\"\n"},
		{"; on a line that starts with )", "workers = int(\n); certfile = \"/c.pem\"\n"},
		{"; on an indented line of a ( value", "workers = (\n    2); certfile = \"/c.pem\"\n"},
		{"# inside a string before ;", "proc_name = \"app#1\"; certfile = \"/c.pem\"\n"},
		{"# inside the string of bind before ;", "bind = \"0.0.0.0:8443#x\"; certfile = \"/c.pem\"\n"},
		{"; on a line that starts with ] of a list", "max_requests = [\n][0] if False else 0; certfile = \"/c.pem\"\n"},
	} {
		_, unknown := ReadGunicornConf("worker_class = \"uvicorn.workers.UvicornWorker\"\n" + c.src)
		if len(unknown) == 0 {
			t.Errorf("%s: %q sets certfile and nothing is reported as unknown", c.name, c.src)
		}
	}
}

// strings, brackets and continuation lines are followed, so that nothing a comment, a string or a
// line break hides is read as the settings the code knows; and what is harmless stays harmless
func TestGunicornConfStringsAndContinuations(t *testing.T) {
	tests := []struct {
		name, src string
		unknown   bool
	}{
		{"a triple-quoted docstring with ; and a certfile line in it", "\"\"\"settings; certfile = 'x'\ncertfile = \"y\"\n\"\"\"\nworkers = 2\n", false},
		{"a string with ; and #", "proc_name = \"a;b#c\"\n", false},
		{"a comment with ;", "workers = 2  # one; two\n", false},
		{"a backslash continuation then a second statement", "workers = 2 \\\n; certfile = \"x\"\n", true},
		{"a backslash continuation of a value", "bind = \\\n  \"0.0.0.0:80\"\n", false},
		{"a list over lines with # in a string", "raw_env = [\n  \"A=#1\",\n]\n", true},
		{"a bracket over lines", "workers = (\n  1 +\n  1\n)\n", false},
		{"a ; after a closing bracket line", "workers = (\n 1\n); certfile = \"x\"\n", true},
		{"a single-quoted string with ;", "proc_name = 'a;b'\n", false},
		{"an escaped quote in a string", "proc_name = \"a\\\"; b\"\n", false},
	}
	for _, tt := range tests {
		_, got := ReadGunicornConf(tt.src)
		if (len(got) > 0) != tt.unknown {
			t.Errorf("%s: %q: unknown = %q, want unknown %v", tt.name, tt.src, got, tt.unknown)
		}
	}
	// the settings that are read are still read when a docstring is above them
	set, unknown := ReadGunicornConf("\"\"\"doc\"\"\"\nbind = \"0.0.0.0:81\"\n")
	if set["bind"] != "0.0.0.0:81" || len(unknown) != 0 {
		t.Errorf("bind: %v, %q", set, unknown)
	}
}

// -e, -u, -g and --forwarded-allow-ips change what runs: they withhold the command, as the same
// settings of a configuration file do, and the item names the option
func TestGunicornOptionsThatWithhold(t *testing.T) {
	for _, opt := range [][]string{{"-e", "A=1"}, {"--env", "A=1"}, {"--env=A=1"}, {"-eA=1"}, {"-u", "app"}, {"--user=app"}, {"-g", "app"}, {"-gapp"}, {"--forwarded-allow-ips", "*"}, {"--forwarded-allow-ips=*"}} {
		argv := append(append([]string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker"}, opt...), "app:app")
		adv, ok := advice("/usr/local/bin/python3", argv)
		if !ok || !adv.Withheld || len(adv.Command) != 0 {
			t.Errorf("%q: ok %v, withheld %v, command %q", opt, ok, adv.Withheld, adv.Command)
			continue
		}
		if strings.Contains(trace.WithheldWith(adv.Unknown), "A=1") || strings.Contains(trace.WithheldWith(adv.Unknown), "app") && !strings.Contains(trace.WithheldWith(adv.Unknown), "(not known: -") {
			t.Errorf("%q: text %q", opt, trace.WithheldWith(adv.Unknown))
		}
	}
	// the options that are harmless are still dropped
	adv, _ := advice("/usr/local/bin/python3", []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-w", "4", "--timeout", "30", "app:app"})
	if adv.Withheld || len(adv.Command) == 0 {
		t.Errorf("harmless options: %+v", adv)
	}
}
