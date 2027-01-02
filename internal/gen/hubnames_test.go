package gen

import (
	"slices"
	"strings"
	"testing"
)

// The variables of the password are the names of the row (HubUse), not the ones of postgres: what
// is detected, preserved under sudo and said in the report follows them.
func TestNamesOfThePasswordVariablesComeFromTheRow(t *testing.T) {
	u := postUpUse(t, "francescolavra", "postgres", "16.2")
	obs := hubWholeObs()
	obs.Env = []string{"POSTGRES_DB=shop", "X_PW=hunter2", "X_FILE=/run/x", "POSTGRES_PASSWORD=other"}

	u.PasswordEnv, u.PasswordFileEnv = "", ""
	if _, f := noteInputs(u, obs); f["HUB_PW"] != "" || f["HUB_PWENV"] != "" || f["HUB_PWLOST"] != "" {
		t.Errorf("a row with no variable: %v", f)
	}

	u.PasswordEnv, u.PasswordFileEnv = "X_PW", "X_FILE"
	if _, f := noteInputs(u, obs); f["HUB_PWENV"] != "yes" || f["HUB_PWLOST"] != "/run/x" {
		t.Errorf("%v", f)
	}
	if p := PostUpPreserve(u, obs); !slices.Equal(p, []string{"X_PW", "PGHOST", "POSTUP_TRIES"}) {
		t.Errorf("%v", p)
	}
	if m := postUpSaid(u, obs); !strings.Contains(m, "from the variable X_PW of") || strings.Contains(m, "hunter2") {
		t.Errorf("%s", m)
	}

	// only the file is given, and it is not the target of a secret
	obs.Env = []string{"POSTGRES_DB=shop", "X_FILE=/run/x"}
	if m := postUpSaid(u, obs); !strings.Contains(m, "It sets no password: X_FILE is /run/x, which is not the target of a file secret") {
		t.Errorf("%s", m)
	}
}
