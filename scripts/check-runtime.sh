#!/usr/bin/env bash
# Checks of the acceptance workflow on the runtime it resolves. Each exits 1 with a message.
#   check-runtime.sh ops-build BUILD_INFO COMMIT
#       BUILD_INFO is the output of "go version -m" of the ops binary that runs: it must name
#       COMMIT as vcs.revision and say vcs.modified=false.
#   check-runtime.sh archive-pin ACTUAL_SHA256 [EXPECTED_SHA256]
#       When EXPECTED_SHA256 is not empty, the downloaded nanos archive must have exactly it
#       (letter case does not matter).
#   check-runtime.sh hash-list FILE
#       FILE is the output of sha256sum for the files of a package: it must name at least one
#       file, and no line may be the hash of standard input (a 64-digit hash and "-" as the name;
#       a file that is literally named "-" is rejected too).
#   check-runtime.sh release-dir NAME
#       NAME, the ops release directory, must be digits and dots (0.1.56), as it becomes a path.
set -euo pipefail

case ${1:-} in
ops-build)
  info=${2:?build info file} commit=${3:?commit}
  if ! grep -Fxq "$(printf '\tbuild\tvcs.revision=%s' "$commit")" "$info"; then
    echo "ops was not built from $commit" >&2
    exit 1
  fi
  if ! grep -Fxq "$(printf '\tbuild\tvcs.modified=false')" "$info"; then
    echo "the ops build is modified or does not say so" >&2
    exit 1
  fi
  ;;
archive-pin)
  actual=${2:?actual sha256} expected=${3:-}
  actual=${actual,,}
  expected=${expected,,}
  if [[ -n $expected && $actual != "$expected" ]]; then
    echo "the nanos archive has sha256 $actual, not the pinned $expected" >&2
    exit 1
  fi
  ;;
hash-list)
  list=${2:?hash list file}
  if ! grep -q . "$list" 2>/dev/null || grep -q '^[0-9a-f]\{64\}  -$' "$list"; then
    echo "the hash list $list names no file or hashes standard input" >&2
    exit 1
  fi
  ;;
release-dir)
  if [[ ! ${2:-} =~ ^[0-9][0-9.]*$ ]]; then
    echo "the ops release directory name is not a version: ${2:-}" >&2
    exit 1
  fi
  ;;
*)
  echo "usage: check-runtime.sh ops-build BUILD_INFO COMMIT | archive-pin ACTUAL [EXPECTED] | hash-list FILE | release-dir NAME" >&2
  exit 2
  ;;
esac
