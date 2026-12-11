package observe

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestShebangCommandLine(t *testing.T) {
	execve := []string{"puma", "-t", "2:4", "config.ru"}
	got, ok := shebangCommandLine("#!/usr/local/bin/ruby\nrequire 'x'\n", "/usr/local/bundle/bin/puma", execve)
	want := []string{"/usr/local/bin/ruby", "/usr/local/bundle/bin/puma", "-t", "2:4", "config.ru"}
	if !ok || !slices.Equal(got, want) {
		t.Errorf("got %q, %v; want %q", got, ok, want)
	}
	got, ok = shebangCommandLine("#! /usr/bin/ruby -W0\n", "/b/p", []string{"p", "x"})
	if !ok || !slices.Equal(got, []string{"/usr/bin/ruby", "-W0", "/b/p", "x"}) {
		t.Errorf("with an argument: %q, %v", got, ok)
	}
	for _, tt := range []struct{ name, head string }{
		{"env", "#!/usr/bin/env ruby\n"},
		{"not a script", "\x7fELF...."},
		{"relative", "#!ruby\n"},
		{"empty", "#!\n"},
	} {
		name, head := tt.name, tt.head
		if g, ok := shebangCommandLine(head, "/b/p", execve); ok {
			t.Errorf("%s: %q", name, g)
		}
	}
}

// A script that sets its own process title (puma) leaves /proc with no command line: Observe reads
// the first line of the script (head -c 256) and rebuilds the line the kernel gave it.
func TestObserveScriptWithItsOwnProcessTitle(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/usr/local/bundle/bin/puma", ["puma", "-t", "2:4", "config.ru"]`, 1)
	s.d.files["/usr/local/bundle/bin/puma"] = entry{data: "#!/usr/local/bin/ruby\nrequire 'puma'\n", mode: 0755}
	s.d.files["/usr/local/bin/ruby"] = entry{data: "rb", mode: 0755}
	s.d.exec["readlink /proc/11/exe"] = "/usr/local/bin/ruby\n"
	s.d.exec["cat /proc/11/cmdline"] = "puma 6.4.0 (tcp://0.0.0.0:9292) [app]\x00\x00"
	s.d.exec["head -c 256 /usr/local/bundle/bin/puma"] = "#!/usr/local/bin/ruby\nrequire 'puma'\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "argv", res.Argv, []string{"/usr/local/bin/ruby", "/usr/local/bundle/bin/puma", "-t", "2:4", "config.ru"})
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "sets its own process title") {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

// When the first line of the script cannot be read, the command line execve was given is kept and
// the old warning says so: nothing is invented.
func TestObserveScriptWithItsOwnProcessTitleUnreadable(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt = strings.Replace(sceneTrace, `"/usr/bin/app", ["app", "--serve"]`, `"/usr/local/bundle/bin/puma", ["puma", "-t", "2:4", "config.ru"]`, 1)
	s.d.files["/usr/local/bundle/bin/puma"] = entry{data: "#!/usr/local/bin/ruby\n", mode: 0755}
	s.d.files["/usr/local/bin/ruby"] = entry{data: "rb", mode: 0755}
	s.d.exec["readlink /proc/11/exe"] = "/usr/local/bin/ruby\n"
	s.d.exec["cat /proc/11/cmdline"] = "puma 6.4.0 (tcp://0.0.0.0:9292) [app]\x00\x00"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "argv", res.Argv, []string{"puma", "-t", "2:4", "config.ru"})
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "differs from the one execve was given") {
		t.Errorf("warnings = %q", res.Warnings)
	}
}

// The files of Options.ReadFiles are read from the running container: the entrypoint script of the
// image is not one the program reached, so the sysroot has not got it. A file that is missing is
// not in the result; one that exists and cannot be read says why.
func TestObserveReadFiles(t *testing.T) {
	s := newScene(t)
	script := "#!/bin/sh\nexec \"$@\"\n"
	s.o.ReadFiles = []string{"/usr/local/sbin/docker-entrypoint.sh", "/usr/local/bin/docker-entrypoint.sh", "/usr/bin/big.sh", "/usr/bin/fifo.sh"}
	s.d.exec[strings.Join(readFileCmd("/usr/local/sbin/docker-entrypoint.sh"), " ")] = "M\n"
	s.d.exec[strings.Join(readFileCmd("/usr/local/bin/docker-entrypoint.sh"), " ")] = "F\n" + script
	s.d.exec[strings.Join(readFileCmd("/usr/bin/big.sh"), " ")] = "F\n" + strings.Repeat("x", MaxReadFile+1)
	s.d.exec[strings.Join(readFileCmd("/usr/bin/fifo.sh"), " ")] = "N\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ImageFiles) != 3 || string(res.ImageFiles["/usr/local/bin/docker-entrypoint.sh"].Data) != script {
		t.Errorf("ImageFiles = %v", res.ImageFiles)
	}
	if _, found := res.ImageFiles["/usr/local/sbin/docker-entrypoint.sh"]; found {
		t.Errorf("a missing file is in the result")
	}
	if w := res.ImageFiles["/usr/bin/big.sh"].Why; !strings.Contains(w, "larger") {
		t.Errorf("big: %q", w)
	}
	if w := res.ImageFiles["/usr/bin/fifo.sh"].Why; !strings.Contains(w, "not a regular file") {
		t.Errorf("fifo: %q", w)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("reading files is silent: %q", res.Warnings)
	}
}

// A read that never ends (a FIFO that was not caught, a stuck mount) stops at the timeout, and the
// file is given as existing and unread: the caller fails closed.
func TestObserveReadFilesTimeout(t *testing.T) {
	old := readFileTimeout
	readFileTimeout = 50 * time.Millisecond
	defer func() { readFileTimeout = old }()
	s := newScene(t)
	s.o.ReadFiles = []string{"/usr/bin/hang.sh"}
	s.d.blockExec = "hang.sh"
	// the context is the net: without the timeout of the read the observation ends in its error
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := s.observe(t, ctx)
	if err != nil {
		t.Fatal(err)
	}
	got, found := res.ImageFiles["/usr/bin/hang.sh"]
	if !found || got.Data != nil || !strings.Contains(got.Why, "could not be asked") {
		t.Errorf("ImageFiles = %v", res.ImageFiles)
	}
}
