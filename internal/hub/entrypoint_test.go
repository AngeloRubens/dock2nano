package hub

import "testing"

const officialHaproxyEntrypoint = `#!/bin/sh
set -e

# first arg is ` + "`-f`" + ` or ` + "`--some-option`" + `
if [ "${1#-}" != "$1" ]; then
	set -- haproxy "$@"
fi

if [ "$1" = 'haproxy' ]; then
	shift # "haproxy"
	# if the user wants "haproxy", let's add a couple useful flags
	#   -W  -- "master-worker mode" (similar to the old "haproxy-systemd-wrapper"; allows for reload via "SIGUSR2")
	#   -db -- disables background mode
	set -- haproxy -W -db "$@"
fi

exec "$@"
`

func TestOnlyRunsItsArguments(t *testing.T) {
	tests := []struct {
		name, script string
		ok           bool
		line         int
	}{
		{"the official script of haproxy", officialHaproxyEntrypoint, true, 0},
		{"a script that writes the configuration", "#!/bin/sh\nset -e\nenvsubst < /t.tpl > /etc/haproxy.cfg\nexec \"$@\"\n", false, 3},
		{"a script that waits for a service", officialHaproxyEntrypoint + "until nc -z db 5432; do sleep 1; done\n", false, 18},
		{"a script that has no exec", "#!/bin/sh\nset -e\nset -- haproxy \"$@\"\n", false, 0},
		{"a script that drops privileges", "#!/bin/sh\nexec gosu app \"$@\"\n", false, 2},
		{"a script that sets an option to a command", "#!/bin/sh\nset -- haproxy \"$(cat /x)\"\nexec \"$@\"\n", false, 2},
		{"an empty file", "", false, 0},
	}
	for _, tt := range tests {
		ok, line := OnlyRunsItsArguments([]byte(tt.script))
		if ok != tt.ok || line != tt.line {
			t.Errorf("%s: %v, line %d; want %v, line %d", tt.name, ok, line, tt.ok, tt.line)
		}
	}
}
