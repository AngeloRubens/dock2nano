package cmd

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// diagImage is an image that holds a few files, for diagnose --repair.
type diagImage struct {
	files    map[string]string
	creates  int
	removed  int
	copyPath []string
}

func (d *diagImage) Create(ctx context.Context, o docker.CreateOptions) (string, error) {
	d.creates++
	return "c1", nil
}

func (d *diagImage) Start(ctx context.Context, id string) error { return nil }

func (d *diagImage) Wait(ctx context.Context, id string) (int, error) { return 0, nil }

func (d *diagImage) Logs(ctx context.Context, id string) ([]byte, error) {
	var b strings.Builder
	for p := range d.files {
		b.WriteString(p + "\n")
	}
	return []byte(b.String()), nil
}

func (d *diagImage) Remove(ctx context.Context, id string, force bool) error {
	d.removed++
	return nil
}

func (d *diagImage) CopyTar(ctx context.Context, id, p string, w io.Writer) error {
	d.copyPath = append(d.copyPath, p)
	data, ok := d.files[p]
	if !ok {
		return errors.New("Could not find the file " + p)
	}
	tw := tar.NewWriter(w)
	if err := tw.WriteHeader(&tar.Header{Name: filepath.Base(p), Mode: 0644, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	if _, err := io.WriteString(tw, data); err != nil {
		return err
	}
	return tw.Close()
}

func consoleFile(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join("..", "internal", "diagnose", "testdata", name)
}

func TestDiagnoseUsageErrorsExitTwo(t *testing.T) {
	for _, args := range [][]string{
		{"diagnose"},
		{"diagnose", "--console", ""},
		{"diagnose", "--console", "x", "--repair"},
		{"diagnose", "--console", "x", "--repair", "--package", "p"},
		{"diagnose", "--console", "x", "--repair", "--image", "i"},
		{"diagnose", "--console", "x", "--package", "p"},
		{"diagnose", "--console", "x", "--image", "i"},
		{"diagnose", "--console", "x", "--nope"},
		{"diagnose", "--console", "x", "extra"},
	} {
		h := newHarness(t)
		if code := h.run(args...); code != 2 {
			t.Errorf("%v: exit %d, want 2 (stderr %q)", args, code, h.stderr.String())
		}
		if h.stdout.Len() != 0 {
			t.Errorf("%v: stdout %q", args, h.stdout.String())
		}
	}
}

func TestDiagnoseHealthyConsole(t *testing.T) {
	h := newHarness(t)
	if code := h.run("diagnose", "--console", consoleFile(t, "healthy_keycloak.txt")); code != 0 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	if got := h.stdout.String(); got != "console has output but no known pattern: no known failure found in the console\n" {
		t.Errorf("stdout %q", got)
	}
}

// The last line says what the console held when no failure is known: nothing, only the network
// lines of the guest, or output (consoles of the corpus run v3, see internal/diagnose/testdata).
func TestDiagnoseSaysWhatTheConsoleHeld(t *testing.T) {
	for _, c := range []struct{ file, want string }{
		{"networkonly_mosquitto.txt", "console has only the network lines of the guest"},
		{"output_wordpress_apache.txt", "console has output but no known pattern"},
		{"", "console empty"},
	} {
		h := newHarness(t)
		path := filepath.Join(h.dir, "empty.txt")
		if c.file != "" {
			path = consoleFile(t, c.file)
		} else if err := os.WriteFile(path, []byte("\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if code := h.run("diagnose", "--console", path); code != 0 {
			t.Fatalf("%s: exit %d: %s", c.file, code, h.stderr.String())
		}
		if got := h.stdout.String(); !strings.HasPrefix(got, c.want) || strings.Contains(got, "finding 1") {
			t.Errorf("%s: stdout %q, want it to start with %q", c.file, got, c.want)
		}
	}
}

func TestDiagnosePrintsTheBlock(t *testing.T) {
	h := newHarness(t)
	code := h.run("diagnose", "--console", consoleFile(t, "sharedlib_payara.txt"))
	if code != 1 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	out := h.stdout.String()
	for _, want := range []string{
		"finding 1: sharedlib\n",
		"  evidence (line 1): : error while loading shared libraries: libjli.so: cannot open shared object file: No such file or directory\n",
		"  path: libjli.so\n",
		"  meaning: ",
		"  advice: ",
		"A directory that is a link",
		"  repair: not tried (give --repair with --package and --image)\n",
		"1 finding, 0 repaired, 1 remaining\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "did not run ops") {
		t.Errorf("it says to run ops again with no repair:\n%s", out)
	}
}

func TestDiagnoseNotRepairableExitsOne(t *testing.T) {
	h := newHarness(t)
	if code := h.run("diagnose", "--console", consoleFile(t, "kernelcrash_wildfly.txt")); code != 1 {
		t.Fatalf("exit %d", code)
	}
	out := h.stdout.String()
	if !strings.Contains(out, "finding 1: kernelcrash\n") || strings.Contains(out, "repair:") || !strings.Contains(out, "1 finding, 0 repaired, 1 remaining\n") {
		t.Errorf("stdout:\n%s", out)
	}
}

func TestDiagnoseReadsStandardInput(t *testing.T) {
	h := newHarness(t)
	h.app.Stdin = strings.NewReader("java.nio.file.NoSuchFileException: /opt/a.jar\n")
	if code := h.run("diagnose", "--console", "-"); code != 1 {
		t.Fatalf("exit %d: %s", code, h.stderr.String())
	}
	if !strings.Contains(h.stdout.String(), "path: /opt/a.jar\n") {
		t.Errorf("stdout:\n%s", h.stdout.String())
	}
}

func TestDiagnoseUnreadableConsole(t *testing.T) {
	h := newHarness(t)
	if code := h.run("diagnose", "--console", filepath.Join(h.dir, "nothing.txt")); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(h.stderr.String(), "reading the console") {
		t.Errorf("stderr %q", h.stderr.String())
	}
}

func TestDiagnoseRepairs(t *testing.T) {
	h := newHarness(t)
	pkg := filepath.Join(h.dir, "pkg")
	if err := os.MkdirAll(filepath.Join(pkg, "sysroot"), 0o755); err != nil {
		t.Fatal(err)
	}
	img := &diagImage{files: map[string]string{"/opt/keycloak/lib/lib/main/io.micrometer.micrometer-commons-1.17.1.jar": "jar"}}
	h.app.Images = img
	code := h.run("diagnose", "--console", consoleFile(t, "missingfile_keycloak.txt"), "--package", pkg, "--image", "kc", "--repair")
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, h.stderr.String(), h.stdout.String())
	}
	data, err := os.ReadFile(filepath.Join(pkg, "sysroot", "opt/keycloak/lib/lib/main/io.micrometer.micrometer-commons-1.17.1.jar"))
	if err != nil || string(data) != "jar" {
		t.Fatalf("%q %v", data, err)
	}
	out := h.stdout.String()
	for _, want := range []string{
		"  repair: copied /opt/keycloak/lib/lib/main/io.micrometer.micrometer-commons-1.17.1.jar\n",
		"1 finding, 1 repaired (missingfile /opt/keycloak/lib/lib/main/io.micrometer.micrometer-commons-1.17.1.jar), 0 remaining\n",
		"dock2nano did not run ops: run ops again",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	// the second run (the console of a run made after the repair shows the same failure) finds
	// the file in the package, asks docker for nothing, writes nothing: that is not a repair, so
	// the finding remains and the exit status is 1
	img.copyPath = nil
	h.stdout.Reset()
	code = h.run("diagnose", "--console", consoleFile(t, "missingfile_keycloak.txt"), "--package", pkg, "--image", "kc", "--repair")
	out = h.stdout.String()
	if code != 1 || len(img.copyPath) != 0 || !strings.Contains(out, "already in the package") || strings.Contains(out, "repair: copied") || !strings.Contains(out, "1 finding, 0 repaired, 1 remaining\n") {
		t.Errorf("exit %d, copies %v:\n%s", code, img.copyPath, out)
	}
}

func TestDiagnoseRepairThatFailsExitsOne(t *testing.T) {
	h := newHarness(t)
	pkg := filepath.Join(h.dir, "pkg")
	if err := os.MkdirAll(filepath.Join(pkg, "sysroot"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.app.Images = &diagImage{files: map[string]string{}}
	code := h.run("diagnose", "--console", consoleFile(t, "missingfile_keycloak.txt"), "--package", pkg, "--image", "kc", "--repair")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	out := h.stdout.String()
	if !strings.Contains(out, "  repair: not repaired: ") || !strings.Contains(out, "1 finding, 0 repaired, 1 remaining\n") || strings.Contains(out, "did not run ops") {
		t.Errorf("stdout:\n%s", out)
	}
}

func TestDiagnoseMixedFindings(t *testing.T) {
	h := newHarness(t)
	pkg := filepath.Join(h.dir, "pkg")
	if err := os.MkdirAll(filepath.Join(pkg, "sysroot"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.app.Images = &diagImage{files: map[string]string{"/opt/a.jar": "a"}}
	text := "java.nio.file.NoSuchFileException: /opt/a.jar\n" + "Cannot run program \"x\"\n"
	p := h.write("console.txt", text)
	code := h.run("diagnose", "--console", p, "--package", pkg, "--image", "i", "--repair")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(h.stdout.String(), "2 findings, 1 repaired (missingfile /opt/a.jar), 1 remaining\n") {
		t.Errorf("stdout:\n%s", h.stdout.String())
	}
}

func TestUsageNamesDiagnose(t *testing.T) {
	h := newHarness(t)
	if code := h.run("help"); code != 0 {
		t.Fatal(code)
	}
	for _, w := range []string{"dock2nano diagnose --console FILE", "--repair", "never runs ops"} {
		if !strings.Contains(h.stdout.String(), w) {
			t.Errorf("the help lacks %q", w)
		}
	}
}

// verifySummaryRe reads the pattern of the summary line from scripts/verify.sh (the only place of it):
// verify.sh decides from it whether a repair happened, so the wording of printDiagnosis must keep matching it.
func verifySummaryRe(t *testing.T) *regexp.Regexp {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "scripts", "verify.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "summary_re='") {
			pat := strings.TrimSuffix(strings.TrimPrefix(line, "summary_re='"), "'")
			return regexp.MustCompile("(?m)" + pat)
		}
	}
	t.Fatal("scripts/verify.sh has no summary_re line")
	return nil
}

func TestDiagnoseSummaryLineMatchesVerifyScript(t *testing.T) {
	re := verifySummaryRe(t)
	h := newHarness(t)
	pkg := filepath.Join(h.dir, "pkg")
	if err := os.MkdirAll(filepath.Join(pkg, "sysroot"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.app.Images = &diagImage{files: map[string]string{"/opt/a.jar": "a"}}
	cases := []struct {
		name, console string
		args          []string
		repaired      string
	}{
		{"one repaired", "java.nio.file.NoSuchFileException: /opt/a.jar\n", []string{"--package", pkg, "--image", "i", "--repair"}, "1"},
		{"mixed", "java.nio.file.NoSuchFileException: /opt/a.jar\nCannot run program \"x\"\n", []string{"--package", pkg, "--image", "i", "--repair"}, "1"},
		{"none repaired", "Cannot run program \"x\"\n", nil, "0"},
	}
	for _, c := range cases {
		// each case starts from an empty package, so the file is copied again
		_ = os.RemoveAll(filepath.Join(pkg, "sysroot", "opt"))
		h.stdout.Reset()
		p := h.write("console-"+strings.ReplaceAll(c.name, " ", "-")+".txt", c.console)
		h.run(append([]string{"diagnose", "--console", p}, c.args...)...)
		out := h.stdout.String()
		m := re.FindAllString(out, -1)
		if len(m) == 0 {
			t.Errorf("%s: no line of the output matches %q:\n%s", c.name, re, out)
			continue
		}
		// verify.sh takes the third field of the last match
		fields := strings.Fields(m[len(m)-1])
		if len(fields) < 3 || fields[2] != c.repaired {
			t.Errorf("%s: third field of %q is not %s", c.name, m[len(m)-1], c.repaired)
		}
	}
}
