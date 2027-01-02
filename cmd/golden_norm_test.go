package cmd

import (
	"regexp"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// networkName gives dock2nano- and 8 hex digits, and a different one each time: the golden files hold
// the exact names that the fake docker was asked for, not a pattern.
func TestNetworkNameIsEightHexDigitsAndChanges(t *testing.T) {
	re := regexp.MustCompile(`^dock2nano-[0-9a-f]{8}$`)
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		n, err := networkName()
		if err != nil {
			t.Fatal(err)
		}
		if !re.MatchString(n) {
			t.Fatalf("network name %q", n)
		}
		seen[n] = true
	}
	if len(seen) < 2 {
		t.Errorf("the name does not change: %v", seen)
	}
}

// The normalizer replaces the directories of the test and the networks of the run, keeps two directories
// apart, and touches nothing else.
func TestGoldenNormalizerTouchesOnlyWhatChanges(t *testing.T) {
	h := newHarness(t)
	h.dock.netCreated = []string{"dock2nano-0a1b2c3d"}
	other := t.TempDir()
	third := t.TempDir()
	norm := h.normalizer(nil)
	in := strings.Join([]string{
		h.dir + "/compose.yaml", h.tmp + "/dock2nano-hub-123456/x", h.tmp + "/dock2nano-keep-123456",
		other + "/a", third + "/b", other + "/c", "dock2nano-0a1b2c3d", "dock2nano-deadbeef",
		"/tmp/unrelated/001", "dock2nano-12345-x", "<TEMP>/9",
	}, "\n")
	want := strings.Join([]string{
		"<DIR>/compose.yaml", "<TMPDIR>/dock2nano-hub-<RAND>/x", "<TMPDIR>/dock2nano-keep-123456",
		"<TEMP>/1/a", "<TEMP>/2/b", "<TEMP>/1/c", "dock2nano-<NET>", "dock2nano-deadbeef",
		"/tmp/unrelated/001", "dock2nano-12345-x", "<TEMP>/9",
	}, "\n")
	if got := norm(in); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Two services that swap their sysroots must give two different snapshots: the directory of a sysroot
// is named after the service whose plan holds it.
func TestGoldenNormalizerKeepsWhichServiceHoldsWhichDirectory(t *testing.T) {
	h := newHarness(t)
	a, b := t.TempDir(), t.TempDir()
	plans := func(sysA, sysB string) []*plan.Plan {
		return []*plan.Plan{{Services: []plan.Service{{Name: "web", Sysroot: sysA}, {Name: "db", Sysroot: sysB}}}}
	}
	norm := h.normalizer(plans(a, b))
	got := norm(a + "/x " + b + "/y")
	if got != "<TEMP>/web/x <TEMP>/db/y" {
		t.Errorf("got %q", got)
	}
	swapped := h.normalizer(plans(b, a))
	if got2 := swapped(a + "/x " + b + "/y"); got2 == got {
		t.Errorf("the swap of the sysroots of the two services is not seen: %q", got2)
	}
}
