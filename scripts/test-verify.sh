#!/usr/bin/env bash
# test-verify.sh: tests scripts/verify.sh without ops, qemu or kvm (VERIFY_SH names another copy of the script).
# Stub executables of ops, dock2nano and curl are put first in PATH. The stub of dock2nano prints
# the last line of "diagnose --repair" in the format of cmd/diagnose.go:
#   "N finding(s), M repaired (kind path, ...), K remaining"   and, when M > 0,
#   "dock2nano did not run ops: run ops again to see whether the repair is enough."
# A stub "sudo" runs its arguments as they are (no root, no pty), so that the process group of
# "ops compose up" is the one that setsid made and a kill of the group can be told from a kill of one pid.
# Needs: bash, python3 (one row listens on a port), GNU timeout, setsid, kill (Linux). Every ASSERT line
# is printed with its result; the script exits 1 when one fails.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
verify=${VERIFY_SH:-$here/verify.sh}
root=$(mktemp -d)
listener=""
cleanup() {
  [ -z "$listener" ] || kill "$listener" 2>/dev/null || true
  rm -rf "$root"
}
trap cleanup EXIT
failures=0

# isrun PID: the process exists and is not a zombie
isrun() {
  [ -d "/proc/$1" ] && ! grep -q '^State:[[:space:]]*Z' "/proc/$1/status"
}

assert() {
  local what=$1 cond=$2
  if eval "$cond"; then
    echo "ASSERT ok: $what"
  else
    echo "ASSERT FAILED: $what"
    failures=$((failures + 1))
  fi
}

# stubs DIR PASS_FROM UP_FAILS UP_DELAY DIAG [UP_HANG]
#   PASS_FROM  the probe answers 200 from this attempt of ops compose up on (99: never)
#   UP_FAILS   1: ops compose up exits 1 on its first run (ip timeout), after UP_DELAY seconds
#   UP_HANG    1: the first ops compose up runs until it gets TERM (it writes up1.pid, starts a child that its
#              TERM trap does not kill and writes up1.child, and up1.killed from its trap); the second one
#              writes up2.saw and up2.sawchild: "alive" or "gone" for the first process and for its child
#   DIAG       repair: diagnose --repair repairs one finding; none: nothing; nosummary: no summary line at all
stubs() {
  local d=$1 pass_from=$2 up_fails=$3 delay=$4 diag=$5 hang=${6:-0}
  mkdir -p "$d/bin"
  echo 0 >"$d/ups"
  : >"$d/calls"
  cat >"$d/bin/ops" <<STUB
#!/bin/bash
echo "ops \$*" >>"$d/calls"
case "\$1 \$2" in
  "compose up")
    n=\$(( \$(cat "$d/ups") + 1 )); echo "\$n" >"$d/ups"
    if [ "$up_fails" = 1 ] && [ "\$n" = 1 ]; then sleep $delay; echo "ip timeout"; exit 1; fi
    if [ "$hang" = 1 ] && [ "\$n" = 1 ]; then
      echo \$\$ >"$d/up1.pid"
      sleep 130 &
      echo \$! >"$d/up1.child"
      trap 'echo killed >"$d/up1.killed"; exit 143' TERM
      wait
      exit 1
    fi
    if [ "$hang" = 1 ] && [ "\$n" = 2 ]; then
      isrun() { [ -d "/proc/\$1" ] && ! grep -q '^State:[[:space:]]*Z' "/proc/\$1/status"; }
      if isrun "\$(cat "$d/up1.pid")"; then echo alive >"$d/up2.saw"; else echo gone >"$d/up2.saw"; fi
      if isrun "\$(cat "$d/up1.child")"; then echo alive >"$d/up2.sawchild"; else echo gone >"$d/up2.sawchild"; fi
    fi
    exit 0 ;;
  "compose down")
    echo "down-cwd \$PWD" >>"$d/calls" ;;
  "instance logs")
    echo "booting"; echo "en1: assigned 192.168.33.9" ;;
esac
exit 0
STUB
  cat >"$d/bin/curl" <<STUB
#!/bin/bash
url=\${@: -1}
destination=/dev/null
while [ "\$#" -gt 1 ]; do
  case "\$1" in
    -o) destination=\$2; shift ;;
    -H) printf 'curl header %s\\n' "\$2" >>"$d/calls"; shift ;;
    -L|--location) echo 'curl follows redirects' >>"$d/calls" ;;
    --max-filesize) printf 'curl size limit %s\\n' "\$2" >>"$d/calls"; shift ;;
  esac
  shift
done
echo "curl \$url" >>"$d/calls"
if [ "\$url" != "http://192.168.33.9:8080/" ]; then printf 000; exit 0; fi
if [ "\$(cat "$d/ups")" -ge "$pass_from" ]; then
  status=\${STUB_STATUS:-200}
  body=\${STUB_BODY:-}
else
  status=\${STUB_EARLY_STATUS:-000}
  body=\${STUB_EARLY_BODY:-}
fi
printf '%s' "\$status"
{
  printf '%s' "\$body"
  if [ "\${STUB_OVERSIZED:-0}" = 1 ]; then head -c 1048577 /dev/zero || exit 63; fi
} >"\$destination"
exit "\${STUB_CURL_EXIT:-0}"
STUB
  cat >"$d/bin/dock2nano" <<STUB
#!/bin/bash
echo "dock2nano \$*" >>"$d/calls"
case " \$* " in
  *" --repair "*)
    case "$diag" in
      repair)
        echo "finding 1: sharedlib"
        echo "  repair: copied /lib/libjli.so"
        echo "1 finding, 1 repaired (sharedlib libjli.so), 0 remaining"
        echo "dock2nano did not run ops: run ops again to see whether the repair is enough." ;;
      nosummary)
        echo "finding 1: sharedlib"
        echo "  repair: not repaired: 2 repaired files could not be copied, 1 repaired earlier"
        exit 1 ;;
      *)
        echo "finding 1: sharedlib"
        echo "1 finding, 0 repaired, 1 remaining"
        exit 1 ;;
    esac ;;
  *) echo "finding 1: sharedlib"; echo "1 finding, 0 repaired, 1 remaining"; exit 1 ;;
esac
STUB
  printf '#!/bin/bash\nexec "$@"\n' >"$d/bin/sudo"
  chmod +x "$d/bin/ops" "$d/bin/curl" "$d/bin/dock2nano" "$d/bin/sudo"
}

# run_verify DIR ARGS...: runs verify.sh from DIR (not from the compose directory)
run_verify() {
  local d=$1
  shift
  local rc=0
  (cd "$d" && PATH="$d/bin:$PATH" D2N="$d/bin/dock2nano" OPS_HOME="$d" VERIFY_OUT="$d/out" VERIFY_INSTANCE="${ROW_INSTANCE-web}" \
    VERIFY_PACKAGE="${ROW_PKG_GLOB:-$d/pkg}" VERIFY_IMAGE=img VERIFY_PROBE_INTERVAL=1 VERIFY_UP_GRACE="${ROW_GRACE:-20}" \
    VERIFY_EXPECT_STATUS="${ROW_EXPECT_STATUS:-}" VERIFY_EXPECT_BODY="${ROW_EXPECT_BODY:-}" VERIFY_HOST="${ROW_HOST:-}" \
    timeout 120 "$verify" "$@") >"$d/log" 2>&1 || rc=$?
  echo "=== $(basename "$d"): exit $rc"
  cat "$d/log"
  assert "$(basename "$d"): verify.sh did not time out (exit 124)" "[ '$rc' != 124 ]"
  ROW_RC=$rc
  ROW_LOG=$d/log
  ROW_CALLS=$d/calls
  ROW_OUT=$d/out
}

# row NAME PASS_FROM UP_FAILS DIAG [UP_DELAY] [WAIT] [UP_HANG] [GRACE] [TRIES]
row() {
  local name=$1 pass_from=$2 up_fails=$3 diag=$4 delay=${5:-0} wait_s=${6:-6} hang=${7:-0}
  ROW_GRACE=${8:-20}
  local d=$root/$name
  mkdir -p "$d/compose" "$d/pkg/sysroot" "$d/out"
  : >"$d/compose/compose.yaml"
  stubs "$d" "$pass_from" "$up_fails" "$delay" "$diag" "$hang"
  run_verify "$d" "$d/compose" "http://@ip@:8080/" "${9:-3}" "$wait_s"
  ROW_GRACE=20
}

row repair-then-ok 2 0 repair
assert "repair-then-ok: VERIFY result=ok tries=2" "grep -q '^VERIFY result=ok tries=2 ' '$ROW_LOG'"
assert "repair-then-ok: exit status 0" "[ '$ROW_RC' = 0 ]"
assert "repair-then-ok: diagnose --repair was called" "grep -q 'dock2nano diagnose .*--repair' '$ROW_CALLS'"
assert "repair-then-ok: ops compose up ran twice" "[ \"\$(grep -c '^ops compose up' '$ROW_CALLS')\" = 2 ]"
assert "repair-then-ok: curl got the address of the guest (192.168.33.9)" "grep -q '^curl http://192.168.33.9:8080/\$' '$ROW_CALLS' && ! grep -q '@ip@' '$ROW_CALLS'"
assert "repair-then-ok: ops compose down ran in the compose directory" "grep -q '^down-cwd $root/repair-then-ok/compose\$' '$ROW_CALLS'"

row nothing-repaired 2 0 none
assert "nothing-repaired: VERIFY result=fail tries=1" "grep -q '^VERIFY result=fail tries=1 ' '$ROW_LOG'"
assert "nothing-repaired: exit status 1" "[ '$ROW_RC' = 1 ]"
assert "nothing-repaired: ops compose up ran once" "[ \"\$(grep -c '^ops compose up' '$ROW_CALLS')\" = 1 ]"

row no-summary-line 2 0 nosummary
assert "no-summary-line: VERIFY result=fail tries=1 (a line with the word repaired is not a summary)" "grep -q '^VERIFY result=fail tries=1 ' '$ROW_LOG'"
assert "no-summary-line: exit status 1" "[ '$ROW_RC' = 1 ]"

row up-fails-once 2 1 none
assert "up-fails-once: VERIFY result=ok tries=2" "grep -q '^VERIFY result=ok tries=2 ' '$ROW_LOG'"
assert "up-fails-once: exit status 0" "[ '$ROW_RC' = 0 ]"
assert "up-fails-once: the diagnose of attempt 1 repaired nothing" "grep -q ', 0 repaired' '$ROW_OUT/diagnose-repair-attempt-1.txt'"

# ops compose up fails 8 seconds in, after the probe window of 3 seconds: it must be waited for
row up-fails-late 2 1 none 8 3
assert "up-fails-late: VERIFY result=ok tries=2 (ops up failed after the probe window)" "grep -q '^VERIFY result=ok tries=2 ' '$ROW_LOG'"
assert "up-fails-late: ops compose up was classified failed" "grep -q '^VERIFY ops compose up: failed' '$ROW_LOG'"

# ops compose up still runs after the probe window and the grace: it is classified running, nothing is
# repaired, so the script stops after one attempt
row up-keeps-running 99 0 none 0 3 1 3
assert "up-keeps-running: ops compose up was classified running" "grep -q '^VERIFY ops compose up: running' '$ROW_LOG'"
assert "up-keeps-running: VERIFY result=fail tries=1" "grep -q '^VERIFY result=fail tries=1 ' '$ROW_LOG'"
assert "up-keeps-running: exit status 1 (not 124, a timeout)" "[ '$ROW_RC' = 1 ]"
assert "up-keeps-running: the process group of ops compose up was written to up.pgid" "[ -s '$ROW_OUT/up.pgid' ]"
assert "up-keeps-running: the ops compose up that still ran got TERM at the exit of verify.sh" "[ -f '$root/up-keeps-running/up1.killed' ]"
assert "up-keeps-running: its child is gone too (the group was ended)" "! isrun \"\$(cat '$root/up-keeps-running/up1.child')\""

# ops compose up still runs after the grace and a repair brings a second attempt: the first process (root,
# started through sudo) must be ended, and be gone when the second ops compose up starts
row stop-up 2 0 repair 0 3 1 3
assert "stop-up: VERIFY result=ok tries=2" "grep -q '^VERIFY result=ok tries=2 ' '$ROW_LOG'"
assert "stop-up: the first ops compose up got TERM (its trap wrote the marker)" "[ -f '$root/stop-up/up1.killed' ]"
assert "stop-up: the first process was gone when the second ops compose up started" "[ \"\$(cat '$root/stop-up/up2.saw' 2>/dev/null)\" = gone ]"
assert "stop-up: the child of the first process was gone when the second ops compose up started (group kill, not pid kill)" "[ \"\$(cat '$root/stop-up/up2.sawchild' 2>/dev/null)\" = gone ]"
assert "stop-up: the first process does not exist at the end" "! isrun \"\$(cat '$root/stop-up/up1.pid')\""

# the last attempt of TRIES=1 failed: no second attempt is announced
row no-attempts-left 2 1 none 0 6 0 20 1
assert "no-attempts-left: VERIFY result=fail tries=1" "grep -q '^VERIFY result=fail tries=1 ' '$ROW_LOG'"
assert "no-attempts-left: the log says no attempts left" "grep -q '^VERIFY no attempts left: repaired=0 up=failed' '$ROW_LOG'"
assert "no-attempts-left: the log does not announce another attempt" "! grep -q '^VERIFY again' '$ROW_LOG'"

# a package pattern that matches a file first and a folder second, and has a space in it
d=$root/glob-with-space
mkdir -p "$d/compose" "$d/pkg dir/proj_web/sysroot" "$d/out"
: >"$d/pkg dir/a_web"
: >"$d/compose/compose.yaml"
stubs "$d" 2 0 0 repair
ROW_PKG_GLOB="$d/pkg dir/*_web" run_verify "$d" "$d/compose" "http://@ip@:8080/" 3 6
assert "glob-with-space: VERIFY result=ok tries=2" "grep -q '^VERIFY result=ok tries=2 ' '$ROW_LOG'"
assert "glob-with-space: --package is the folder that matched" "grep -qF -- '--package $d/pkg dir/proj_web --image img --repair' '$ROW_CALLS'"

# a port probe (HOST:PORT) on a port that is open
port=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')
python3 -c 'import socket,sys,time
s=socket.socket();s.setsockopt(socket.SOL_SOCKET,socket.SO_REUSEADDR,1);s.bind(("127.0.0.1",int(sys.argv[1])));s.listen(5);time.sleep(120)' "$port" &
listener=$!
sleep 1
d=$root/tcp-open
mkdir -p "$d/compose" "$d/out"
: >"$d/compose/compose.yaml"
stubs "$d" 99 0 0 none
run_verify "$d" "$d/compose" "127.0.0.1:$port" 2 6
assert "tcp-open: VERIFY result=ok tries=1 last=open" "grep -q '^VERIFY result=ok tries=1 .* last=open\$' '$ROW_LOG'"
kill "$listener" 2>/dev/null || true
listener=""

# usage errors: exit 2, the last line says usage, ops was not run
usage_row() {
  local name=$1
  shift
  local d=$root/usage-$name
  mkdir -p "$d/compose" "$d/out"
  : >"$d/compose/compose.yaml"
  stubs "$d" 99 0 0 none
  local args=()
  local a
  for a in "$@"; do args+=("${a//@D@/$d}"); done
  run_verify "$d" "${args[@]}"
  assert "usage $name: exit status 2" "[ '$ROW_RC' = 2 ]"
  assert "usage $name: last line is VERIFY result=usage" "tail -1 '$ROW_LOG' | grep -q '^VERIFY result=usage tries=0 '"
  assert "usage $name: ops was not run" "! grep -q '^ops ' '$ROW_CALLS'"
}
usage_row bad-scheme "@D@/compose" "ftp://host:1/"
usage_row no-port "@D@/compose" "host"
usage_row shell-text "@D@/compose" '127.0.0.1:1;touch @D@/pwned'
assert "usage shell-text: nothing was executed from the probe" "[ ! -e '$root/usage-shell-text/pwned' ]"
usage_row tries-not-a-number "@D@/compose" "http://@ip@:80/" abc
usage_row tries-zero "@D@/compose" "http://@ip@:80/" 0
usage_row wait-negative "@D@/compose" "http://@ip@:80/" 3 -1
usage_row no-compose "@D@/nothing" "http://@ip@:80/"
usage_row one-argument "@D@/compose"
usage_row tries-too-long "@D@/compose" "http://@ip@:80/" 99999999999999999999
usage_row wait-too-long "@D@/compose" "http://@ip@:80/" 3 1234567890
# a probe with a newline and a line that looks like a result, with a wrong TRIES (the probe is checked after it):
# the last line must stay one line and no line may say ok
usage_row nl-probe "@D@/compose" $'http://x:1/\nVERIFY result=ok tries=9 probe=x' abc
assert "usage nl-probe: the probe could not add a line (no VERIFY result=ok)" "! grep -q '^VERIFY result=ok' '$root/usage-nl-probe/log'"
assert "usage nl-probe: exactly one VERIFY result line" "[ \"\$(grep -c '^VERIFY result=' '$root/usage-nl-probe/log')\" = 1 ]"
d=$root/usage-interval
mkdir -p "$d/compose" "$d/out"
: >"$d/compose/compose.yaml"
stubs "$d" 99 0 0 none
rc=0
(cd "$d" && PATH="$d/bin:$PATH" VERIFY_OUT="$d/out" VERIFY_PROBE_INTERVAL=x "$verify" "$d/compose" "http://@ip@:80/") >"$d/log" 2>&1 || rc=$?
assert "usage interval: exit status 2 and VERIFY result=usage" "[ '$rc' = 2 ] && tail -1 '$d/log' | grep -q '^VERIFY result=usage '"

# a newline in COMPOSE_DIR (a folder that exists and holds compose.yaml) and in VERIFY_INSTANCE
d=$root/usage-nl-dir
nl=$d/nl$'\n'dir
mkdir -p "$nl" "$d/out"
: >"$nl/compose.yaml"
stubs "$d" 99 0 0 none
run_verify "$d" "$nl" "http://@ip@:80/"
assert "usage nl-dir: exit status 2" "[ '$ROW_RC' = 2 ]"
assert "usage nl-dir: last line is VERIFY result=usage" "tail -1 '$ROW_LOG' | grep -q '^VERIFY result=usage tries=0 '"
assert "usage nl-dir: ops was not run" "! grep -q '^ops ' '$ROW_CALLS'"
d=$root/usage-nl-instance
mkdir -p "$d/compose" "$d/out"
: >"$d/compose/compose.yaml"
stubs "$d" 99 0 0 none
ROW_INSTANCE=$'web\nx' run_verify "$d" "$d/compose" "http://@ip@:80/"
assert "usage nl-instance: exit status 2" "[ '$ROW_RC' = 2 ]"
assert "usage nl-instance: last line is VERIFY result=usage" "tail -1 '$ROW_LOG' | grep -q '^VERIFY result=usage tries=0 '"
assert "usage nl-instance: ops was not run" "! grep -q '^ops ' '$ROW_CALLS'"

# VERIFY_UP_GRACE is validated like the other numbers
d=$root/usage-grace
mkdir -p "$d/compose" "$d/out"
: >"$d/compose/compose.yaml"
stubs "$d" 99 0 0 none
rc=0
(cd "$d" && PATH="$d/bin:$PATH" VERIFY_OUT="$d/out" VERIFY_UP_GRACE=x "$verify" "$d/compose" "http://@ip@:80/") >"$d/log" 2>&1 || rc=$?
assert "usage grace: exit status 2 and VERIFY result=usage" "[ '$rc' = 2 ] && tail -1 '$d/log' | grep -q '^VERIFY result=usage '"
assert "usage grace: ops was not run" "! grep -q '^ops ' '$d/calls'"

# Functional assertions must distinguish HTTP readiness from the expected response.
STUB_BODY='readyx' ROW_EXPECT_BODY='ready.' row functional-wrong-body 1 0 none 0 2
assert "functional wrong body: HTTP 200 without the literal text fails" "[ '$ROW_RC' = 1 ] && grep -q 'last=body-mismatch:200$' '$ROW_LOG'"

STUB_BODY='ready' ROW_EXPECT_STATUS=201 ROW_EXPECT_BODY='ready' row functional-wrong-status 1 0 none 0 2
assert "functional wrong status: matching body with HTTP 200 fails when 201 is expected" "[ '$ROW_RC' = 1 ] && grep -q 'last=200$' '$ROW_LOG'"

STUB_STATUS=404 STUB_BODY='known missing' ROW_EXPECT_STATUS=404 ROW_EXPECT_BODY='known missing' row functional-explicit-status 1 0 none 0 2
assert "functional exact status: an explicitly expected 404 and matching body succeed" "[ '$ROW_RC' = 0 ] && grep -q 'last=404$' '$ROW_LOG'"

STUB_BODY='ready' STUB_CURL_EXIT=18 ROW_EXPECT_STATUS=200 ROW_EXPECT_BODY='ready' row functional-curl-error 1 0 none 0 2
assert "functional curl failure: matching HTTP status and body fail when curl exits nonzero" "[ '$ROW_RC' = 1 ] && grep -q 'last=curl-error$' '$ROW_LOG'"

STUB_STATUS=200 STUB_CURL_EXIT=28 ROW_HOST=app.example.test row readiness-stream 1 0 none 0 2
assert "readiness streaming: successful headers remain sufficient without assertions" "[ '$ROW_RC' = 0 ] && grep -q 'last=200$' '$ROW_LOG'"

STUB_STATUS=200 STUB_CURL_EXIT=28 ROW_EXPECT_STATUS=200 row functional-status-stream 1 0 none 0 2
assert "functional status-only: incomplete transfer fails despite matching headers" "[ '$ROW_RC' = 1 ] && grep -q 'last=curl-error$' '$ROW_LOG'"

STUB_STATUS=302 STUB_BODY='ready' ROW_EXPECT_BODY='ready' row functional-redirect 1 0 none 0 2
assert "functional redirect: a body assertion requires 2xx by default" "[ '$ROW_RC' = 1 ] && grep -q 'last=302$' '$ROW_LOG'"
assert "functional redirect: curl does not follow redirects" "! grep -q '^curl follows redirects$' '$ROW_CALLS'"

STUB_STATUS=302 row readiness-redirect 1 0 none 0 2
assert "readiness redirect: HTTP 302 still succeeds without assertions" "[ '$ROW_RC' = 0 ] && grep -q 'last=302$' '$ROW_LOG'"

STUB_BODY='ready' STUB_OVERSIZED=1 ROW_EXPECT_BODY='ready' row functional-oversized 1 0 none 0 2
assert "functional body cap: a response above 1 MiB fails despite a matching prefix" "[ '$ROW_RC' = 1 ] && grep -q 'last=curl-error$' '$ROW_LOG'"
assert "functional body cap: curl also receives the limit" "grep -q '^curl size limit 1048576$' '$ROW_CALLS'"

STUB_EARLY_STATUS=200 STUB_EARLY_BODY='first attempt' STUB_BODY=$'prefix\nready.\nsecond attempt' \
  ROW_EXPECT_STATUS=200 ROW_EXPECT_BODY=$'ready.\nsecond attempt' ROW_HOST=app.example.test:8080 \
  row functional-repair 2 0 repair 0 3
assert "functional repair: only the second attempt satisfies the HTTP checks" "[ '$ROW_RC' = 0 ] && grep -q '^VERIFY result=ok tries=2 .* last=200$' '$ROW_LOG'"
assert "functional repair: initial HTTP 200 goes through diagnose --repair" "grep -q 'last answer: body-mismatch:200' '$ROW_LOG' && grep -q 'dock2nano diagnose .*--repair' '$ROW_CALLS'"
assert "functional Host: curl receives the full Host header" "grep -q '^curl header Host: app.example.test:8080$' '$ROW_CALLS'"
assert "functional output: response body is neither logged nor retained" "! grep -q 'second attempt' '$ROW_LOG' && [ -z \"\$(find '$ROW_OUT' -name '.probe-body.*' -print)\" ]"

ROW_EXPECT_STATUS=20 usage_row status-short "@D@/compose" "http://@ip@:80/" 1 0
ROW_HOST=$'example.org\r\nX-Injected: yes' usage_row host-injection "@D@/compose" "http://@ip@:80/" 1 0
ROW_HOST=example.org:65536 usage_row host-port "@D@/compose" "http://@ip@:80/" 1 0
ROW_EXPECT_BODY='ready' usage_row http-only "@D@/compose" "@ip@:80" 1 0

if [ "$failures" -gt 0 ]; then
  echo "test-verify: $failures assertion(s) failed"
  exit 1
fi
echo "test-verify: all assertions passed"
