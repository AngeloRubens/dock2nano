package cmd

import (
	"fmt"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// Snapshots of the policy of the entrypoint and of the command in startModeStep, for the branches that the
// scenarios of snapshot_startmode_test.go do not reach: a command or an entrypoint of the file, the entrypoint
// words that the command starts with (and does not), the entrypoint looked up with the environment and the
// working directory of the service, a command that cannot be written safely or needs quotes, a program
// observed with no child process, a row that applies by option with children, and an empty command line.
// Step 5 of interfaccia-specializzazioni.md moves this policy to spec.ApplyStart; these files must not change.

func TestSnapshotStartModePolicy(t *testing.T) {
	python := "/usr/local/bin/python3.12"
	haproxy := "/usr/local/sbin/haproxy"
	httpd := "/usr/local/apache2/bin/httpd"
	djangoArgv := []string{"python3", "manage.py", "runserver", "0.0.0.0:8000"}
	djangoImg := &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"python3", "manage.py", "runserver", "0.0.0.0:8000"}}
	djangoEntry := &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"python3"}, Cmd: []string{"manage.py", "runserver", "0.0.0.0:8000"}}
	haproxyBare := &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}}
	haproxyArgv := []string{"haproxy", "-W", "-db", "-f", "/c.cfg"}
	phpApache := &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}}
	compose := func(extra string) string {
		return "services:\n  web:\n    image: app:1\n" + extra
	}
	tests := []struct {
		name     string
		img      *docker.ImageConfig
		program  string
		argv     []string
		children int
		cwd      string
		files    map[string]string
		compose  string
		args     []string
	}{
		{"entrypoint of the file with a row that replaces the command", djangoImg, python, djangoArgv, 2, "", nil, compose("    entrypoint: [\"python3\"]\n"), nil},
		{"command of the file with an entrypoint in the image", djangoEntry, python, djangoArgv, 2, "", nil, compose("    command: [\"manage.py\", \"runserver\", \"0.0.0.0:8000\"]\n"), nil},
		{"command of the flag with an entrypoint the row replaces", haproxyBare, haproxy, haproxyArgv, 0, "", haproxyFiles, "", []string{"--command", "web=haproxy -f /c.cfg"}},
		{"command of the file with the entrypoint that stays", phpApache, "/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, 5, "", nil, compose("    command: [\"apache2-foreground\"]\n"), nil},
		{"entrypoint of the file with the entrypoint that stays", phpApache, "/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, 5, "", nil, compose("    entrypoint: [\"docker-php-entrypoint\"]\n"), nil},
		{"entrypoint that stays given by its path", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"/usr/local/bin/docker-php-entrypoint"}, Cmd: []string{"apache2-foreground"}}, "/usr/sbin/apache2", []string{"apache2", "-DFOREGROUND"}, 5, "", nil, "", nil},
		{"entrypoint of two words that the command starts with", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"python3", "manage.py"}, Cmd: []string{"runserver", "0.0.0.0:8000"}}, python, djangoArgv, 2, "", nil, "", nil},
		{"entrypoint of two words that the command does not start with", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"python3", "-u"}, Cmd: []string{"manage.py", "runserver", "0.0.0.0:8000"}}, python, djangoArgv, 2, "", nil, "", nil},
		{"entrypoint given by its path and observed by its name", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"/usr/bin/python3"}, Cmd: []string{"manage.py", "runserver", "0.0.0.0:8000"}}, python, djangoArgv, 2, "", nil, "", nil},
		{"entrypoint script found in the PATH of the compose file", haproxyBare, haproxy, haproxyArgv, 0, "", map[string]string{"opt/bin/docker-entrypoint.sh": officialHaproxyEntrypoint}, compose("    environment:\n      PATH: /opt/bin:/usr/local/bin\n"), nil},
		{"entrypoint script not in the PATH of the compose file", haproxyBare, haproxy, haproxyArgv, 0, "", haproxyFiles, compose("    environment:\n      PATH: /opt/bin:/usr/bin\n"), nil},
		{"entrypoint script relative to the working directory of the compose file", &docker.ImageConfig{Architecture: "amd64", Entrypoint: []string{"bin/docker-entrypoint.sh"}, Cmd: []string{"haproxy", "-f", "/c.cfg"}}, haproxy, haproxyArgv, 0, "", map[string]string{"srv/bin/docker-entrypoint.sh": officialHaproxyEntrypoint}, compose("    working_dir: /srv\n"), nil},
		{"haproxy with a configuration path that has a space is quoted", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"haproxy", "-f", "/my dir/c.cfg"}}, haproxy, []string{"haproxy", "-W", "-db", "-f", "/my dir/c.cfg"}, 0, "", nil, "", nil},
		{"haproxy with a configuration path that cannot be written safely", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"haproxy", "-f", "/c$g.cfg"}}, haproxy, []string{"haproxy", "-W", "-db", "-f", "/c$g.cfg"}, 0, "", nil, "", nil},
		{"haproxy with -W and children", haproxyBare, haproxy, haproxyArgv, 3, "", haproxyFiles, "", nil},
		{"httpd observed with no child process is left alone", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"httpd-foreground"}}, httpd, []string{"httpd", "-DFOREGROUND"}, 0, "", nil, "", nil},
		{"httpd observed with the argument of the table and children", &docker.ImageConfig{Architecture: "amd64", Cmd: []string{"httpd-foreground"}}, httpd, []string{"httpd", "-DFOREGROUND"}, 3, "", nil, "", nil},
		{"django observed with no child process is left alone", djangoImg, python, djangoArgv, 0, "", nil, "", nil},
		{"an observation with no command line", djangoImg, python, []string{}, 2, "", nil, "", nil},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := replacedHarnessWith(t, tt.img, tt.program, tt.argv, tt.children, tt.cwd, tt.files)
			if tt.compose != "" {
				h.write("compose.yaml", tt.compose)
			}
			h.snapshot(t, fmt.Sprintf("startmode-policy-%02d-%s", i, slug(tt.name)), 0, append([]string{"convert"}, tt.args...), h.hubSections)
		})
	}
}
