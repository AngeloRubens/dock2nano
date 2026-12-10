package hub

import (
	"slices"
	"strings"
	"testing"
)

// Review round 4: --manage-script-name of uwsgi is a flag (no value). The row lists it in
// keep_values, so it swallows the next option: --master is then carried as its value and the
// command keeps the master process.
func TestReviewUwsgiManageScriptNameIsAFlag(t *testing.T) {
	u, ok := StartModeFor("uwsgi")
	if !ok || u.Rewrite == nil {
		t.Fatal("no uwsgi row")
	}
	got, ok := u.Rewrite.Apply([]string{"--http", ":8080", "--manage-script-name", "--master", "--wsgi-file", "app.py"})
	if !ok || slices.Contains(got, "--master") {
		t.Errorf("--master is carried (or the command is withheld): %q, %v", got, ok)
	}
	// the usual Flask layout of the uwsgi documentation
	got, ok = u.Rewrite.Apply([]string{"--http", ":8080", "--manage-script-name", "--mount", "/app=app.py", "--master", "--processes", "4"})
	if !ok || slices.Contains(got, "--master") {
		t.Errorf("--manage-script-name --mount: %q, %v", got, ok)
	}
}

// Review round 4: an option named in two lists of a rule (drop and keep) is accepted and the
// first case of Apply decides silently; the table check should refuse it.
func TestReviewRewriteOptionInTwoListsIsRefused(t *testing.T) {
	y := "single_process:\n  haproxy:\n    start_evidence: a run\n    start_command: rewrite\n    start_rewrite: {drop: [-W], keep: [-W]}\n"
	if _, err := ParseTables([]byte(y)); err == nil {
		t.Errorf("an option both dropped and kept is accepted")
	}
	y = "single_process:\n  uwsgi:\n    start_evidence: a run\n    start_command: rewrite\n    start_rewrite: {drop_values: [--processes], set_values: [{name: --processes, value: \"1\"}], rename: {--http: --processes}}\n"
	if _, err := ParseTables([]byte(y)); err == nil {
		t.Errorf("an option renamed to an option that is set is accepted")
	}
}

// Review round 4: start_entrypoints is documented "only for a row with start_command", but a row
// with start_args accepts it and ignores it.
func TestReviewEntrypointsOnStartArgsRowIsRefused(t *testing.T) {
	y := "single_process:\n  httpd:\n    start_args: [-DONE_PROCESS]\n    start_when: [-DFOREGROUND]\n    start_evidence: a run\n    start_entrypoints: [x]\n"
	_, err := ParseTables([]byte(y))
	if err == nil || !strings.Contains(err.Error(), "start_entrypoints") {
		t.Errorf("start_entrypoints on a start_args row: err = %v", err)
	}
}
