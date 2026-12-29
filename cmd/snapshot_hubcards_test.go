package cmd

import (
	"context"
	"fmt"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
)

// Snapshots of the branches that the hub cards of nginx and postgres hold: the variables of the
// password of postgres and the file behind them, the variable of the version of the two image names
// of postgres, and the configuration paths and least volume that a recipe is read for.

const pgSecrets = "secrets:\n  db-password:\n    file: "

func TestSnapshotHubCardsPostgres(t *testing.T) {
	const passwordFileEnv = "      POSTGRES_PASSWORD_FILE: /run/secrets/db-password\n"
	imageEnv := func(env ...string) func(h *hubHarness) {
		return func(h *hubHarness) { h.dock.images["postgres:16"].Env = env }
	}
	observedEnv := func(env ...string) func(h *hubHarness) {
		return func(h *hubHarness) {
			observed := h.app.Observe
			h.app.Observe = func(ctx context.Context, o observe.Options) (*observe.Result, error) {
				r, err := observed(ctx, o)
				if r != nil {
					r.Env = env
				}
				return r, err
			}
		}
	}
	tests := []struct {
		name    string
		compose string
		setup   func(h *hubHarness)
	}{
		{"password file that no secret gives", myDB + "      POSTGRES_DB: example\n" + passwordFileEnv, nil},
		{"password file given by a volume that is not a secret", myDB + "      POSTGRES_DB: example\n" + passwordFileEnv + "    volumes:\n      - ./pw.txt:/run/secrets/db-password\n", func(h *hubHarness) { h.write("pw.txt", "x\n") }},
		{"secret with an absolute path", myDB + "      POSTGRES_DB: example\n" + passwordFileEnv + "    secrets:\n      - db-password\n" + pgSecrets + "/srv/secrets/password.txt\n", nil},
		{"password file and password variable", myDB + "      POSTGRES_DB: example\n      POSTGRES_PASSWORD: hunter2\n" + passwordFileEnv + "    secrets:\n      - db-password\n" + pgSecrets + "db/password.txt\n", func(h *hubHarness) { h.write("db/password.txt", "x\n") }},
		{"empty password", myDB + "      POSTGRES_DB: example\n      POSTGRES_PASSWORD: \"\"\n", nil},
		{"password of the image", myDB + "      POSTGRES_DB: example\n", imageEnv("POSTGRES_PASSWORD=hunter2")},
		{"password of the observation", myDB + "      POSTGRES_DB: example\n", observedEnv("POSTGRES_PASSWORD=hunter2")},
		{"password file of the image only", myDB + "      POSTGRES_DB: example\n", imageEnv("POSTGRES_PASSWORD_FILE=/run/secrets/db-password")},
		{"version from PG_VERSION of postgres", myDB + "      POSTGRES_DB: example\n", func(h *hubHarness) {
			h.write("compose.yaml", "services:\n  db:\n    image: postgres:latest\n")
			h.dock.have["postgres:latest"] = true
			h.dock.images["postgres:latest"] = &docker.ImageConfig{Architecture: "amd64", Env: []string{"PG_VERSION=16.2-1.pgdg120+1"}}
		}},
		{"version from PG_VERSION of postgresql", myDB + "      POSTGRES_DB: example\n", func(h *hubHarness) {
			h.write("compose.yaml", "services:\n  db:\n    image: postgresql:latest\n")
			h.dock.have["postgresql:latest"] = true
			h.dock.images["postgresql:latest"] = &docker.ImageConfig{Architecture: "amd64", Env: []string{"PG_VERSION=15.4"}}
		}},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := pgHarness(t, tt.compose, tt.setup)
			h.snapshot(t, "hubcards-postgres-"+twoDigits(i)+"-"+slug(tt.name), 0, []string{"convert"}, h.hubSections)
		})
	}
}

// filesHub records the files that a recipe was asked for.
type filesHub struct {
	*stubHub
	files []string
}

func (f *filesHub) FetchRecipe(ctx context.Context, p hub.Package, files []string) (*hub.Recipe, error) {
	f.files = append(f.files, fmt.Sprintf("%s %q", p.Ref(), files))
	return f.stubHub.FetchRecipe(ctx, p, files)
}

func TestSnapshotHubCardsRecipe(t *testing.T) {
	observedAs := func(program string) func(string) *observe.Result {
		return func(sysroot string) *observe.Result {
			r := nginxObserved(2)(sysroot)
			r.Program = program
			r.Argv = []string{program}
			return r
		}
	}
	tests := []struct {
		name, program, pkg string
	}{
		{"nginx", "/usr/sbin/nginx", "nginx"},
		{"nginx with capital letters", "/usr/sbin/NGINX", "nginx"},
		{"program with no row", "/usr/bin/caddy", "caddy"},
		{"program with a row and no configuration", "/usr/bin/haproxy", "haproxy"},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHubHarness(t, "app:1", observedAs(tt.program))
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", tt.pkg, "1.28.3")}
			h.stub.conf = hubTestHubConf
			f := &filesHub{stubHub: h.stub}
			h.app.Hub = f
			h.snapshot(t, "hubcards-recipe-"+twoDigits(i)+"-"+slug(tt.name), 0, []string{"convert"}, func() []snapSection {
				return append(h.hubSections(), snapSection{"files asked of the recipe", goldenJSON(f.files)})
			})
		})
	}
}
