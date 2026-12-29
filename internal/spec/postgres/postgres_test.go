package postgres

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

func TestCardAppliesToTheRowThatShips(t *testing.T) {
	c := Card()
	if _, err := spec.NewRegistry(spec.NoCatalog, c); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Applies.Images, []string{"postgres", "postgresql"}) || !slices.Equal(c.Applies.Programs, []string{"postgres"}) {
		t.Errorf("applies to %+v", c.Applies)
	}
	rows, err := hub.DefaultRequired()
	if err != nil {
		t.Fatal(err)
	}
	row := hub.MatchRequired(rows, "postgres", "postgres")
	if row.PasswordEnv != "POSTGRES_PASSWORD" || row.PasswordFileEnv != "POSTGRES_PASSWORD_FILE" {
		t.Errorf("variables %q %q", row.PasswordEnv, row.PasswordFileEnv)
	}
	// the script of the row reads the variable of the row: the two names must not drift apart
	if !strings.Contains(row.PostUpScript, "pw=${{"+row.PasswordEnv+":-}}") {
		t.Error("the script of the row does not read password_env")
	}
	if !strings.Contains(row.EntrypointNote, row.PasswordFileEnv) {
		t.Error("the note of the row does not name password_file_env")
	}
}

func TestHubStepGivesTheFileOfTheSecretOfTheVariableOfTheRow(t *testing.T) {
	hubbers := spec.Implementing[spec.Hubber]([]spec.Card{Card()})
	if len(hubbers) != 1 {
		t.Fatalf("hubbers = %d", len(hubbers))
	}
	dir := t.TempDir()
	service := &compose.Service{Volumes: []compose.Volume{
		{Source: "plain.txt", Target: "/run/secrets/pw"},
		{Source: "secret.txt", Target: "/run/secrets/pw", Secret: true},
	}}
	ask := func(env string, composeEnv ...string) (spec.HubOutcome, bool) {
		return hubbers[0].HubStep(spec.Subject{Service: service}, spec.HubCase{Program: "postgres", PasswordFileEnv: env, ComposeEnv: composeEnv, Dir: dir})
	}
	if out, ok := ask("DB_PW_FILE", "DB_PW_FILE=/run/secrets/pw"); !ok || out.PasswordFile != filepath.Join(dir, "secret.txt") {
		t.Errorf("%+v, %v", out, ok)
	}
	if out, ok := ask("DB_PW_FILE", "POSTGRES_PASSWORD_FILE=/run/secrets/pw"); !ok || out.PasswordFile != "" {
		t.Errorf("another variable: %+v, %v", out, ok)
	}
	if out, ok := ask("", "=/run/secrets/pw"); ok {
		t.Errorf("a row with no variable: %+v", out)
	}
}

func TestCredentialsAreOnlyThoseOfTheTriedPackages(t *testing.T) {
	for _, tc := range []struct{ ref, version, want string }{
		{"francescolavra/postgres", "16.2", "accepted the user postgres without a password"},
		{"francescolavra/postgres", "16.0", "francescolavra/postgres 16.0"},
		{"francescolavra/postgres", "16.3", ""},
		{"eyberg/postgresql", "11.3.0", "the superuser is eyberg"},
		{"eyberg/postgresql", "11.4.0", ""},
		{"eyberg/mysql", "5.7.29", ""},
	} {
		got := Credentials(tc.ref, tc.version)
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s %s: %q", tc.ref, tc.version, got)
		}
	}
}
