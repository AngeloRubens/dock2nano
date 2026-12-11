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
