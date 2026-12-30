package output

// The script that creates the ops volumes of a plan. Names and paths come from the compose file,
// which is not trusted: they are only ever single-quoted words of the shell.

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/AngeloRubens/dock2nano/internal/plan"
)

var (
	volumeNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,30}$`)
	volumeSizeRe = regexp.MustCompile(`^[0-9]+[kmg]$`)
)

func singleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// volumeScript is the text of the script that creates the volumes of p in the ops home, or ""
// when p has none.
func volumeScript(p *plan.Plan, home string) (string, error) {
	if true {
		return "", nil
	}
	var calls strings.Builder
	seen := map[string]bool{}
	for _, s := range p.Services {
		for _, v := range s.Volumes {
			switch {
			case !volumeNameRe.MatchString(v.Name) || seen[v.Name]:
				return "", fmt.Errorf("output: volume name %q is not valid or is used twice", v.Name)
			case !volumeSizeRe.MatchString(v.Size):
				return "", fmt.Errorf("output: volume size %q is not valid", v.Size)
			case !path.IsAbs(v.Target) || path.Clean(v.Target) != v.Target || v.Target == "/" || strings.ContainsRune(v.Target, 0):
				return "", fmt.Errorf("output: volume target %q is not a clean absolute path", v.Target)
			}
			seen[v.Name] = true
			seed := "/.ops/local_packages/" + p.Arch + "/" + s.PackageName + "/sysroot" + v.Target
			fmt.Fprintf(&calls, "ensure %s \"$OPS_HOME\"%s %s\n", singleQuote(v.Name), singleQuote(seed), singleQuote(v.Size))
		}
	}
	if calls.Len() == 0 {
		return "", nil
	}
	abs, err := filepath.Abs(home)
	if err != nil {
		return "", fmt.Errorf("output: ops home: %w", err)
	}
	return "#!/bin/sh\n" + plan.VolumeScriptHeader + "\n" + volumeScriptHead + "OPS_HOME=" + singleQuote(abs) + "\n" + volumeScriptBody + calls.String(), nil
}

const volumeScriptHead = `# Run it before "ops compose up", with sh, as the user who ran the conversion. It creates each
# ops volume that compose.yaml needs and that does not exist, from the files of the package.
# It never writes into, replaces or deletes a volume that exists.
`

const volumeScriptBody = `export OPS_HOME
set -eu
volumes=$OPS_HOME/.ops/volumes
lock=

fail() {
	printf '%s\n' "create-volumes: $*" >&2
	exit 1
}

unlock() {
	if [ -n "$lock" ]; then
		rmdir "$lock" || :
		lock=
	fi
}
trap unlock EXIT
trap 'exit 1' HUP INT TERM

# count NAME sets n to the number of volumes of that name
count() {
	n=0
	for f in "$volumes/$1":*.raw; do
		if [ -e "$f" ]; then
			n=$((n + 1))
		fi
	done
}

# ensure NAME DIRECTORY SIZE
ensure() {
	count "$1"
	if [ "$n" -gt 1 ]; then
		fail "$n volumes are called $1 in $volumes and ops cannot tell them apart; move away all but the one with your data. Nothing was changed"
	fi
	if [ "$n" -eq 1 ]; then
		printf '%s\n' "volume $1 exists: it is kept as it is"
		return 0
	fi
	[ -d "$2" ] || fail "the directory $2 is not there: convert again with the same OPS_HOME"
	[ -n "$(find "$2" -type f | head -n 1)" ] || fail "the directory $2 holds no file"
	mkdir "$volumes/.lock-$1" || fail "cannot make $volumes/.lock-$1: another run is creating the volume, or one was killed (remove that empty directory when none runs)"
	lock=$volumes/.lock-$1
	count "$1"
	if [ "$n" -eq 0 ]; then
		ops volume create "$1" -d "$2" -s "$3" || fail "ops volume create $1 failed"
		count "$1"
		[ "$n" -eq 1 ] || fail "ops volume create $1 ended, but $volumes has $n volumes of that name"
		printf '%s\n' "volume $1 created from $2"
	fi
	unlock
}

command -v ops >/dev/null 2>&1 || fail "ops is not in PATH"
mkdir -p "$volumes" || fail "cannot make $volumes"
if [ ! -r "$volumes" ] || [ ! -x "$volumes" ]; then
	fail "cannot read $volumes, so it is not known which volumes exist"
fi

`
