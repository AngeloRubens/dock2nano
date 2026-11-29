#!/usr/bin/env bash
# test-verify.sh: tests the retry and repair branches of scripts/verify.sh without ops, qemu or kvm.
# Stub executables of ops, dock2nano and curl are put first in PATH. The stub of dock2nano prints
# the last line of "diagnose --repair" in the format of cmd/diagnose.go:
#   "N finding(s), M repaired (kind path, ...), K remaining"   and, when M > 0,
#   "dock2nano did not run ops: run ops again to see whether the repair is enough."
# Every ASSERT line is printed with its result; the script exits 1 when one fails.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
verify=$here/verify.sh
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
failures=0

assert() {
  local what=$1 cond=$2
  if eval "$cond"; then
    echo "ASSERT ok: $what"
  else
    echo "ASSERT FAILED: $what"
    failures=$((failures + 1))
  fi
}

# row NAME PASS_FROM UP_FAILS_FIRST REPAIR
#   PASS_FROM        the probe answers 200 from this attempt of ops compose up on (99: never)
#   UP_FAILS_FIRST   1: ops compose up exits 1 on its first run (ip timeout)
#   REPAIR           1: diagnose --repair repairs one finding, 0: nothing
row() {
  local name=$1 pass_from=$2 up_fails=$3 repair=$4
  local d=$root/$name
  mkdir -p "$d/bin" "$d/compose" "$d/pkg/sysroot" "$d/out"
  : >"$d/compose/compose.yaml"
  echo 0 >"$d/ups"
  : >"$d/calls"

  cat >"$d/bin/ops" <<STUB
#!/bin/bash
echo "ops \$*" >>"$d/calls"
case "\$1 \$2" in
  "compose up")
    n=\$(( \$(cat "$d/ups") + 1 )); echo "\$n" >"$d/ups"
    if [ "$up_fails" = 1 ] && [ "\$n" = 1 ]; then echo "ip timeout"; exit 1; fi
    exit 0 ;;
  "instance logs")
    echo "booting"; echo "en1: assigned 192.168.33.9" ;;
esac
exit 0
STUB
  cat >"$d/bin/curl" <<STUB
#!/bin/bash
if [ "\$(cat "$d/ups")" -ge "$pass_from" ]; then printf 200; else printf 000; fi
STUB
  cat >"$d/bin/dock2nano" <<STUB
#!/bin/bash
echo "dock2nano \$*" >>"$d/calls"
case " \$* " in
  *" --repair "*)
    if [ "$repair" = 1 ]; then
      echo "finding 1: sharedlib"
      echo "repair: copied /lib/libjli.so"
      echo "1 finding, 1 repaired (sharedlib libjli.so), 0 remaining"
      echo "dock2nano did not run ops: run ops again to see whether the repair is enough."
    else
      echo "finding 1: sharedlib"
      echo "1 finding, 0 repaired, 1 remaining"
      exit 1
    fi ;;
  *) echo "finding 1: sharedlib"; echo "1 finding, 0 repaired, 1 remaining"; exit 1 ;;
esac
STUB
  chmod +x "$d/bin/ops" "$d/bin/curl" "$d/bin/dock2nano"

  local rc=0
  PATH="$d/bin:$PATH" D2N="$d/bin/dock2nano" OPS_HOME="$d" VERIFY_OUT="$d/out" VERIFY_INSTANCE=web \
    VERIFY_PACKAGE="$d/pkg" VERIFY_IMAGE=img VERIFY_PROBE_INTERVAL=1 \
    "$verify" "$d/compose" "http://@ip@:8080/" 3 6 >"$d/log" 2>&1 || rc=$?
  echo "=== row $name: exit $rc"
  cat "$d/log"
  ROW_RC=$rc
  ROW_LOG=$d/log
  ROW_CALLS=$d/calls
  ROW_OUT=$d/out
}

row repair-then-ok 2 0 1
assert "repair-then-ok: VERIFY result=ok tries=2" "grep -q '^VERIFY result=ok tries=2 ' '$ROW_LOG'"
assert "repair-then-ok: exit status 0" "[ '$ROW_RC' = 0 ]"
assert "repair-then-ok: diagnose --repair was called" "grep -q 'dock2nano diagnose .*--repair' '$ROW_CALLS'"
assert "repair-then-ok: ops compose up ran twice" "[ \"\$(grep -c '^ops compose up' '$ROW_CALLS')\" = 2 ]"

row nothing-repaired 2 0 0
assert "nothing-repaired: VERIFY result=fail tries=1" "grep -q '^VERIFY result=fail tries=1 ' '$ROW_LOG'"
assert "nothing-repaired: exit status 1" "[ '$ROW_RC' = 1 ]"
assert "nothing-repaired: ops compose up ran once" "[ \"\$(grep -c '^ops compose up' '$ROW_CALLS')\" = 1 ]"

row up-fails-once 2 1 0
assert "up-fails-once: VERIFY result=ok tries=2" "grep -q '^VERIFY result=ok tries=2 ' '$ROW_LOG'"
assert "up-fails-once: exit status 0" "[ '$ROW_RC' = 0 ]"
assert "up-fails-once: the diagnose of attempt 1 repaired nothing" "grep -q ', 0 repaired' '$ROW_OUT/diagnose-repair-attempt-1.txt'"

if [ "$failures" -gt 0 ]; then
  echo "test-verify: $failures assertion(s) failed"
  exit 1
fi
echo "test-verify: all assertions passed"
