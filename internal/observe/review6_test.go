package observe

import (
	"context"
	"strings"
	"testing"
)

// A regular file without an execute bit is told apart (P) from one that has it (F): docker skips
// it when it looks a bare entrypoint up in the PATH.
func TestObserveReadFilesTellsAFileWithoutAnExecuteBit(t *testing.T) {
	s := newScene(t)
	s.o.ReadFiles = []string{"/usr/bin/x.sh", "/usr/local/bin/x.sh"}
	s.d.exec[strings.Join(readFileCmd("/usr/bin/x.sh"), " ")] = "P\n#!/bin/sh\n"
	s.d.exec[strings.Join(readFileCmd("/usr/local/bin/x.sh"), " ")] = "F\n#!/bin/sh\n"
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if f := res.ImageFiles["/usr/bin/x.sh"]; !f.NotExecutable || string(f.Data) != "#!/bin/sh\n" {
		t.Errorf("without the bit: %+v", f)
	}
	if f := res.ImageFiles["/usr/local/bin/x.sh"]; f.NotExecutable || string(f.Data) != "#!/bin/sh\n" {
		t.Errorf("with the bit: %+v", f)
	}
}

// An exec that fails (no sh in the image, exit 127) is not a timeout and is not said to be one;
// the file may exist, and the reads that follow are not waited for one by one.
func TestObserveReadFilesWhenTheExecFails(t *testing.T) {
	s := newScene(t)
	s.o.ReadFiles = []string{"/usr/bin/a.sh", "/usr/local/bin/a.sh"}
	// no answer is set for the first: the fake exec fails for it
	s.d.exec[strings.Join(readFileCmd("/usr/local/bin/a.sh"), " ")] = "F\n#!/bin/sh\n"
	var asked []string
	s.d.onExec = func(cmd string) { asked = append(asked, cmd) }
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	first := res.ImageFiles["/usr/bin/a.sh"]
	if !first.Maybe || !strings.Contains(first.Why, "could not be asked for: ") || strings.Contains(first.Why, "within") {
		t.Errorf("first: %+v", first)
	}
	second, found := res.ImageFiles["/usr/local/bin/a.sh"]
	if !found || !second.Maybe || second.Data != nil {
		t.Errorf("second: %+v, %v", second, found)
	}
	for _, c := range asked {
		if strings.Contains(c, "/usr/local/bin/a.sh") {
			t.Errorf("the second file was asked for after the first had no answer: %q", c)
		}
	}
}

// docker looks the entrypoint up as the user of the image: a file that root may execute is asked
// about again as that user, and an answer that cannot be had says that the file may exist
func TestReadImageFileAsksTheUserOfTheImage(t *testing.T) {
	s := newScene(t)
	path := "/usr/bin/x.sh"
	rootCmd := strings.Join(readFileCmd(path), " ")
	userCmd := strings.Join([]string{"sh", "-c", `if [ -x "$1" ]; then echo X; else echo N; fi`, "sh", path}, " ")
	s.d.exec[rootCmd] = "F\n#!/bin/sh\n"
	r := &run{d: s.d}
	// no user: one question
	if f, _ := r.readImageFile(context.Background(), "id", path, ""); f.NotExecutable || f.Maybe {
		t.Errorf("root: %+v", f)
	}
	// the user may not execute it
	s.d.exec[userCmd] = "N\n"
	if f, _ := r.readImageFile(context.Background(), "id", path, "app"); !f.NotExecutable || f.Maybe {
		t.Errorf("the user may not: %+v", f)
	}
	s.d.exec[userCmd] = "X\n"
	if f, _ := r.readImageFile(context.Background(), "id", path, "app"); f.NotExecutable || f.Maybe {
		t.Errorf("the user may: %+v", f)
	}
	delete(s.d.exec, userCmd)
	if f, found := r.readImageFile(context.Background(), "id", path, "app"); !found || !f.Maybe || f.Data != nil {
		t.Errorf("no answer as the user: %+v", f)
	}
}

// the user of the image is asked as it is written, group included, and a uid with no name too; root is not asked twice
func TestReadImageFileAsksTheImageUserAsWritten(t *testing.T) {
	path := "/usr/bin/y.sh"
	for _, c := range []struct {
		user   string
		asked  string
		second bool
	}{
		{"app:staff", "app:staff", true},
		{"1000", "1000", true},
		{"1000:1000", "1000:1000", true},
		{"", "", false},
		{"root", "", false},
		{"0", "", false},
		{"0:0", "", false},
	} {
		s := newScene(t)
		s.d.exec[strings.Join(readFileCmd(path), " ")] = "F\n#!/bin/sh\n"
		userCmd := strings.Join([]string{"sh", "-c", `if [ -x "$1" ]; then echo X; else echo N; fi`, "sh", path}, " ")
		s.d.exec[userCmd] = "X\n"
		var users []string
		s.d.onExec = func(cmd string) {
			if cmd == userCmd {
				users = append(users, "asked")
			}
		}
		r := &run{d: s.d}
		before := len(s.d.users)
		r.readImageFile(context.Background(), "id", path, c.user)
		got := s.d.users[before:]
		if c.second && (len(got) != 2 || got[1] != c.asked) || !c.second && len(got) != 1 {
			t.Errorf("user %q: exec users %q", c.user, got)
		}
		_ = users
	}
}
