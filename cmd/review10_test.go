package cmd

import (
	"slices"
	"testing"
)

// CPython builds os.environ with PyDict_SetDefault and glibc getenv returns the first match: for a
// name given twice the FIRST value counts (checked under CPython 3.10 with an execve of PORT=1111
// and PORT=2222: os.environ["PORT"] and getenv both give 1111). gunicorn reads GUNICORN_CMD_ARGS
// and PORT through os.environ.
func TestGunicornDuplicatedVariableFirstValueCounts(t *testing.T) {
	// gunicorn reads --certfile from the first value: the command must not be applied
	cmd, out := gunicornRun(t, []string{"GUNICORN_CMD_ARGS=--certfile=/c.pem", "GUNICORN_CMD_ARGS="}, "-b", ":80", "app:app")
	if cmd != nil {
		t.Errorf("GUNICORN_CMD_ARGS first with options, then empty: the command was applied, the options dropped without being named: %q\n%s", cmd, out)
	}
	// gunicorn binds 0.0.0.0:5000
	cmd, _ = gunicornRun(t, []string{"PORT=5000", "PORT=6000"}, "app:app")
	if slices.Contains(cmd, "6000") {
		t.Errorf("PORT=5000 then PORT=6000: gunicorn binds 5000, the command binds 6000: %q", cmd)
	}
}
