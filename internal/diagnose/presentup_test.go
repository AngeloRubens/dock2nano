package diagnose

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The console comes from a run made after a repair: the file is in the package and the program
// still did not find it (the case that the advice of sharedlib names: the library is read beside
// the real directory of a link). Nothing is copied, so the finding is not repaired.
func TestFileAlreadyInThePackageIsNotARepair(t *testing.T) {
	pkg, sys := newPackage(t)
	if err := os.MkdirAll(filepath.Join(sys, "usr/lib"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sys, "usr/lib/libjli.so"), []byte("so"), 0644); err != nil {
		t.Fatal(err)
	}
	img := &fakeImage{files: map[string]imgEntry{"/usr/lib/libjli.so": {data: "so"}}}
	f := Finding{Kind: KindSharedLib, Path: "libjli.so", Repairable: true}
	res := Repair(context.Background(), img, "i", pkg, []Finding{f})
	if len(res) != 1 {
		t.Fatalf("%+v", res)
	}
	if res[0].Repaired || !res[0].Present || strings.Contains(res[0].Detail, "copied") {
		t.Errorf("nothing was copied and the finding counts as repaired: %+v", res[0])
	}
}

// Consoles of programs that answered, with a lookup that failed: the update center of jenkins (a
// run of the jx artifacts, "Jenkins is fully up and running" at its line 113) and the name of the
// machine in Open Liberty (CWWKX7500E, then CWWKF0011I). The program works, so diagnose reports
// no failure for them. The same lines without the marker of readiness are still a hostname
// finding: a program that is not up is not hidden.
func TestJenkinsUpdateCenterIsNotAFailure(t *testing.T) {
	text := fixture(t, "healthy_jenkins.txt")
	if got := Analyze(text); len(got) != 0 {
		t.Errorf("a console of a program that is up gives %d findings: %+v", len(got), got)
	}
	got := Analyze(strings.Replace(text, "Jenkins is fully up and running", "Jenkins is starting", 1))
	if len(got) != 1 || got[0].Kind != KindHostname || got[0].Path != "updates.jenkins.io" {
		t.Errorf("without the marker: %+v", got)
	}
}

func TestOpenLibertyHostNameIsNotAFailure(t *testing.T) {
	text := fixture(t, "healthy_openliberty_kc.txt")
	if got := Analyze(text); len(got) != 0 {
		t.Errorf("a console of a program that is up gives %d findings: %+v", len(got), got)
	}
	notUp := strings.NewReplacer("CWWKF0011I", "CWWKF0012I", "is ready to run a smarter planet", "is not ready").Replace(text)
	got := Analyze(notUp)
	if len(got) != 1 || got[0].Kind != KindHostname || got[0].Path != "192-168-33-167" {
		t.Errorf("without the marker: %+v", got)
	}
}

// The console of the wildfly that did not start keeps its hostname finding.
func TestHostnameStillReportedWhenTheProgramIsNotUp(t *testing.T) {
	got := Analyze(fixture(t, "hostname_wildfly.txt"))
	if len(got) != 1 || got[0].Kind != KindHostname {
		t.Errorf("%+v", got)
	}
}
