package hub

import (
	"slices"
	"strings"
	"testing"
)

func TestRewriteApply(t *testing.T) {
	r := &Rewrite{
		WhenAny:    []string{"-W"},
		Drop:       []string{"-W", "--master"},
		DropValues: []string{"-p"},
		Rename:     map[string]string{"--http": "--http-socket"},
		Keep:       []string{"-V"},
		KeepValues: []string{"-f", "--wsgi-file"},
		Set:        []string{"-db"},
		SetValues:  []Setting{{Name: "--processes", Value: "1"}},
	}
	tests := []struct {
		name string
		args []string
		want []string
		ok   bool
	}{
		{"drop, set, keep", []string{"-W", "-db", "-f", "c.cfg", "-V"}, []string{"-db", "-f", "c.cfg", "-V", "--processes", "1"}, true},
		{"rename keeps the value", []string{"--http", ":80", "--master"}, []string{"-db", "--http-socket", ":80", "--processes", "1"}, true},
		{"rename with =", []string{"--http=:80"}, []string{"-db", "--http-socket", ":80", "--processes", "1"}, true},
		{"observed value of a set option is replaced", []string{"--processes=4", "-p", "3", "--wsgi-file=a.py"}, []string{"-db", "--wsgi-file=a.py", "--processes", "1"}, true},
		{"unknown option withholds everything", []string{"-W", "-S", "x"}, nil, false},
		{"positional word withholds", []string{"app.py"}, nil, false},
		{"missing value withholds", []string{"-f"}, nil, false},
		{"a dropped flag with a value withholds", []string{"--master=true"}, nil, false},
	}
	for _, tt := range tests {
		got, ok := r.Apply(tt.args)
		if ok != tt.ok || !slices.Equal(got, tt.want) {
			t.Errorf("%s: Apply(%q) = %q, %v; want %q, %v", tt.name, tt.args, got, ok, tt.want, tt.ok)
		}
	}
	pos := &Rewrite{KeepPositional: true, DropValues: []string{"-w"}}
	if got, ok := pos.Apply([]string{"-w", "2", "config.ru"}); !ok || !slices.Equal(got, []string{"config.ru"}) {
		t.Errorf("positional: %q, %v", got, ok)
	}
	if got, ok := r.Apply([]string{"config.ru"}); ok {
		t.Errorf("a positional word without keep_positional: %q", got)
	}
	if !r.Shows([]string{"-db", "-W"}) || r.Shows([]string{"-db"}) {
		t.Errorf("Shows is wrong")
	}
	if d := r.Describe(); !strings.Contains(d, "--http becomes --http-socket") || !strings.Contains(d, "dropped: -W --master -p") {
		t.Errorf("Describe = %q", d)
	}
}

func TestRewriteRowIsChecked(t *testing.T) {
	head := "single_process:\n  haproxy:\n    start_evidence: a run\n"
	tests := []struct{ name, yaml, want string }{
		{"ok", head + "    start_command: rewrite\n    start_rewrite: {drop: [-W]}\n", ""},
		{"rewrite without a rule", head + "    start_command: rewrite\n", "start_rewrite is given when, and only when"},
		{"a rule without rewrite", head + "    start_command: single_process\n    start_rewrite: {drop: [-W]}\n", "start_rewrite is given when, and only when"},
		{"a rule that changes nothing", head + "    start_command: rewrite\n    start_rewrite: {keep: [-V]}\n", "changes nothing"},
		{"an option that is not an option", head + "    start_command: rewrite\n    start_rewrite: {drop: [W]}\n", "must be a plain word that starts with -"},
		{"an option with =", head + "    start_command: rewrite\n    start_rewrite: {drop: [--a=b]}\n", "no ="},
		{"no evidence", "single_process:\n  haproxy:\n    start_command: rewrite\n    start_rewrite: {drop: [-W]}\n", "needs start_evidence"},
		{"entrypoint with a path", head + "    start_command: rewrite\n    start_rewrite: {drop: [-W]}\n    start_entrypoints: [/bin/x]\n", "plain file name"},
		{"entrypoints without a command", "single_process:\n  httpd:\n    start_args: [-DONE_PROCESS]\n    start_when: [-DFOREGROUND]\n    start_evidence: a run\n    start_entrypoints: [x]\n", ""},
		{"entrypoints alone", "single_process:\n  httpd:\n    config_paths: [/a]\n    config_flag: -c\n    settings: [{name: a, value: b}]\n    start_entrypoints: [x]\n", "need start_args or start_command"},
	}
	for _, tt := range tests {
		_, err := ParseTables([]byte(tt.yaml))
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
	}
}

func TestRewriteRowsOfTheShippedTable(t *testing.T) {
	for _, name := range []string{"haproxy", "uwsgi"} {
		m, ok := StartModeFor(name)
		if !ok || m.Command != StartCommandRewrite || m.Rewrite == nil || m.Evidence == "" {
			t.Fatalf("%s = %+v, %v", name, m, ok)
		}
	}
	h, _ := StartModeFor("haproxy")
	if !slices.Contains(h.Entrypoints, "docker-entrypoint.sh") {
		t.Errorf("haproxy entrypoints %q", h.Entrypoints)
	}
	got, ok := h.Rewrite.Apply([]string{"-W", "-db", "-f", "/c.cfg"})
	if !ok || !slices.Equal(got, []string{"-db", "-f", "/c.cfg"}) {
		t.Errorf("haproxy rewrite = %q, %v", got, ok)
	}
	u, _ := StartModeFor("uwsgi")
	got, ok = u.Rewrite.Apply([]string{"--http", "0.0.0.0:8080", "--master", "--processes", "2", "--wsgi-file", "app.py"})
	if !ok || !slices.Equal(got, []string{"--http-socket", "0.0.0.0:8080", "--wsgi-file", "app.py", "--processes", "1", "--threads", "2"}) {
		t.Errorf("uwsgi rewrite = %q, %v", got, ok)
	}
	if g, _ := StartModeFor("gunicorn"); !slices.Contains(g.Entrypoints, "gunicorn") {
		t.Errorf("gunicorn entrypoints %q", g.Entrypoints)
	}
}
