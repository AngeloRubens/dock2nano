package gunicorn

import "testing"

// A read setting bound by an import (from os import sep as chdir: gunicorn changes to "/") is
// dropped from the result without being named, as a value that is not a text was before round 9.
func TestGunicornConfReadSettingBoundByImportIsNamed(t *testing.T) {
	for _, src := range []string{
		"from os import sep as chdir\n",
		"import os as bind\n",
	} {
		if _, unknown := ReadGunicornConf(src); len(unknown) == 0 {
			t.Errorf("a read setting bound by an import is not named: %q", src)
		}
	}
}
