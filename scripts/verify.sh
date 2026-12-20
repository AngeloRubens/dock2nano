#!/usr/bin/env bash
# verify.sh: bring a converted compose project up with ops, probe it, and when it does not answer
# read the console with "dock2nano diagnose", repair what can be repaired and try again.
#
# usage: scripts/verify.sh COMPOSE_DIR PROBE [TRIES] [WAIT_SECONDS]
#
#   COMPOSE_DIR   the directory that "dock2nano convert -o" wrote (it holds compose.yaml)
#   PROBE         http://HOST:PORT/path or https://... (green: status 2xx or 3xx) or HOST:PORT (green:
#                 the port is open). The text @ip@ in the probe is replaced by the address that the guest of
#                 VERIFY_INSTANCE printed on its console ("assigned 192.168.33.N"), read again at every probe.
#   TRIES         attempts, default 3
#   WAIT_SECONDS  how long one attempt waits for the probe, default 120
#
# environment (all optional):
#   VERIFY_OUT       output directory, default ./verify-out
#   OPS_HOME         ops home, default $HOME
#   D2N              the dock2nano binary, default dock2nano
#   VERIFY_INSTANCE  the instance name shown by "ops instance list"; its console is saved and read
#                    (needed for @ip@ and for diagnose)
#   VERIFY_PACKAGE   one glob (it may hold spaces, not a newline) of the package folder that holds sysroot/, for
#                    diagnose --repair; the first match is used
#   VERIFY_IMAGE     image the repair copies files from
#   VERIFY_PROBE_INTERVAL  seconds between two probes, default 5
#   VERIFY_UP_GRACE        seconds to wait for "ops compose up" to end after a failed probe, default 30
#   VERIFY_EXPECT_STATUS   exact HTTP status (200–599)
#   VERIFY_EXPECT_BODY     literal substring of an HTTP response up to 1 MiB; defaults to HTTP 2xx without an exact status
#   VERIFY_HOST            HTTP Host header (hostname with optional port)
# Linux only: it uses setsid, GNU timeout and sudo kill on a process group.
# Numbers (TRIES, WAIT_SECONDS, VERIFY_PROBE_INTERVAL, VERIFY_UP_GRACE) have at most nine digits; TRIES is at least 1.
#
# After a run that does not end ok, the "ops compose up" that still runs is ended (its process group
# id is in VERIFY_OUT/up.pgid). After ok it keeps running.
# Output: console-attempt-N.txt, up-attempt-N.log, diagnose-attempt-N.txt, diagnose-repair-attempt-N.txt
# and summary.txt in VERIFY_OUT. The last line printed is always
#   VERIFY result=ok|fail|usage tries=N probe=... last=...
# Exit status: 0 ok, 1 fail, 2 usage error.
# With no HTTP assertions, a green probe reports readiness only.
set -euo pipefail

# The last line of "dock2nano diagnose --repair" is "N finding(s), M repaired[ (...)], K remaining"
# (cmd/diagnose.go, printDiagnosis). This is the only place of the pattern; cmd/diagnose_test.go reads it from here.
summary_re='^[0-9]+ findings?, [0-9]+ repaired'

out=${VERIFY_OUT:-./verify-out}
result=fail
attempt=0
last=not-run
probe=${2:-none}
up_pid=""
up_pgid=""
response_body=""

# shellcheck disable=SC2317  # called by the trap
finish() {
  if [ -n "$response_body" ]; then rm -f -- "$response_body"; fi
  # a run that does not end ok leaves no "ops compose up" behind (it may still run, for example after
  # the last attempt); after ok it keeps running, it holds the instances
  if [ "$result" != ok ] && [ -n "$up_pid" ]; then stop_up; fi
  # one line: no newline or carriage return of the probe (a wrong argument) reaches it
  local shown=${probe//[$'\n\r']/ }
  local line="VERIFY result=$result tries=$attempt probe=$shown last=$last"
  echo "$line"
  if [ -d "$out" ]; then echo "$line" >"$out/summary.txt"; fi
}
trap finish EXIT

die_usage() {
  echo "$1" >&2
  echo "usage: $0 COMPOSE_DIR PROBE [TRIES] [WAIT_SECONDS]" >&2
  result=usage
  exit 2
}

# a whole number of at most nine digits (a longer one is not a number that the script can count with)
is_uint() {
  case "$1" in '' | *[!0-9]*) return 1 ;; esac
  [ "${#1}" -le 9 ]
}

if [ "$#" -lt 2 ] || [ "$#" -gt 4 ]; then die_usage "two to four arguments are needed"; fi
dir=$1
tries=${3:-3}
wait_s=${4:-120}
interval=${VERIFY_PROBE_INTERVAL:-5}
up_grace=${VERIFY_UP_GRACE:-30}
if ! is_uint "$tries" || [ "$tries" -eq 0 ]; then die_usage "TRIES must be a positive number"; fi
if ! is_uint "$wait_s"; then die_usage "WAIT_SECONDS must be a number"; fi
if ! is_uint "$interval"; then die_usage "VERIFY_PROBE_INTERVAL must be a number"; fi
if ! is_uint "$up_grace"; then die_usage "VERIFY_UP_GRACE must be a number"; fi
if [[ "$probe" =~ ^https?://[^[:space:]]+$ ]] || [[ "$probe" =~ ^[^[:space:]:/]+:[0-9]+$ ]]; then
  :
else
  probe=invalid
  die_usage "PROBE must be http(s)://HOST:PORT/path or HOST:PORT"
fi
expected_status=${VERIFY_EXPECT_STATUS:-}
expected_body=${VERIFY_EXPECT_BODY:-}
host=${VERIFY_HOST:-}
if [ -n "$expected_status$expected_body$host" ] && [[ "$probe" != http://* && "$probe" != https://* ]]; then
  die_usage "VERIFY_EXPECT_STATUS, VERIFY_EXPECT_BODY and VERIFY_HOST require an HTTP probe"
fi
if [ -n "$expected_status" ] && [[ ! "$expected_status" =~ ^[2-5][0-9][0-9]$ ]]; then
  die_usage "VERIFY_EXPECT_STATUS must be a three-digit HTTP status from 200 to 599"
fi
if [ -n "$host" ]; then
  host_pattern='^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*\.?(:([0-9]{1,5}))?$'
  if [[ ! "$host" =~ $host_pattern ]]; then
    die_usage "VERIFY_HOST must be a hostname with an optional port"
  fi
  port=${BASH_REMATCH[5]}
  if [ -n "$port" ] && (( 10#$port < 1 || 10#$port > 65535 )); then
    die_usage "VERIFY_HOST port must be from 1 to 65535"
  fi
fi
[ -f "$dir/compose.yaml" ] || die_usage "no compose.yaml in $dir"
case "$dir" in *$'\n'*) die_usage "COMPOSE_DIR must not hold a newline" ;; esac
case "${VERIFY_INSTANCE:-}" in *$'\n'*) die_usage "VERIFY_INSTANCE must not hold a newline" ;; esac

ops_home=${OPS_HOME:-$HOME}
d2n=${D2N:-dock2nano}
instance=${VERIFY_INSTANCE:-}
pkg_glob=${VERIFY_PACKAGE:-}
image=${VERIFY_IMAGE:-}
case "$pkg_glob" in *$'\n'*) die_usage "VERIFY_PACKAGE must not hold a newline" ;; esac
mkdir -p "$out"
if [ -n "$expected_body" ]; then response_body=$(mktemp "$out/.probe-body.XXXXXXXX"); fi
dir=$(cd "$dir" && pwd)
compose=$dir/compose.yaml

ops() {
  sudo env OPS_HOME="$ops_home" PATH="$PATH" ops "$@"
}

# the address of the guest: the last "assigned 192.168.33.N" of its console
guest_ip() {
  [ -n "$instance" ] || return 0
  ops instance logs "$instance" 2>/dev/null | grep -o 'assigned 192\.168\.33\.[0-9]*' | tail -1 | awk '{print $2}' || true
}

# A Bash string cannot contain NUL. Read one NUL-delimited segment at a time
# so the literal substring cannot accidentally match across those bytes.
body_matches() {
  local segment=""
  while IFS= read -r -d '' segment || [ -n "$segment" ]; do
    if [[ "$segment" == *"$expected_body"* ]]; then return 0; fi
  done <"$response_body"
  return 1
}

# probe_once sets last to a status code or a short failure reason.
probe_once() {
  local target=$probe ip code destination=/dev/null
  local curl_args=(-q -g -s -m 5)
  if [[ "$target" == *@ip@* ]]; then
    ip=$(guest_ip)
    if [ -z "$ip" ]; then
      last=noaddress
      return 1
    fi
    target=${target//@ip@/$ip}
  fi
  if [[ "$target" == http://* || "$target" == https://* ]]; then
    if [ -n "$host" ]; then curl_args+=(-H "Host: $host"); fi
    if [ -n "$response_body" ]; then
      destination=$response_body
      curl_args+=(--max-filesize 1048576)
      : >"$response_body"
    fi
    # The file limit also bounds writes with curl versions that only check
    # --max-filesize against a known Content-Length.
    if ! code=$(
      if [ -n "$response_body" ]; then ulimit -f 1024 || exit 1; fi
      curl "${curl_args[@]}" -o "$destination" -w '%{http_code}' -- "$target" 2>/dev/null
    ); then
      # Readiness historically accepts successful headers even when a streaming
      # response never ends. Functional assertions require a complete transfer.
      if [ -z "$expected_status$expected_body" ]; then
        last=$code
        [[ "$code" =~ ^[23][0-9][0-9]$ ]] && return 0
        return 1
      fi
      last=curl-error
      return 1
    fi
    last=$code
    if [ -n "$expected_status" ]; then
      [ "$code" = "$expected_status" ] || return 1
    elif [ -n "$expected_body" ]; then
      [[ "$code" =~ ^2[0-9][0-9]$ ]] || return 1
    else
      [[ "$code" =~ ^[23][0-9][0-9]$ ]] || return 1
    fi
    if [ -n "$expected_body" ] && ! body_matches; then
      last=body-mismatch:$code
      return 1
    fi
    return 0
  fi
  # The host and port are arguments of the inner shell.
  # shellcheck disable=SC2016  # the $1 and $2 are for the inner shell
  if timeout 5 bash -c 'exec 3<>"/dev/tcp/$1/$2"' _ "${target%:*}" "${target##*:}" 2>/dev/null; then
    last=open
    return 0
  fi
  last=closed
  return 1
}

wait_probe() {
  local start=$SECONDS
  while :; do
    if probe_once; then return 0; fi
    [ $((SECONDS - start)) -lt "$wait_s" ] || return 1
    sleep "$interval"
  done
}

# repaired_count reads only the summary line of diagnose; no summary line is 0
repaired_count() {
  local n
  n=$(grep -oE "$summary_re" "$1" | tail -1 | awk '{print $3}' || true)
  echo "${n:-0}"
}

# alive: the pid is a running background job of this shell. The job table is used, not /proc
# (a /proc mounted with hidepid hides the process) and not kill -0 (not permitted for a root process).
alive() {
  local p
  for p in $(jobs -rp); do
    [ "$p" = "$1" ] && return 0
  done
  return 1
}

# stop_up ends an "ops compose up" that is still running: the whole process group that setsid made
# (sudo and ops run as root), TERM first, then KILL after ten seconds, and it waits, so that the
# "ops compose down" of the next attempt cannot race with it
stop_up() {
  if [ -n "$up_pid" ] && alive "$up_pid"; then
    sudo kill -TERM -- "-$up_pgid" 2>/dev/null || true
    for _ in 1 2 3 4 5 6 7 8 9 10; do
      alive "$up_pid" || break
      sleep 1
    done
    if alive "$up_pid"; then
      sudo kill -KILL -- "-$up_pgid" 2>/dev/null || true
      sleep 1
    fi
  fi
  # wait only for a process that has ended (it would not return for one that is still there)
  if [ -n "$up_pid" ] && ! alive "$up_pid"; then wait "$up_pid" 2>/dev/null || true; fi
  up_pid=""
}

while [ "$attempt" -lt "$tries" ]; do
  attempt=$((attempt + 1))
  echo "VERIFY attempt $attempt of $tries: ops compose up -f $compose"
  if [ "$attempt" -gt 1 ]; then
    stop_up
    (cd "$dir" && ops compose down) >/dev/null 2>&1 || true
    sleep 5
  fi
  # in the background, to a file and not a pipe: the qemu processes outlive ops. setsid makes it the
  # leader of its own process group, so that stop_up can end sudo and ops together.
  # shellcheck disable=SC2016  # the $1, $2, $3 and $PATH are for the inner shell
  setsid bash -c 'cd "$1" && exec sudo env OPS_HOME="$2" PATH="$PATH" ops compose up -f "$3"' _ \
    "$dir" "$ops_home" "$compose" >"$out/up-attempt-$attempt.log" 2>&1 &
  up_pid=$!
  up_pgid=$up_pid
  echo "$up_pgid" >"$out/up.pgid"

  if wait_probe; then
    echo "VERIFY probe answered $last on attempt $attempt"
    result=ok
    break
  fi
  echo "VERIFY probe did not answer on attempt $attempt (last answer: $last)"

  # ops compose up may still be running: wait a bounded time for its end before classifying it
  waited=0
  while [ "$waited" -lt "$up_grace" ] && alive "$up_pid"; do
    sleep 1
    waited=$((waited + 1))
  done
  up_ok=ok
  if alive "$up_pid"; then
    up_ok=running
  elif ! wait "$up_pid"; then
    up_ok=failed
  fi
  echo "VERIFY ops compose up: $up_ok"

  # the console, before the down of the next attempt removes the instance
  ops instance list >"$out/instances-attempt-$attempt.txt" 2>&1 || true
  if [ -n "$instance" ]; then
    ops instance logs "$instance" >"$out/console-attempt-$attempt.txt" 2>&1 || true
  else
    : >"$out/console-attempt-$attempt.txt"
  fi
  echo "VERIFY console of ${instance:-none}: $(wc -l <"$out/console-attempt-$attempt.txt") lines"

  repaired=0
  if [ -s "$out/console-attempt-$attempt.txt" ]; then
    "$d2n" diagnose --console "$out/console-attempt-$attempt.txt" >"$out/diagnose-attempt-$attempt.txt" 2>&1 || true
    sed -n '1,60p' "$out/diagnose-attempt-$attempt.txt" | cut -c1-260
    if [ -n "$pkg_glob" ] && [ -n "$image" ]; then
      pkgs=()
      # compgen -G expands the pattern as a glob without splitting it at spaces
      mapfile -t pkgs < <(compgen -G "$pkg_glob" || true)
      pkg=""
      for p in "${pkgs[@]}"; do
        if [ -d "$p" ]; then
          pkg=$p
          break
        fi
      done
      if [ -n "$pkg" ]; then
        "$d2n" diagnose --console "$out/console-attempt-$attempt.txt" --package "$pkg" --image "$image" --repair \
          >"$out/diagnose-repair-attempt-$attempt.txt" 2>&1 || true
        sed -n '1,80p' "$out/diagnose-repair-attempt-$attempt.txt" | cut -c1-260
        repaired=$(repaired_count "$out/diagnose-repair-attempt-$attempt.txt")
      else
        echo "VERIFY no folder matches VERIFY_PACKAGE=$pkg_glob (a match that is a file is not one); no repair"
      fi
    fi
  else
    echo "VERIFY the console is empty: diagnose has nothing to read"
  fi

  # bring up again when something was repaired, or when ops compose up itself failed
  # (docs/limits.md: ip timeout, the dns instance can be late)
  if [ "$repaired" -gt 0 ] || [ "$up_ok" = failed ]; then
    if [ "$attempt" -lt "$tries" ]; then
      echo "VERIFY again: repaired=$repaired up=$up_ok"
    else
      echo "VERIFY no attempts left: repaired=$repaired up=$up_ok"
    fi
    continue
  fi
  echo "VERIFY nothing repaired and ops did not fail: another attempt would change nothing"
  break
done

if [ "$result" = ok ]; then
  exit 0
fi
exit 1
