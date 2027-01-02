package cmd

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A console whose only finding cannot be repaired leaves a finding: the exit status is 1, and the
// help says so (it used to say 0 when every repairable finding was repaired, which a reader took
// to cover this case).
func TestHelpExitStatusOfANonRepairableFinding(t *testing.T) {
	h := newHarness(t)
	if code := h.run("diagnose", "--console", consoleFile(t, "kernelcrash_wildfly.txt")); code != 1 {
		t.Errorf("exit %d, a finding that cannot be repaired remains", code)
	}
	var b strings.Builder
	h.app.usage(&b)
	help := strings.Join(strings.Fields(b.String()), " ")
	want := "1 when something remains (a finding that cannot be repaired, a repair that did not work, or a repairable finding without --repair) or when the console cannot be read"
	if !strings.Contains(help, want) {
		t.Errorf("the help does not say when diagnose exits 1:\n%s", b.String())
	}
}

// A second run of diagnose --repair on a console made after the first repair (the failure is still
// there) copies nothing: the exit status is 1 and the output does not say that the file was copied.
func TestSecondRepairOfTheSameFailureExitsOne(t *testing.T) {
	h := newHarness(t)
	pkg := filepath.Join(h.dir, "pkg")
	p := "/opt/keycloak/lib/lib/main/io.micrometer.micrometer-commons-1.17.1.jar"
	if err := os.MkdirAll(filepath.Join(pkg, "sysroot", filepath.Dir(p)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "sysroot", p), []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.app.Images = &diagImage{files: map[string]string{p: "jar"}}
	code := h.run("diagnose", "--console", consoleFile(t, "missingfile_keycloak.txt"), "--package", pkg, "--image", "kc", "--repair")
	out := h.stdout.String()
	if code != 1 || strings.Contains(out, "copied") || !strings.Contains(out, "0 repaired, 1 remaining") || !strings.Contains(out, "if this console comes from a run made after the file was put there, the failure is not a missing file") {
		t.Errorf("exit %d with the file already in the package and the failure still in the console:\n%s", code, out)
	}
}

// zeros is a file that never ends; it counts what was read from it.
type zeros struct{ n int64 }

func (z *zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	z.n += int64(len(p))
	return len(p), nil
}

func (z *zeros) Close() error { return nil }

// A console file larger than the limit is refused after maxConsole+1 bytes were read: the file is
// not read whole before the size is checked.
func TestDiagnoseConsoleFileIsReadThroughALimit(t *testing.T) {
	h := newHarness(t)
	z := &zeros{}
	h.app.OpenFile = func(string) (io.ReadCloser, error) { return z, nil }
	h.app.ReadFile = func(string) ([]byte, error) {
		t.Error("the console was read whole with ReadFile")
		return nil, errors.New("no")
	}
	code := h.run("diagnose", "--console", "huge.txt")
	if code != 1 || !strings.Contains(h.stderr.String(), "larger than") {
		t.Errorf("exit %d, stderr %q", code, h.stderr.String())
	}
	if z.n > maxConsole+1 {
		t.Errorf("%d bytes were read, the limit is %d", z.n, maxConsole)
	}
}

// An App with no way to open a file refuses the console file with a message, and exits 1.
func TestDiagnoseWithoutAWayToOpenAFile(t *testing.T) {
	h := newHarness(t)
	h.app.OpenFile = nil
	// a missing guard would be a nil function call: it is reported as a failed assertion
	defer func() {
		if p := recover(); p != nil {
			t.Errorf("diagnose without OpenFile panicked: %v", p)
		}
	}()
	code := h.run("diagnose", "--console", "any.txt")
	if code != 1 || !strings.Contains(h.stderr.String(), "no way to open a file") {
		t.Errorf("exit %d, stderr %q", code, h.stderr.String())
	}
}
