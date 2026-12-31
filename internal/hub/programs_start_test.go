package hub

import (
	"slices"
	"strings"
	"testing"
)

// The row is found in any mix of upper and lower case, and the program it names is the key of the row.
func TestRowForLowersTheNameOfTheProgram(t *testing.T) {
	m, ok := RowFor("HTTPD").Start()
	if !ok || m.Program != "httpd" {
		t.Fatalf("RowFor(HTTPD).Start() = %q, %v; want httpd", m.Program, ok)
	}
}

func TestStartModeRowsOfTheShippedTable(t *testing.T) {
	m, ok := RowFor("httpd").Start()
	if !ok || m.SuggestOnly || !slices.Equal(m.Args, []string{"-DONE_PROCESS"}) || !slices.Equal(m.When, []string{"-DFOREGROUND"}) {
		t.Fatalf("httpd = %+v, %v", m, ok)
	}
	for _, id := range []string{"48316697525", "48319330608", "48347603892", "one image"} {
		if !strings.Contains(m.Evidence, id) {
			t.Errorf("the evidence of httpd lacks %q: %q", id, m.Evidence)
		}
	}
	a, ok := RowFor("apache2").Start()
	if !ok || a.SuggestOnly || a.Command != StartCommandRewrite || a.Rewrite == nil || !slices.Contains(a.EntrypointsStay, "docker-php-entrypoint") {
		t.Fatalf("apache2 = %+v, %v", a, ok)
	}
	for _, id := range []string{"45405287188", "45402837918"} {
		if !strings.Contains(a.Evidence, id) {
			t.Errorf("the evidence of apache2 lacks %q: %q", id, a.Evidence)
		}
	}
	words, ok := a.Rewrite.Words([]string{"apache2", "-DFOREGROUND"})
	if !ok || !slices.Contains(words, "APACHE_RUN_DIR=/var/run/apache2") || words[len(words)-2] != "-DONE_PROCESS" || words[len(words)-1] != "-DFOREGROUND" {
		t.Errorf("apache2 words = %q, %v", words, ok)
	}
	if _, ok := RowFor("nginx").Start(); ok {
		t.Errorf("nginx has no start mode")
	}
	// a row of the start mode is not one of configuration settings
	if _, ok := RowFor("httpd").Config(); ok {
		t.Errorf("httpd is a configuration row")
	}
	if _, ok := RowFor("nginx").Config(); !ok {
		t.Errorf("nginx lost its configuration row")
	}
}

func TestStartModeRowIsChecked(t *testing.T) {
	tests := []struct {
		name, yaml, want string
	}{
		{"ok", "single_process:\n  httpd:\n    start_args: [-DONE_PROCESS]\n    start_when: [-DFOREGROUND]\n    start_evidence: a run\n", ""},
		{"no evidence", "single_process:\n  httpd:\n    start_args: [-DONE_PROCESS]\n    start_when: [-DFOREGROUND]\n", "needs start_evidence"},
		{"no when", "single_process:\n  httpd:\n    start_args: [-DONE_PROCESS]\n    start_evidence: a run\n", "needs start_when"},
		{"argument that is not an option", "single_process:\n  httpd:\n    start_args: [x]\n    start_when: [-DFOREGROUND]\n    start_evidence: a run\n", "plain word that starts with -"},
		{"argument with a blank", "single_process:\n  httpd:\n    start_args: [\"-D A\"]\n    start_when: [-DFOREGROUND]\n    start_evidence: a run\n", "plain word"},
		{"evidence without args", "single_process:\n  httpd:\n    start_evidence: a run\n    config_paths: [/a]\n    config_flag: -c\n    settings: [{name: a, value: b}]\n", "need start_args"},
		{"neither", "single_process:\n  httpd:\n    compare: [a]\n", "needs config_paths"},
	}
	for _, tt := range tests {
		_, err := ParseTables([]byte(tt.yaml))
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
	}
}

func TestStartCommandRowsOfTheShippedTable(t *testing.T) {
	rows := map[string][]string{
		"django":   {"45078461680", "45079420874", "47304623700", "48371288530", "48385832820", "48600419824", "django-entrypoint"},
		"gunicorn": {"44808943029", "45003684361", "45234242043", "47304623700", "48385832820", "fastapi-gunicorn", "48594052185", "gunicorn-conf"},
	}
	for name, ids := range rows {
		m, ok := RowFor(name).Start()
		if !ok || m.Command != StartCommandSingleProcess || m.SuggestOnly || len(m.Args) != 0 || len(m.When) != 0 {
			t.Fatalf("%s = %+v, %v", name, m, ok)
		}
		for _, id := range ids {
			if !strings.Contains(m.Evidence, id) {
				t.Errorf("the evidence of %s lacks %q: %q", name, id, m.Evidence)
			}
		}
		// a row of the start mode is not one of configuration settings
		if _, ok := RowFor(name).Config(); ok {
			t.Errorf("%s is a configuration row", name)
		}
	}
	// uvicorn has a row since it was measured with workers and with the reloader
	if m, ok := RowFor("uvicorn").Start(); !ok || m.Command != StartCommandSingleProcess {
		t.Errorf("uvicorn = %+v, %v", m, ok)
	}
	// a server that was not measured has none
	if _, ok := RowFor("hypercorn").Start(); ok {
		t.Errorf("hypercorn has a start mode")
	}
}

func TestStartCommandRowIsChecked(t *testing.T) {
	tests := []struct {
		name, yaml, want string
	}{
		{"ok", "single_process:\n  django:\n    start_command: single_process\n    start_evidence: a run\n", ""},
		{"no evidence", "single_process:\n  django:\n    start_command: single_process\n", "start_command needs start_evidence"},
		{"unknown mode", "single_process:\n  django:\n    start_command: anything\n    start_evidence: a run\n", "is not known"},
		{"with start_args", "single_process:\n  django:\n    start_command: single_process\n    start_args: [-x]\n    start_when: [-y]\n    start_evidence: a run\n", "cannot be given with"},
		{"with start_when", "single_process:\n  django:\n    start_command: single_process\n    start_when: [-y]\n    start_evidence: a run\n", "cannot be given with"},
		{"with suggest only", "single_process:\n  django:\n    start_command: single_process\n    start_suggest_only: true\n    start_evidence: a run\n", "cannot be given with"},
	}
	for _, tt := range tests {
		_, err := ParseTables([]byte(tt.yaml))
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
	}
}

func TestNginxSettingsHaveEvidence(t *testing.T) {
	sp, ok := RowFor("nginx").Config()
	if !ok {
		t.Fatal("nginx has no configuration row")
	}
	for _, id := range []string{"48371288530", "48385832820", "nginx-go", "nginx-alpine", "48594052185", "nginx-conf"} {
		if !strings.Contains(sp.SettingsEvidence, id) {
			t.Errorf("settings_evidence of nginx lacks %q: %q", id, sp.SettingsEvidence)
		}
	}
}
