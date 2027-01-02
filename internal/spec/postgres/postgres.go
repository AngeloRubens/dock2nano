// Package postgres is the card of postgres, whose build of the hub is used whole: the file of the
// password on this machine, and what was seen of the passwords of the packages of the hub
// (docs/spec.md).
//
// The images, the programs, the packages and the names of the variables of the password are the
// row of hints/hub-required.yaml. Choosing and writing the build stays in cmd and internal/gen,
// which work on any row.
package postgres

import (
	"path/filepath"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/spec"
)

// ID is the name of the card.
const ID = "postgres"

// Row is the key of the row that the card reads: the one of hints/hub-required.yaml for postgres.
const Row = "hub_required.postgres"

// Card is the card of postgres. It applies to the images and programs of its row.
func Card() spec.Card {
	rows, err := hub.DefaultRequired()
	if err != nil {
		panic(err)
	}
	row := hub.MatchRequired(rows, ID, ID)
	if row == nil {
		panic("postgres: no row in the table of required builds")
	}
	return spec.Card{
		ID:      ID,
		Family:  spec.Server,
		Rows:    []string{Row},
		Applies: spec.Matcher{Images: row.Images, Programs: row.Programs},
		Impl:    hubber{},
	}
}

type hubber struct{}

// HubStep gives the file of the password when the row of the case names a variable for it. It
// answers for any row with password_file_env, not only the one of postgres: the program of the
// case is not looked at.
func (hubber) HubStep(s spec.Subject, hc spec.HubCase) (spec.HubOutcome, bool) {
	if hc.PasswordFileEnv == "" {
		return spec.HubOutcome{}, false
	}
	return spec.HubOutcome{PasswordFile: passwordFile(s, hc)}, true
}

// passwordFile is the path on this machine of the file behind the variable PasswordFileEnv: the
// variable names a path in the container, and the file is the source of the secret that the
// compose file mounts there. It is "" when the variable is not set or names something else. The
// file is not read.
func passwordFile(s spec.Subject, hc spec.HubCase) string {
	target := ""
	for _, e := range hc.ComposeEnv {
		if v, ok := strings.CutPrefix(e, hc.PasswordFileEnv+"="); ok {
			target = v
		}
	}
	if target == "" || s.Service == nil {
		return ""
	}
	for _, v := range s.Service.Volumes {
		if v.Secret && v.Target == target && v.Source != "" {
			f := v.Source
			if !filepath.IsAbs(f) {
				f = filepath.Join(hc.Dir, f)
			}
			if abs, err := filepath.Abs(f); err == nil {
				f = abs
			}
			return filepath.Clean(f)
		}
	}
	return ""
}

// Credentials is what was seen about the passwords of a package of postgres of the hub that was
// tried in a CI run, by namespace/name and version, or "" for any other package.
func Credentials(ref, version string) string {
	switch {
	case ref == "francescolavra/postgres" && (version == "16.0" || version == "16.2"):
		return "in a CI run the hub package francescolavra/postgres " + version + " accepted the user postgres without a password (none was sent), whether or not POSTGRES_PASSWORD was set; the password of your image should not be taken to be in effect"
	case ref == "eyberg/postgresql" && version == "11.3.0":
		return "in the hub package eyberg/postgresql 11.3.0 the superuser is eyberg; role postgres does not exist (run 44909583390); an application that connects as postgres or as POSTGRES_USER is refused"
	}
	return ""
}
