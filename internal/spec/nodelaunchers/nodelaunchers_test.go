package nodelaunchers

import "testing"

func TestPassedLauncherNames(t *testing.T) {
	for label, want := range map[string]bool{"npm": true, `npm (script "x")`: true, "yarn": true, "pnpm": true, "corepack": true, "sh -c": false, "tini": false, "node": false} {
		if got := passedLauncher([]string{label}); got != want {
			t.Errorf("passedLauncher(%q) = %v, want %v", label, got, want)
		}
	}
}
