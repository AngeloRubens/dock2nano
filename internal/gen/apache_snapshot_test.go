package gen

import (
	"fmt"
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
	"github.com/AngeloRubens/dock2nano/internal/docker"
)

// The branches of the suggestion for apache2 and httpd that TestSnapshotApache does not reach:
// the number of arguments, the options that already keep one process, the entrypoints, a command
// of the user and the httpd applet of busybox. The checks of the text are the golden files.
func TestSnapshotApacheBranches(t *testing.T) {
	a2 := func(args ...string) []string { return append([]string{"apache2"}, args...) }
	hd := func(args ...string) []string { return append([]string{"httpd"}, args...) }
	image := func(ep []string, cmd ...string) *docker.ImageConfig {
		return &docker.ImageConfig{Entrypoint: ep, Cmd: cmd}
	}
	php := []string{"docker-php-entrypoint"}
	tests := []struct {
		name    string
		program string
		argv    []string
		img     *docker.ImageConfig
		command *compose.Command
		entry   *compose.Command
	}{
		{"apache2 without arguments", "/usr/sbin/apache2", a2(), image(nil, "apache2-foreground"), nil, nil},
		{"apache2 with another argument", "/usr/sbin/apache2", a2("-k"), image(nil, "apache2-foreground"), nil, nil},
		{"apache2 with two arguments", "/usr/sbin/apache2", a2("-k", "start"), image(nil, "apache2-foreground"), nil, nil},
		{"apache2 with the argument twice", "/usr/sbin/apache2", a2("-DFOREGROUND", "-DFOREGROUND"), image(nil, "apache2-foreground"), nil, nil},
		{"apache2 with -X", "/usr/sbin/apache2", a2("-X"), image(nil, "apache2-foreground"), nil, nil},
		{"apache2 with -DONE_PROCESS", "/usr/sbin/apache2", a2("-DONE_PROCESS", "-DFOREGROUND"), image(nil, "apache2-foreground"), nil, nil},
		{"apache2 as a path", "/usr/sbin/apache2", []string{"/usr/sbin/apache2", "-DFOREGROUND"}, image(nil, "apache2-foreground"), nil, nil},
		{"apache2 observed as another program", "/usr/sbin/other", a2("-DFOREGROUND"), image(nil, "apache2-foreground"), nil, nil},
		{"apache2 with the entrypoint as a path", "/usr/sbin/apache2", a2("-DFOREGROUND"), image([]string{"/usr/local/bin/docker-php-entrypoint"}, "apache2-foreground"), nil, nil},
		{"apache2 with the php entrypoint and a word", "/usr/sbin/apache2", a2("-DFOREGROUND"), image([]string{"docker-php-entrypoint", "-x"}, "apache2-foreground"), nil, nil},
		{"apache2 with the php entrypoint of the file", "/usr/sbin/apache2", a2("-DFOREGROUND"), image(nil, "apache2-foreground"), nil, &compose.Command{Exec: php, Set: true}},
		{"apache2 with the foreground script as entrypoint", "/usr/sbin/apache2", a2("-DFOREGROUND"), image([]string{"apache2-foreground"}), nil, nil},
		{"apache2 with a command of the user", "/usr/sbin/apache2", a2("-DFOREGROUND"), image(php, "apache2-foreground"), &compose.Command{Shell: "apache2 -DFOREGROUND", Set: true}, nil},
		{"apache2 with a command of the user through the script", "/usr/sbin/apache2", a2("-DFOREGROUND"), image(php, "other"), &compose.Command{Shell: "apache2-foreground", Set: true}, nil},
		{"httpd without arguments", "/usr/local/apache2/bin/httpd", hd(), image(nil, "httpd-foreground"), nil, nil},
		{"httpd with another argument", "/usr/local/apache2/bin/httpd", hd("-k"), image(nil, "httpd-foreground"), nil, nil},
		{"httpd with two arguments", "/usr/local/apache2/bin/httpd", hd("-k", "start"), image(nil, "httpd-foreground"), nil, nil},
		{"httpd with a secret", "/usr/local/apache2/bin/httpd", hd("-DFOREGROUND", "-c", "SetEnv P hunter2"), image(nil, "httpd-foreground"), nil, nil},
		{"httpd with -X", "/usr/local/apache2/bin/httpd", hd("-X"), image(nil, "httpd-foreground"), nil, nil},
		{"httpd with -DONE_PROCESS", "/usr/local/apache2/bin/httpd", hd("-DONE_PROCESS", "-DFOREGROUND"), image(nil, "httpd-foreground"), nil, nil},
		{"httpd of the alpine image", "/usr/local/apache2/bin/httpd", hd("-DFOREGROUND"), image(nil, "httpd-foreground"), nil, nil},
		{"httpd with the php entrypoint", "/usr/local/apache2/bin/httpd", hd("-DFOREGROUND"), image(php, "httpd-foreground"), nil, nil},
		{"httpd with another entrypoint", "/usr/local/apache2/bin/httpd", hd("-DFOREGROUND"), image([]string{"/entrypoint.sh"}, "httpd-foreground"), nil, nil},
		{"httpd with a command of the user", "/usr/local/apache2/bin/httpd", hd("-DFOREGROUND"), image(nil, "httpd-foreground"), &compose.Command{Shell: "httpd -DFOREGROUND", Set: true}, nil},
		{"httpd applet of busybox", "/bin/busybox-extras", hd("-f", "-p", "8081"), image(nil, "httpd", "-f"), nil, nil},
		{"httpd applet of busybox with the argument", "/bin/busybox", hd("-DFOREGROUND"), image(nil, "httpd-foreground"), nil, nil},
	}
	for i, tt := range tests {
		in := processesInput(t, tt.program, tt.argv)
		si := in.Services["web"]
		si.Image = tt.img
		in.Services["web"] = si
		if tt.command != nil {
			in.Project.Services[0].Command = *tt.command
		}
		if tt.entry != nil {
			in.Project.Services[0].Entrypoint = *tt.entry
		}
		snapGen(t, fmt.Sprintf("apache-branch-%02d-%s", i, slug(tt.name)), in)
	}
}
