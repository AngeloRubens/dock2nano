package diagnose

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// rvf-1: the console comes from a run made after a repair: the file is in the package and the
// program still did not find it (the case that the advice of sharedlib names: the library is read
// beside the real directory of a link). Nothing is copied, so the finding is not repaired.
func TestRVFFileAlreadyInThePackageIsNotARepair(t *testing.T) {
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
	if res[0].Repaired {
		t.Errorf("nothing was copied and the finding counts as repaired: %+v", res[0])
	}
}

// rvf-2: a console of jenkins that answered (run of the jx artifacts: "Jenkins is fully up and
// running" at line 113 of console-final.txt): the update center is not reachable from the guest.
// The program works, so diagnose should not report a failure.
func TestRVFJenkinsUpdateCenterIsNotAFailure(t *testing.T) {
	console := "java.net.UnknownHostException: updates.jenkins.io\n" +
		"2026-11-28 14:41:20.174+0000 [id=77]\tINFO\thudson.lifecycle.Lifecycle#onReady: Jenkins is fully up and running\n"
	if got := Analyze(console); len(got) != 0 {
		t.Errorf("a console of a program that is up gives %d findings: %+v", len(got), got)
	}
}
