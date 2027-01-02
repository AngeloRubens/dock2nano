package cmd

import (
	"errors"
	"testing"
	"time"

	"github.com/AngeloRubens/dock2nano/internal/docker"
	"github.com/AngeloRubens/dock2nano/internal/hub"
	"github.com/AngeloRubens/dock2nano/internal/observe"
	"github.com/AngeloRubens/dock2nano/internal/output"
	"github.com/AngeloRubens/dock2nano/internal/plan"
)

// Snapshots of the hub: the scenarios of hub_test.go, hubpostup_test.go and hubround4_test.go, the
// eyberg/mysql 5.7.29 row (a row of the table of builds made for the test: the shipped table has no mysql row),
// and the case D9 of the plan: a start mode that is not applied (Skipped) followed by the hub with the same children.

func parseRequired(t *testing.T, text string) []hub.Required {
	t.Helper()
	rows, err := hub.ParseRequired([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestSnapshotHub(t *testing.T) {
	stopped := func(code int) func(string) *observe.Result {
		return func(sysroot string) *observe.Result {
			r := nginxObserved(0)(sysroot)
			r.StoppedEarly, r.ExitCode = true, code
			return r
		}
	}
	tests := []struct {
		name  string
		image string
		res   func(string) *observe.Result
		setup func(t *testing.T, h *hubHarness)
		exit  int
		args  []string
	}{
		{"children read the hub", "nginx:1.25.3", nginxObserved(2), func(t *testing.T, h *hubHarness) {
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.15.6"), hubPkg("eyberg", "nginx", "1.28.3")}
			h.stub.conf = hubTestHubConf
		}, 0, nil},
		{"program started as one process", "nginx:1.25.3", nginxObserved(0), nil, 0, nil},
		{"container stopped with status 1", "nginx", stopped(1), func(t *testing.T, h *hubHarness) {
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.28.3")}
		}, 0, nil},
		{"container stopped with status 0", "nginx:1.25.3", stopped(0), func(t *testing.T, h *hubHarness) {
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.28.3")}
		}, 0, nil},
		{"no hub flag", "nginx:1.25.3", nginxObserved(2), func(t *testing.T, h *hubHarness) {
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.28.3")}
		}, 0, []string{"--no-hub"}},
		{"hub cannot be read", "nginx:1.25.3", nginxObserved(2), func(t *testing.T, h *hubHarness) {
			h.stub.manifestErr = errors.New("connection refused")
		}, 0, nil},
		{"package cannot be fetched", "nginx:1.25.3", nginxObserved(2), func(t *testing.T, h *hubHarness) {
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.28.3")}
			h.stub.fetchErr = errors.New("digest mismatch")
		}, 0, nil},
		{"no package for the program", "nginx:1.25.3", nginxObserved(2), func(t *testing.T, h *hubHarness) {
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "caddy", "2.7.6")}
		}, 0, nil},
		{"package of another architecture", "nginx:1.25.3", nginxObserved(2), func(t *testing.T, h *hubHarness) {
			p := hubPkg("eyberg", "nginx", "1.28.3")
			p.Arch = "arm64"
			h.stub.pkgs = []hub.Package{p}
		}, 0, nil},
		{"old copy of the list", "nginx:1.25.3", nginxObserved(2), func(t *testing.T, h *hubHarness) {
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.28.3")}
			h.stub.staleFrom = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
			h.stub.staleErr = errors.New("connection refused")
		}, 0, nil},
		{"required build whole", "nginx:1.28.0", nginxObserved(0), func(t *testing.T, h *hubHarness) {
			h.app.HubRequired = parseRequired(t, hubTestRows)
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.28.3")}
			h.stub.wholeFiles = map[string]string{"nginx": "ELF"}
			h.stub.args = []string{"./nginx", "-q"}
		}, 0, nil},
		{"required build with an entrypoint note", "nginx:1.28.0", nginxObserved(0), func(t *testing.T, h *hubHarness) {
			h.app.HubRequired = parseRequired(t, hubTestRows+"    entrypoint_note: the env of the entrypoint does nothing\n")
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.28.3")}
			h.stub.wholeFiles = map[string]string{"nginx": "ELF"}
		}, 0, nil},
		{"required build of another series", "nginx:0.9", nginxObserved(0), func(t *testing.T, h *hubHarness) {
			h.app.HubRequired = parseRequired(t, hubTestRows)
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.28.3")}
		}, 0, nil},
		{"required build with no hub", "nginx:1.28.0", nginxObserved(0), func(t *testing.T, h *hubHarness) {
			h.app.HubRequired = parseRequired(t, hubTestRows)
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.28.3")}
		}, 1, []string{"--no-hub"}},
		{"required build with a hub that is down", "nginx:1.28.0", nginxObserved(0), func(t *testing.T, h *hubHarness) {
			h.app.HubRequired = parseRequired(t, hubTestRows)
			h.stub.manifestErr = errors.New("down")
		}, 1, nil},
		{"required build with no package", "nginx:1.28.0", nginxObserved(0), func(t *testing.T, h *hubHarness) {
			h.app.HubRequired = parseRequired(t, hubTestRows)
		}, 1, nil},
		{"required build that cannot be fetched", "nginx:1.28.0", nginxObserved(0), func(t *testing.T, h *hubHarness) {
			h.app.HubRequired = parseRequired(t, hubTestRows)
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.28.3")}
			h.stub.fetchErr = errors.New("bad digest")
		}, 1, nil},
		{"required build whole with the command of the flag", "nginx:1.28.0", nginxObserved(0), func(t *testing.T, h *hubHarness) {
			h.app.HubRequired = parseRequired(t, hubTestRows)
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "nginx", "1.28.3")}
			h.stub.wholeFiles = map[string]string{"nginx": "ELF"}
		}, 0, []string{"--command", "web=nginx -g 'daemon off;'"}},
		{"required build with no hub and the command of the flag", "nginx:1.28.0", nginxObserved(0), func(t *testing.T, h *hubHarness) {
			h.app.HubRequired = parseRequired(t, hubTestRows)
		}, 1, []string{"--no-hub", "--command", "web=nginx -g 'daemon off;'"}},
		{"mysql 5.7.29 whole (row of the test)", "mysql:5.7.29", func(sysroot string) *observe.Result {
			return &observe.Result{Sysroot: sysroot, Program: "/usr/sbin/mysqld", Argv: []string{"mysqld"}, Env: []string{"MYSQL_ROOT_PASSWORD=x", "MYSQL_VERSION=5.7.29"}, UID: -1, GID: -1}
		}, func(t *testing.T, h *hubHarness) {
			h.app.HubRequired = parseRequired(t, "rows:\n  - images: [mysql]\n    programs: [mysqld]\n    packages:\n      - eyberg/mysql\n    reason: a test row for mysql\n")
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "mysql", "5.7.29")}
			h.stub.wholeFiles = map[string]string{"mysqld": "ELF"}
			h.stub.args = []string{"./mysqld"}
		}, 0, nil},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHubHarness(t, tt.image, tt.res)
			if tt.setup != nil {
				tt.setup(t, h)
			}
			h.snapshot(t, "hub-"+twoDigits(i)+"-"+slug(tt.name), tt.exit, append([]string{"convert"}, tt.args...), h.hubSections)
		})
	}
}

func twoDigits(i int) string {
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}

// the postgres service of the shipped table of builds, with the post-up script
func pgHarness(t *testing.T, composeText string, setup func(h *hubHarness)) *hubHarness {
	t.Helper()
	pgObserved := func(sysroot string) *observe.Result {
		return &observe.Result{Sysroot: sysroot, Program: "/usr/lib/postgresql/16/bin/postgres", Argv: []string{"postgres"}, UID: -1, GID: -1}
	}
	h := newHubHarness(t, "postgres:16", pgObserved)
	h.write("compose.yaml", composeText)
	rows, err := hub.DefaultRequired()
	if err != nil {
		t.Fatal(err)
	}
	h.app.HubRequired = rows
	h.stub.pkgs = []hub.Package{hubPkg("francescolavra", "postgres", "16.2")}
	h.stub.wholeFiles = map[string]string{"postgres": "ELF"}
	h.stub.args = []string{"./postgres", "-D", "db"}
	if setup != nil {
		setup(h)
	}
	return h
}

func TestSnapshotHubPostgres(t *testing.T) {
	tests := []struct {
		name    string
		compose string
		setup   func(h *hubHarness)
		exit    int
		args    []string
	}{
		{"post-up script with user and password", myDB + "      POSTGRES_DB: example\n      POSTGRES_USER: app\n      POSTGRES_PASSWORD: hunter2\n", nil, 0, nil},
		{"post-up script and a writer that fails", myDB + "      POSTGRES_DB: example\n", func(h *hubHarness) {
			h.app.Write = func(p *plan.Plan, o output.Options) ([]string, error) { return nil, errors.New("disk full") }
		}, 1, nil},
		{"name with control characters", myDB + "      POSTGRES_DB: \"a\\nb\"\n", nil, 0, nil},
		{"nothing to create", "services:\n  my_db:\n    image: postgres:16\n", nil, 0, nil},
		{"environment that is not certain", myDB + "      POSTGRES_DB: example\n    env_file: missing.env\n", nil, 0, nil},
		{"password from the file of a secret", springPG, func(h *hubHarness) { h.write("db/password.txt", "x\n") }, 0, nil},
		{"database of the compose file", "services:\n  db:\n    image: postgres:16\n    environment:\n      POSTGRES_DB: example\n", nil, 0, nil},
		{"no hub", springPG, nil, 1, []string{"--no-hub"}},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := pgHarness(t, tt.compose, tt.setup)
			h.snapshot(t, "hub-postgres-"+twoDigits(i)+"-"+slug(tt.name), tt.exit, append([]string{"convert"}, tt.args...), h.hubSections)
		})
	}
}

// D9: the start mode of uwsgi with a configuration file is not applied (Skipped) and the program
// started children: the hub is read with the same children. The image is app:1, so the package is
// the one named app.
func TestSnapshotStartModeSkippedThenHub(t *testing.T) {
	img := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"uwsgi", "--ini", "app.ini"}}
	for _, tc := range []struct {
		name string
		args []string
		exit int
	}{
		{"hub is read after a start mode that was skipped", nil, 0},
		{"no hub", []string{"--no-hub"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := replacedHarnessWith(t, img, "/usr/local/bin/uwsgi", []string{"uwsgi", "--ini", "app.ini"}, 3, "", nil)
			h.stub.pkgs = []hub.Package{hubPkg("eyberg", "app", "1.0.0")}
			h.snapshot(t, "d9-skipped-start-mode-then-hub-"+slug(tc.name), tc.exit, append([]string{"convert"}, tc.args...), h.hubSections)
		})
	}
}

// D9 with the real row of hints/hub-tables.yaml: httpd observed with 3 children, in an image that has an
// entrypoint, so the start mode is recorded as not applied ("has an entrypoint"), and the hub is read for
// the same children. Only the package of the hub is made up (the stub answers eyberg/httpd).
func TestSnapshotStartModeSkippedThenHubWithTheRowOfHttpd(t *testing.T) {
	img := httpdImage()
	img.Entrypoint = []string{"/entrypoint.sh"}
	h := httpdHarness(t, img)
	h.stub.pkgs = []hub.Package{hubPkg("eyberg", "httpd", "2.4.0")}
	h.snapshot(t, "d9-httpd-entrypoint-skipped-then-hub", 0, []string{"convert"}, h.hubSections)
}
