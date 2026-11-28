package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

// rvf-3: the help says "Exit status of diagnose: 0 when nothing was found or every repairable
// finding was repaired". A console whose only finding is not repairable has no repairable finding,
// so every repairable finding (none) was repaired.
func TestRVFHelpExitStatusOfANonRepairableFinding(t *testing.T) {
	h := newHarness(t)
	if code := h.run("diagnose", "--console", consoleFile(t, "kernelcrash_wildfly.txt")); code != 0 {
		t.Errorf("exit %d, the help says 0 when every repairable finding was repaired", code)
	}
}

// rvf-4: a second run of diagnose --repair on a console made after the first repair (the failure
// is still there) exits 0 and says the finding was repaired, though nothing was copied.
func TestRVFSecondRepairOfTheSameFailureExitsOne(t *testing.T) {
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
	if code == 0 {
		t.Errorf("exit 0 with the file already in the package and the failure still in the console:\n%s", h.stdout.String())
	}
}
