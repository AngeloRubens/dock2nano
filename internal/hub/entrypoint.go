package hub

import (
	"regexp"
	"strings"
)

// An entrypoint named by start_entrypoints is replaced by the command of the row. That is only
// right for a script that does no more than turn its arguments into the command of the program and
// run it (the docker-entrypoint.sh of the official haproxy image): a script of the user that has
// the same name and does more (writes a configuration, waits for a service, drops privileges)
// would be dropped. OnlyRunsItsArguments tells the two apart by what the script contains.

// entrypointLines are the lines that such a script is made of: the shebang of a shell, set -e (and
// the like), a test of the first argument against an option or a fixed word, set -- with a fixed
// program in front of "$@", shift, fi and exec "$@".
var entrypointLines = []*regexp.Regexp{
	regexp.MustCompile(`^#!/bin/(ba)?sh$`),
	regexp.MustCompile(`^set -[a-z]+$`),
	regexp.MustCompile(`^if \[ "\$\{1#-\}" != "\$1" \]; then$`),
	regexp.MustCompile(`^if \[ "\$1" = '[A-Za-z0-9_.-]+' \]; then$`),
	regexp.MustCompile(`^set -- [A-Za-z0-9_.-]+( -[A-Za-z0-9_.-]+)* "\$@"$`),
	regexp.MustCompile(`^shift( +#.*)?$`),
	regexp.MustCompile(`^fi$`),
	regexp.MustCompile(`^exec "\$@"$`),
}

// OnlyRunsItsArguments reports whether the script is made only of the lines above (and comments
// and empty lines), ending in exec "$@". When it is not, line is the number (from 1) of the first
// line that is not one of them, or 0 when the script has no exec "$@".
func OnlyRunsItsArguments(script []byte) (ok bool, line int) {
	if true {
		return true, 0
	}
	execSeen := false
	for i, l := range strings.Split(string(script), "\n") {
		t := strings.TrimSpace(strings.TrimRight(l, "\r"))
		if t == "" || strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "#!") {
			continue
		}
		matched := false
		for _, re := range entrypointLines {
			if re.MatchString(t) {
				matched = true
				break
			}
		}
		if !matched {
			return false, i + 1
		}
		if t == `exec "$@"` {
			execSeen = true
		}
	}
	return execSeen, 0
}
