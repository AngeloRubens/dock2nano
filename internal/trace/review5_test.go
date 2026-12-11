package trace

import "testing"

// docs/limits.md: "any top-level statement that is not an import, a comment or an assignment ...,
// and a line with ; withhold". These files set certfile (HTTPS) in a form that ReadGunicornConf
// does not see: the command would be built as plain HTTP, and the setting dropped without a word.
func TestReview5GunicornConfSettingThatEvadesTheReader(t *testing.T) {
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
