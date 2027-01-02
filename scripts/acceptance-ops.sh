#!/usr/bin/env bash
# Installed on PATH by the acceptance runner. Observe ops compose up's real exit
# status while verify.sh checks the application in parallel.
set -euo pipefail

if [[ ${1:-} == compose && ${2:-} == up ]]; then
  evidence=$(<.acceptance-startup)
  rc=0
  timeout --foreground --kill-after=10s 145s /usr/local/bin/ops "$@" || rc=$?
  printf '%s\n' "$rc" > "$evidence/ops-up-exit.tmp"
  mv "$evidence/ops-up-exit.tmp" "$evidence/ops-up-exit"
  exit "$rc"
fi

exec /usr/local/bin/ops "$@"
