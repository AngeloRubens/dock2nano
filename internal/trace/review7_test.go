package trace

import "testing"

// Python ends a line at a lone carriage return too (the tokenizer translates \r and \r\n to \n),
// so a comment ends there and the text after it is a statement. ReadGunicornConf ends a comment only
// at \n: the statement that follows the \r is hidden, and the command is built with certfile dropped.
// Checked with CPython 3.10: a module "# note\rcertfile = '/c.pem'\n" has certfile set.
func TestReview7GunicornConfCarriageReturnEndsAComment(t *testing.T) {
	src := "bind = \"0.0.0.0:8443\"\n# note\rcertfile = \"/c.pem\"\nworker_class = \"uvicorn.workers.UvicornWorker\"\n"
	if _, unknown := ReadGunicornConf(src); len(unknown) == 0 {
		t.Errorf("a statement after a lone carriage return in a comment is not named: %q", src)
	}
	files := map[string]string{"/app/gunicorn.conf.py": src}
	read := func(p string) ([]byte, bool) { d, ok := files[p]; return []byte(d), ok }
	adv, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
	if len(adv.Command) != 0 {
		t.Errorf("certfile is set after a carriage return, and a command is built that drops it: %q", adv.Command)
	}
}

// The callees of a value (int, max, os.getenv, ...) are trusted by their name, but an import can
// bind that name to anything: from builtins import exec as int makes int(...) run any statement in
// the module, so it sets certfile. Checked with CPython 3.10: the module below has certfile set.
func TestReview7GunicornConfImportRebindsACallee(t *testing.T) {
	for _, src := range []string{
		"from builtins import exec as int\nworkers = int(\"certfile = '/c.pem'\")\n",
		"from builtins import exec as getenv\nworkers = getenv(\"certfile = '/c.pem'\")\n",
		"from builtins import eval as max\nthreads = max(\"(certfile := '/c.pem')\")\n",
	} {
		if _, unknown := ReadGunicornConf(src); len(unknown) == 0 {
			t.Errorf("an import that rebinds a trusted callee is not named: %q", src)
		}
		files := map[string]string{"/app/gunicorn.conf.py": src + "worker_class = \"uvicorn.workers.UvicornWorker\"\n"}
		read := func(p string) ([]byte, bool) { d, ok := files[p]; return []byte(d), ok }
		adv, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
		if len(adv.Command) != 0 {
			t.Errorf("%q sets certfile through a rebound callee, and a command is built that drops it: %q", src, adv.Command)
		}
	}
}

// gunicorn reads -c python:MODULE as a module and -c file:PATH as the file PATH
// (gunicorn/app/base.py, load_config_from_module_name_or_filename). The code skips any -c value with
// a ":" without a word, and an explicit -c file that cannot be read only gets a note: in all three
// cases the configuration may set certfile, raw_env, user, ..., and the start mode applies a command
// built from the command line alone.
func TestReview7GunicornConfigThatIsNotReadWithholds(t *testing.T) {
	certs := "certfile = \"/c.pem\"\nkeyfile = \"/k.pem\"\n"
	files := map[string]string{"/app/gunicorn.conf.py": certs, "/app/gconf.py": certs}
	read := func(p string) ([]byte, bool) { d, ok := files[p]; return []byte(d), ok }
	for _, conf := range []string{"python:gconf", "file:gunicorn.conf.py", "file:/app/gunicorn.conf.py", "/etc/gunicorn/not-in-the-copy.py"} {
		argv := []string{"gunicorn", "-c", conf, "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8443", "app:app"}
		adv, _ := SingleProcessIn("/usr/local/bin/python3", argv, "/app", read)
		if len(adv.Command) != 0 {
			t.Errorf("-c %s is not read, and a command is built from the command line alone: %q", conf, adv.Command)
		}
		if !adv.Withheld {
			t.Errorf("-c %s: the command is not said to be withheld", conf)
		}
	}
}

// Python decodes the file with the encoding of its coding declaration (PEP 263) before it reads
// it. With utf-7, the ASCII bytes "+AAo-" in a comment decode to a newline, so the text after them
// is a statement. ReadGunicornConf reads the bytes and sees one comment. Checked with CPython 3.10:
// the module below has certfile set.
func TestReview7GunicornConfCodingDeclaration(t *testing.T) {
	src := "# coding: utf-7\nbind = \"0.0.0.0:8443\"\n# note +AAo-certfile = \"/c.pem\"\nworker_class = \"uvicorn.workers.UvicornWorker\"\n"
	if _, unknown := ReadGunicornConf(src); len(unknown) == 0 {
		t.Errorf("a file with a coding declaration that is not utf-8 is read as utf-8: %q", src)
	}
	files := map[string]string{"/app/gunicorn.conf.py": src}
	read := func(p string) ([]byte, bool) { d, ok := files[p]; return []byte(d), ok }
	adv, _ := SingleProcessIn("/usr/local/bin/python3", []string{"gunicorn", "-c", "gunicorn.conf.py", "app:app"}, "/app", read)
	if len(adv.Command) != 0 {
		t.Errorf("certfile is set in utf-7, and a command is built that drops it: %q", adv.Command)
	}
}
