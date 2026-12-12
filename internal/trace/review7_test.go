package trace

import (
	"slices"
	"strings"
	"testing"
)

// Python ends a line at a lone carriage return too (the tokenizer translates \r and \r\n to \n),
// so a comment ends there and the text after it is a statement. ReadGunicornConf ends a comment only
// at \n: the statement that follows the \r is hidden, and the command is built with certfile dropped.
// Checked with CPython 3.10: a module "# note\rcertfile = '/c.pem'\n" has certfile set.
func TestGunicornConfCarriageReturnEndsAComment(t *testing.T) {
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
func TestGunicornConfImportRebindsACallee(t *testing.T) {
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
func TestGunicornConfigThatIsNotReadWithholds(t *testing.T) {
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
func TestGunicornConfCodingDeclaration(t *testing.T) {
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

// the file is read as Python reads it, and what cannot be read that way is named
func TestGunicornConfReadAsPythonReads(t *testing.T) {
	for _, c := range []struct {
		name, src string
		unknown   bool
	}{
		{"a NUL byte in a comment", "bind = \"0.0.0.0:80\"\n# note\x00\n", true},
		{"utf-8 declared", "# -*- coding: utf-8 -*-\nbind = \"0.0.0.0:80\"\n", false},
		{"UTF8 declared on line 2", "#!/usr/bin/env python\n# vim: set fileencoding=UTF8 :\nbind = \"0.0.0.0:80\"\n", false},
		{"ascii declared", "# coding=ascii\nbind = \"0.0.0.0:80\"\n", false},
		{"latin-1 declared", "# coding: latin-1\nbind = \"0.0.0.0:80\"\n", true},
		{"utf-16 declared on line 2", "\n# coding: utf-16\nbind = \"0.0.0.0:80\"\n", true},
		{"a declaration on line 3 is not one", "\n\n# coding: utf-16\nbind = \"0.0.0.0:80\"\n", false},
		{"a file with CRLF lines", "bind = \"0.0.0.0:80\"\r\nworkers = 2\r\n", false},
		{"a backslash and CRLF", "workers = \\\r\n  2\r\n", false},
		{"a lone CR after a statement", "workers = 2\rcertfile = \"x\"\n", true},
	} {
		if _, unknown := ReadGunicornConf(c.src); (len(unknown) > 0) != c.unknown {
			t.Errorf("%s: %q: unknown = %q", c.name, c.src, unknown)
		}
	}
}

// importing a module runs its code, which can set any name of the file: only a few modules of the
// standard library are imported, and a name a value calls is bound to what it names
func TestGunicornConfImportsOfModules(t *testing.T) {
	for _, c := range []struct {
		src  string
		want []string
	}{
		{"import os\nimport multiprocessing\nimport sys, math\nfrom os import environ, getenv\nfrom os import path\n", nil},
		{"import settings\n", []string{"the import of the module settings"}},
		{"import os, settings\n", []string{"the import of the module settings"}},
		{"from settings import workers\n", []string{"the import of the module settings"}},
		{"from . import settings\n", []string{"the import of the module ."}},
		{"from os import environ as int\n", []string{"the name int (a function the file calls) bound by an import"}},
		{"import sys as os\n", []string{"the name os (a function the file calls) bound by an import"}},
		{"from sys import exit as max\n", []string{"the name max (a function the file calls) bound by an import"}},
		{"from os import getenv as environ\n", []string{"the name environ (a function the file calls) bound by an import"}},
	} {
		if _, got := ReadGunicornConf(c.src); !slices.Equal(got, c.want) {
			t.Errorf("%q: unknown = %q, want %q", c.src, got, c.want)
		}
	}
}

// the configuration file that gunicorn loads and that was not read withholds: the default file
// that exists and cannot be read, and an explicit one with a path that is not looked for
func TestGunicornConfigThatExistsAndIsNotReadWithholds(t *testing.T) {
	argv := []string{"gunicorn", "-k", "uvicorn.workers.UvicornWorker", "-b", "0.0.0.0:8443", "app:app"}
	unreadable := func(string) ([]byte, bool) { return []byte{}, false }
	missing := func(string) ([]byte, bool) { return nil, false }
	adv, _ := SingleProcessIn("/usr/local/bin/python3", argv, "/app", unreadable)
	if len(adv.Command) != 0 || !adv.Withheld || !strings.Contains(adv.Unknown, "gunicorn.conf.py") {
		t.Errorf("the default file that cannot be read: %+v", adv)
	}
	adv, _ = SingleProcessIn("/usr/local/bin/python3", argv, "/app", missing)
	if len(adv.Command) == 0 || adv.Withheld {
		t.Errorf("the default file that is missing: %+v", adv)
	}
	argv = append([]string{"gunicorn", "-c", "/etc/${CONF}.py"}, argv[1:]...)
	adv, _ = SingleProcessIn("/usr/local/bin/python3", argv, "/app", missing)
	if len(adv.Command) != 0 || !adv.Withheld {
		t.Errorf("a -c path with a $: %+v", adv)
	}
}

// -c file:PATH is the file PATH: it is read, and a clean file leaves the command
func TestGunicornConfFilePrefixIsStripped(t *testing.T) {
	files := map[string]string{"/app/g.py": "workers = 3\nbind = \"0.0.0.0:9000\"\n"}
	read := func(p string) ([]byte, bool) { d, ok := files[p]; return []byte(d), ok }
	argv := []string{"gunicorn", "-c", "file:g.py", "-k", "uvicorn.workers.UvicornWorker", "app:app"}
	adv, _ := SingleProcessIn("/usr/local/bin/python3", argv, "/app", read)
	if adv.Withheld || len(adv.Command) == 0 || !slices.Contains(adv.Command, "9000") {
		t.Errorf("-c file:g.py: %+v", adv)
	}
}

// -c python:MODULE is a module that is never read, with or without a reader of files
func TestGunicornConfPythonModuleWithoutAReaderWithholds(t *testing.T) {
	argv := []string{"gunicorn", "-c", "python:gconf", "-k", "uvicorn.workers.UvicornWorker", "app:app"}
	adv, _ := SingleProcessIn("/usr/local/bin/python3", argv, "/app", nil)
	if len(adv.Command) != 0 || !adv.Withheld {
		t.Errorf("-c python:gconf: %+v", adv)
	}
}
