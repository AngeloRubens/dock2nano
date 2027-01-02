package observe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A directory above a carried file that is a link to /dev/shm must not make the observation fail:
// nobody asked for it, and an empty file cannot take the place of a directory.
func TestADirectoryLinkToDevDoesNotFailTheObservation(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/app/shm/x", O_RDONLY) = 8` + "\n"
	s.d.files["/app/shm"] = entry{link: "/dev/shm"}
	s.d.files["/app/shm/x"] = entry{data: "x"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatalf("the observation failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(res.Sysroot, "app/shm/x")); err != nil {
		t.Errorf("app/shm/x: %v", err)
	}
	equal(t, "warnings", res.Warnings, []string(nil))
}

// The directories above the carried paths are asked for once in an observation: the call that
// carries the interpreters does not ask again for the ones the first call asked for.
func TestProbesAreAskedOncePerObservation(t *testing.T) {
	s := newScene(t)
	s.d.files["/usr/bin/app"] = entry{data: "#!/usr/bin/sh\necho hi\n", mode: 0755}
	s.d.files["/usr/bin/sh"] = entry{data: "sh", mode: 0755}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(s.d.copied, "/usr/bin/sh") {
		t.Fatalf("the interpreter was not carried: %v", s.d.copied)
	}
	for _, dir := range []string{"/usr", "/usr/bin"} {
		n := 0
		for _, c := range s.d.copied {
			if c == dir {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s was asked for %d times, want 1; copied = %v", dir, n, s.d.copied)
		}
	}
}

// observeDeep observes a scene with a file five directories down, with the cap on the probes
// set to limit, and gives the number of docker cp calls and the warnings.
func observeDeep(t *testing.T, limit int) (int, []string) {
	t.Helper()
	old := maxProbes
	maxProbes = limit
	defer func() { maxProbes = old }()
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/p/q/r/s/f", O_RDONLY) = 8` + "\n"
	s.d.files["/p/q/r/s/f"] = entry{data: "f"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(s.d.copied), res.Warnings
}

// Past the cap no more directories are asked for, and one warning says how many were left out.
func TestProbesStopAtTheCapAndTheWarningSaysHowManyWereLeftOut(t *testing.T) {
	full, fullWarnings := observeDeep(t, 100000)
	for _, w := range fullWarnings {
		if strings.Contains(w, "were not asked for") {
			t.Errorf("a warning about the cap without a cap: %q", w)
		}
	}
	capped, warnings := observeDeep(t, 3)
	left := full - capped
	if left <= 0 {
		t.Fatalf("docker cp was called %d times with the cap and %d without it", capped, full)
	}
	want := fmt.Sprintf("%d directories above the carried paths were not asked for, because 3 were asked for already, which is the most: a directory among them that is a link may not be kept as a link", left)
	n := 0
	for _, w := range warnings {
		if strings.Contains(w, "were not asked for") {
			n++
			equal(t, "the warning", w, want)
		}
	}
	if n != 1 {
		t.Errorf("%d warnings about the cap, want 1: %q", n, warnings)
	}
}

// A directory above a carried path that is a link to a path that is not there says nothing: nobody
// asked for the link or for what it leads to.
func TestAProbeThatLeadsToAMissingTargetSaysNothing(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/app/lnk/x", O_RDONLY) = 8` + "\n"
	s.d.files["/app/lnk"] = entry{link: "/nowhere"}
	s.d.files["/app/lnk/x"] = entry{data: "x"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings", res.Warnings, []string(nil))
}

// A directory above a carried path that is a link to a path that was asked for and could not be
// carried: the path that was asked for is said, the name that is only a probe is not.
func TestAProbeThatLeadsToAPathNotCarriedIsNotNamed(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/gone", O_RDONLY) = 8` + "\n" +
		`11 openat(AT_FDCWD, "/app/lnk/x", O_RDONLY) = 9` + "\n"
	s.d.files["/app/lnk"] = entry{link: "/gone"}
	s.d.files["/app/lnk/x"] = entry{data: "x"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	said := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "/app/lnk") {
			t.Errorf("a name that nobody asked for is in a warning: %q", w)
		}
		if strings.Contains(w, NoteNotCarried+"/gone") {
			said = true
		}
	}
	if !said {
		t.Errorf("the path that was asked for is not said: %q", res.Warnings)
	}
}

// A directory above a carried path that is a socket or a pipe (it cannot be, but docker cp does not
// make a directory of it) says nothing either.
func TestAProbeThatIsNeitherFileDirectoryNorLinkSaysNothing(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/sock/a", O_RDONLY) = 8` + "\n" +
		`11 openat(AT_FDCWD, "/fifo/b", O_RDONLY) = 9` + "\n"
	s.d.files["/sock"] = entry{socket: true}
	s.d.files["/sock/a"] = entry{data: "a"}
	s.d.files["/fifo"] = entry{fifo: true}
	s.d.files["/fifo/b"] = entry{data: "b"}
	res, err := s.observe(t, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "warnings", res.Warnings, []string(nil))
}

// What a directory that is a link leads to is asked for with the directories above it: one of them
// can be a link too.
func TestTheDirectoriesAboveTheTargetOfALinkAreAskedFor(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/app/l/x", O_RDONLY) = 8` + "\n"
	s.d.files["/app/l"] = entry{link: "/opt/d1/d2/real"}
	s.d.files["/app/l/x"] = entry{data: "x"}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(s.d.copied, "/opt/d1/d2") {
		t.Errorf("/opt/d1/d2 was not asked for: %v", s.d.copied)
	}
}

// The directories above the paths are asked for after all the paths that are known: a file written
// in a directory that is a link is moved to where the link leads when the link is found.
func TestProbesAreAskedAfterTheKnownPaths(t *testing.T) {
	s := newScene(t)
	s.d.traceTxt += `11 openat(AT_FDCWD, "/a/f", O_RDONLY) = 8` + "\n" +
		`11 openat(AT_FDCWD, "/b/g", O_RDONLY) = 9` + "\n"
	s.d.files["/a/f"] = entry{data: "f"}
	s.d.files["/b/g"] = entry{data: "g"}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	last := slices.Index(s.d.copied, "/b/g")
	probe := slices.Index(s.d.copied, "/a")
	if last < 0 || probe < 0 || probe < last {
		t.Errorf("/a was asked for at %d, before the path /b/g at %d: %v", probe, last, s.d.copied)
	}
}

// A probe that fails for a reason other than a missing path (docker cp refused for a moment) is
// asked one more time by the next call, and not a third time.
func TestAProbeThatFailedOnceIsAskedOneMoreTime(t *testing.T) {
	s := newScene(t)
	s.d.files["/usr/bin/app"] = entry{data: "#!/usr/bin/sh\necho hi\n", mode: 0755}
	s.d.files["/usr/bin/sh"] = entry{data: "sh", mode: 0755}
	s.d.cpErr = map[string]error{"/usr": errors.New("docker cp: exit status 1: Error response from daemon: busy")}
	s.d.onTar = func(p string) {
		if p == "/usr" && len(s.d.cpErr) > 0 && countOf(s.d.copied, "/usr") > 1 {
			delete(s.d.cpErr, "/usr")
		}
	}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := countOf(s.d.copied, "/usr"); n != 2 {
		t.Errorf("/usr was asked for %d times, want 2 (the second answer stays); copied = %v", n, s.d.copied)
	}
}

// A probe that fails every time is asked once more and then left: not a third time.
func TestAProbeThatFailsTwiceIsNotAskedAThirdTime(t *testing.T) {
	s := newScene(t)
	s.d.files["/usr/bin/app"] = entry{data: "#!/usr/bin/sh\necho hi\n", mode: 0755}
	// the interpreter is a script of another one: three calls ask for /usr
	s.d.files["/usr/bin/sh"] = entry{data: "#!/usr/bin/sh2\n", mode: 0755}
	s.d.files["/usr/bin/sh2"] = entry{data: "sh2", mode: 0755}
	s.d.cpErr = map[string]error{"/usr": errors.New("docker cp: exit status 1: Error response from daemon: busy")}
	if _, err := s.observe(t, context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := countOf(s.d.copied, "/usr"); n != 2 {
		t.Errorf("/usr was asked for %d times, want 2; copied = %v", n, s.d.copied)
	}
}

func countOf(list []string, want string) int {
	n := 0
	for _, c := range list {
		if c == want {
			n++
		}
	}
	return n
}
