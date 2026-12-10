package trace

import "testing"

// Review round 4: on the command line an option of gunicorn that the code does not know withholds
// the command (--certfile), but the same setting in the configuration file is dropped and a plain
// HTTP command is built: the service moves from HTTPS to HTTP.
func TestReviewGunicornConfUnknownSettingWithholds(t *testing.T) {
	files := map[string]string{
		"/app/gunicorn.conf.py": "bind = \"0.0.0.0:8443\"\nworker_class = \"uvicorn.workers.UvicornWorker\"\ncertfile = \"/certs/cert.pem\"\nkeyfile = \"/certs/key.pem\"\n",
	}
	read := func(p string) ([]byte, bool) { d, ok := files[p]; return []byte(d), ok }
	// the command line form is withheld
	cli, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "--certfile", "/certs/cert.pem", "app:app"}, "/app", nil)
	if len(cli.Command) != 0 {
		t.Fatalf("precondition: the command line form is built: %q", cli.Command)
	}
	adv, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
	if len(adv.Command) != 0 {
		t.Errorf("certfile and keyfile of the configuration file are dropped and a command is built: %q", adv.Command)
	}
}
