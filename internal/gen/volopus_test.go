package gen

import (
	"testing"

	"github.com/AngeloRubens/dock2nano/internal/compose"
)

func TestVolOpusNotKept(t *testing.T) {
	for name, c := range map[string]struct {
		service, more string
		target        string
		argv          []string
	}{
		"nocopy long":   {service: "    volumes:\n      - type: volume\n        source: dbdata\n        target: /var/lib/mysql\n        volume:\n          nocopy: true\n"},
		"tmpfs key":     {service: "    volumes: [dbdata:/var/lib/mysql]\n    tmpfs: /var/lib/mysql/tmp\n"},
		"extends":       {service: "    volumes: [dbdata:/var/lib/mysql]\n", more: "  other:\n    extends:\n      service: db\n"},
		"plugin driver": {service: "    volumes: [dbdata:/var/lib/mysql]\n", more: "volumes:\n  dbdata:\n    driver: rexray/ebs\n"},
		"script in it":  {service: "    volumes: [dbdata:/var/lib/mysql]\n", argv: []string{"node", "/var/lib/mysql/server.js"}},
		"etc":           {service: "    volumes: [dbdata:/etc]\n", target: "/etc"},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := compose.Parse([]byte("name: proj\nservices:\n  db:\n    image: db:1\n" + c.service + c.more))
			if err != nil {
				t.Fatal(err)
			}
			in, _, obs := volumeInput(t)
			in.Project = p
			if c.argv != nil {
				obs.Argv = c.argv
				put(t, obs.Sysroot, "var/lib/mysql/server.js")
			}
			if c.target != "" {
				put(t, obs.Sysroot, "etc/made")
				obs.Made = []string{"/etc/made"}
			}
			if m := mustGen(t, in).Services[0].Manifest.Mounts; len(m) != 0 {
				t.Errorf("it is kept: %v", m)
			}
		})
	}
}
