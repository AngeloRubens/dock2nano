package observe

import (
	"context"
	"slices"
	"strings"
	"testing"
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
// image is not one the program reached, so the sysroot has not got it.
func TestObserveReadFiles(t *testing.T) {
	s := newScene(t)
	s.o.ReadFiles = []string{"/usr/local/sbin/docker-entrypoint.sh", "/usr/local/bin/docker-entrypoint.sh", "/usr/bin/big.sh"}
	s.d.exec["head -c 65537 /usr/local/bin/docker-entrypoint.sh"] = "#!/bin/sh\nexec \"$@\"\n"
	s.d.exec["head -c 65537 /usr/bin/big.sh"] = strings.Repeat("x", 65537)
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ImageFiles) != 1 || string(res.ImageFiles["/usr/local/bin/docker-entrypoint.sh"]) != "#!/bin/sh\nexec \"$@\"\n" {
		t.Errorf("ImageFiles = %q", res.ImageFiles)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("a file that is missing or too large is silent: %q", res.Warnings)
	}
}
