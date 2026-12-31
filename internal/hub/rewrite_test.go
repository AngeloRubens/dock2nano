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
		{"entrypoints without a command", "single_process:\n  httpd:\n    start_args: [-DONE_PROCESS]\n    start_when: [-DFOREGROUND]\n    start_evidence: a run\n    start_entrypoints: [x]\n", "start_entrypoints"},
		{"entrypoints kept without a command", "single_process:\n  httpd:\n    start_args: [-DONE_PROCESS]\n    start_when: [-DFOREGROUND]\n    start_evidence: a run\n    start_entrypoints_stay: [x]\n", "start_entrypoints"},
		{"entrypoint both replaced and kept", head + "    start_command: rewrite\n    start_rewrite: {drop: [-W]}\n    start_entrypoints: [x]\n    start_entrypoints_stay: [x]\n", "both replaced and kept"},
		{"prefix word that is not plain", head + "    start_command: rewrite\n    start_rewrite: {prefix: [env, \"A=b c\"]}\n", "prefix word"},
		{"set value that is not plain", head + "    start_command: rewrite\n    start_rewrite: {set_values: [{name: -w, value: \"1; rm\"}]}\n", "must be a plain word"},
		{"an option in drop and keep", head + "    start_command: rewrite\n    start_rewrite: {drop: [-W], keep: [-W]}\n", "named twice"},
		{"an option twice in one list", head + "    start_command: rewrite\n    start_rewrite: {drop: [-W, -W]}\n", "named twice"},
		{"an option in keep_values and set_values", head + "    start_command: rewrite\n    start_rewrite: {keep_values: [-w], set_values: [{name: -w, value: \"0\"}]}\n", "named twice"},
		{"a rename to a dropped option", head + "    start_command: rewrite\n    start_rewrite: {drop: [--b], rename: {--a: --b}}\n", "drops or sets"},
		{"a rename to a set option", head + "    start_command: rewrite\n    start_rewrite: {set_values: [{name: --b, value: \"1\"}], rename: {--a: --b}}\n", "drops or sets"},
		{"a rename to a kept option is fine", head + "    start_command: rewrite\n    start_rewrite: {keep_values: [--b], rename: {--a: --b}}\n", ""},
		{"prefix_file without a prefix", head + "    start_command: rewrite\n    start_rewrite: {drop: [-W], prefix_file: /etc/x}\n", "prefix_file"},
		{"prefix_file that is not absolute", head + "    start_command: rewrite\n    start_rewrite: {prefix: [env], prefix_file: etc/x}\n", "prefix_file"},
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
		m, ok := RowFor(name).Start()
		if !ok || m.Command != StartCommandRewrite || m.Rewrite == nil || m.Evidence == "" {
			t.Fatalf("%s = %+v, %v", name, m, ok)
		}
	}
	h, _ := RowFor("haproxy").Start()
	if !slices.Contains(h.Entrypoints, "docker-entrypoint.sh") {
		t.Errorf("haproxy entrypoints %q", h.Entrypoints)
	}
	got, ok := h.Rewrite.Apply([]string{"-W", "-db", "-f", "/c.cfg"})
	if !ok || !slices.Equal(got, []string{"-db", "-f", "/c.cfg"}) {
		t.Errorf("haproxy rewrite = %q, %v", got, ok)
	}
	u, _ := RowFor("uwsgi").Start()
	got, ok = u.Rewrite.Apply([]string{"--http", "0.0.0.0:8080", "--master", "--processes", "2", "--wsgi-file", "app.py"})
	if !ok || !slices.Equal(got, []string{"--http-socket", "0.0.0.0:8080", "--wsgi-file", "app.py", "--processes", "1", "--threads", "2"}) {
		t.Errorf("uwsgi rewrite = %q, %v", got, ok)
	}
	if g, _ := RowFor("gunicorn").Start(); !slices.Contains(g.Entrypoints, "gunicorn") {
		t.Errorf("gunicorn entrypoints %q", g.Entrypoints)
	}
}

// the uwsgi row: no option listed as taking a value is a flag of uwsgi, and none listed as a flag
// takes a value; a flag that is in keep_values swallows the option after it
func TestUwsgiRowFlagsAndValues(t *testing.T) {
	u, ok := RowFor("uwsgi").Start()
	if !ok || u.Rewrite == nil {
		t.Fatal("no uwsgi row")
	}
	flags := []string{"--enable-threads", "--lazy-apps", "--single-interpreter", "--die-on-term", "--need-app", "--vacuum", "--manage-script-name", "--py-autoreload"}
	for _, f := range flags {
		if slices.Contains(u.Rewrite.KeepValues, f) {
			t.Errorf("%s is a flag of uwsgi and is listed in keep_values", f)
		}
		if f == "--py-autoreload" {
			continue
		}
		if !slices.Contains(u.Rewrite.Keep, f) {
			t.Errorf("%s is not in keep", f)
		}
		got, ok := u.Rewrite.Apply([]string{f, "--master", "--wsgi-file", "app.py"})
		if !ok || slices.Contains(got, "--master") || !slices.Contains(got, "--wsgi-file") {
			t.Errorf("%s swallows the next option: %q, %v", f, got, ok)
		}
	}
	for _, v := range []string{"--wsgi-file", "--module", "--callable", "--chdir", "--pythonpath", "--virtualenv", "--http-socket", "--socket", "--buffer-size", "--harakiri", "--mount"} {
		if !slices.Contains(u.Rewrite.KeepValues, v) {
			t.Errorf("%s takes a value and is not in keep_values", v)
		}
	}
}

func TestPrefixFrom(t *testing.T) {
	r := &Rewrite{PrefixFile: "/etc/apache2/envvars", Prefix: []string{"env", "APACHE_RUN_USER=www-data", "APACHE_RUN_DIR=/var/run/apache2", "APACHE_LOG_DIR=/var/log/apache2"}}
	file := "# comment\n: ${APACHE_RUN_USER:=daemon}\nexport APACHE_RUN_USER\nexport APACHE_RUN_DIR=/run/apache2$SUFFIX\nexport APACHE_LOG_DIR=\"$HOME/log\"\n"
	read := func(p string) ([]byte, bool) { return []byte(file), p == "/etc/apache2/envvars" }
	got, from := r.PrefixFrom(read)
	want := []string{"env", "APACHE_RUN_USER=daemon", "APACHE_RUN_DIR=/run/apache2", "APACHE_LOG_DIR=/var/log/apache2"}
	if !slices.Equal(got, want) || !strings.Contains(from, "2 of 3 values") || !strings.Contains(from, "assumed") {
		t.Errorf("got %q, %q; want %q", got, from, want)
	}
	// not readable: the table, and it is said
	got, from = r.PrefixFrom(func(string) ([]byte, bool) { return nil, false })
	if !slices.Equal(got, r.Prefix) || !strings.Contains(from, "could not be read") {
		t.Errorf("unreadable: %q, %q", got, from)
	}
	got, from = r.PrefixFrom(nil)
	if !slices.Equal(got, r.Prefix) || from == "" {
		t.Errorf("no reader: %q, %q", got, from)
	}
	// all read
	full := "export APACHE_RUN_USER=u\nexport APACHE_RUN_DIR=/d\nexport APACHE_LOG_DIR=/l\n"
	got, from = r.PrefixFrom(func(string) ([]byte, bool) { return []byte(full), true })
	if !slices.Equal(got, []string{"env", "APACHE_RUN_USER=u", "APACHE_RUN_DIR=/d", "APACHE_LOG_DIR=/l"}) || !strings.Contains(from, "the 3 values") {
		t.Errorf("full: %q, %q", got, from)
	}
	// a rule without a file is the prefix, with no sentence
	if got, from := (&Rewrite{Prefix: []string{"env"}}).PrefixFrom(read); !slices.Equal(got, []string{"env"}) || from != "" {
		t.Errorf("no file: %q, %q", got, from)
	}
}

func TestApplyUnknownNamesTheOptionNotItsValue(t *testing.T) {
	r := &Rewrite{Drop: []string{"-W"}, KeepValues: []string{"-f"}}
	_, unknown, ok := r.ApplyUnknown([]string{"-W", "--password=hunter2", "-f", "c"})
	if ok || unknown != "--password" {
		t.Errorf("unknown = %q, %v", unknown, ok)
	}
	_, unknown, ok = r.ApplyUnknown([]string{"-Shunter2-secret"})
	if ok || unknown != "-S..." {
		t.Errorf("attached value: %q, %v", unknown, ok)
	}
	if _, unknown, ok = r.ApplyUnknown([]string{"-pXY"}); ok || unknown != "-p..." {
		t.Errorf("attached value of 3 characters: %q, %v", unknown, ok)
	}
	if _, unknown, ok = r.ApplyUnknown([]string{"-S", "x"}); ok || unknown != "-S" {
		t.Errorf("a short option alone: %q, %v", unknown, ok)
	}
	_, unknown, _ = r.ApplyUnknown([]string{"word"})
	if unknown != "an argument that is not an option" {
		t.Errorf("positional: %q", unknown)
	}
	if _, unknown, ok = r.WordsUnknown([]string{"haproxy", "-x", "1"}); ok || unknown != "-x" {
		t.Errorf("WordsUnknown: %q, %v", unknown, ok)
	}
}

func TestShellVariableQuotes(t *testing.T) {
	for _, tt := range []struct {
		line, want string
		ok         bool
	}{
		{`export A="x"`, "x", true},
		{`export A='x'`, "x", true},
		{`export A=x`, "x", true},
		{`export A="x`, "", false},
		{`export A=x"`, "", false},
		{`export A="x'`, "", false},
		{`: ${A:=daemon}`, "daemon", true},
	} {
		got, ok := shellVariable(tt.line+"\n", "A")
		if got != tt.want || ok != tt.ok {
			t.Errorf("%s: %q, %v; want %q, %v", tt.line, got, ok, tt.want, tt.ok)
		}
	}
}

func TestRewriteSubcommandEnvAndNotes(t *testing.T) {
	r := &Rewrite{KeepPositional: true, Subcommand: "worker", KeepValues: []string{"-A"}, DropValues: []string{"-P"}, EnvPrefix: "X_W_", EnvIgnore: []string{"X_W_POOL"}, Keep: []string{"-q"}, Notes: map[string]string{"-q": "quiet"}}
	if got, _, ok := r.ApplyUnknown([]string{"-A", "t", "worker"}); !ok || !slices.Equal(got, []string{"-A", "t", "worker"}) {
		t.Errorf("worker: %q %v", got, ok)
	}
	if _, un, ok := r.ApplyUnknown([]string{"multi", "start", "w1"}); ok || un != "a subcommand other than worker" {
		t.Errorf("multi: %q %v", un, ok)
	}
	if _, un, ok := r.ApplyUnknown([]string{"-A", "t"}); ok || un == "" {
		t.Errorf("no subcommand: %q %v", un, ok)
	}
	if n := r.UnknownEnv([]string{"X_W_POOL=a", "X_W_EMPTY=", "OTHER=1"}); n != "" {
		t.Errorf("env: %q", n)
	}
	if n := r.UnknownEnv([]string{"X_W_BEAT=secret"}); n != "X_W_BEAT" {
		t.Errorf("env: %q", n)
	}
	if n := r.UnknownEnv([]string{"X_W_BEAT=", "X_W_BEAT=1"}); n != "" {
		t.Errorf("first value of a variable counts: %q", n)
	}
	if got := r.NotesFor([]string{"-q", "-A", "t", "-q"}); !slices.Equal(got, []string{"quiet"}) {
		t.Errorf("notes: %q", got)
	}
	head := "single_process:\n  haproxy:\n    start_evidence: a run\n    start_command: rewrite\n"
	for _, tt := range []struct{ name, rule, want string }{
		{"subcommand needs keep_positional", "{drop: [-W], subcommand: worker}", "keep_positional"},
		{"env_ignore needs env_prefix", "{drop: [-W], env_ignore: [X]}", "env_prefix"},
		{"env_ignore must start with the prefix", "{drop: [-W], env_prefix: A_, env_ignore: [B_X]}", "env_ignore"},
		{"a note for an option that is not kept", "{drop: [-W], notes: {-W: x}}", "note"},
		{"ok", "{drop: [-W], keep: [-q], keep_positional: true, subcommand: worker, env_prefix: A_, env_ignore: [A_X], notes: {-q: x}}", ""},
	} {
		_, err := ParseTables([]byte(head + "    start_rewrite: " + tt.rule + "\n"))
		if (tt.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

// the rows of the shipped table that carry the new fields
func TestCeleryAndPumaRowsCarrySubcommandEnvAndNotes(t *testing.T) {
	c, ok := RowFor("celery").Start()
	if !ok || c.Rewrite == nil || c.Rewrite.Subcommand != "worker" || c.Rewrite.EnvPrefix != "CELERY_WORKER_" {
		t.Fatalf("celery = %+v, %v", c, ok)
	}
	if n := c.Rewrite.UnknownEnv([]string{"CELERY_WORKER_BEAT=1"}); n != "CELERY_WORKER_BEAT" {
		t.Errorf("celery beat: %q", n)
	}
	if n := c.Rewrite.UnknownEnv([]string{"CELERY_WORKER_POOL=prefork", "CELERY_WORKER_CONCURRENCY=2"}); n != "" {
		t.Errorf("celery pool and concurrency: %q", n)
	}
	p, ok := RowFor("puma").Start()
	if !ok || p.Rewrite == nil || len(p.Rewrite.NotesFor([]string{"-C", "puma.rb"})) != 1 || len(p.Rewrite.NotesFor([]string{"--config=x.rb"})) != 1 || len(p.Rewrite.NotesFor([]string{"-w", "2"})) != 0 {
		t.Errorf("puma notes: %+v", p)
	}
}
