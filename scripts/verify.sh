#!/usr/bin/env bash
# verify.sh: bring a converted compose project up with ops, probe it, and when it does not answer
# read the console with "dock2nano diagnose", repair what can be repaired and try again.
#
# usage: scripts/verify.sh COMPOSE_DIR PROBE [TRIES] [WAIT_SECONDS]
#
#   COMPOSE_DIR   the directory that "dock2nano convert -o" wrote (it holds compose.yaml)
#   PROBE         http://HOST:PORT/path (green: status 2xx or 3xx) or HOST:PORT (green: the port is open).
#                 The text @ip@ in HOST is replaced by the address that the guest of VERIFY_INSTANCE
#                 printed on its console ("assigned 192.168.33.N"), read again at every probe.
#   TRIES         attempts, default 3
#   WAIT_SECONDS  how long one attempt waits for the probe, default 120
#
# environment (all optional):
#   VERIFY_OUT       output directory, default ./verify-out
#   OPS_HOME         ops home, default $HOME
#   D2N              the dock2nano binary, default dock2nano
#   VERIFY_INSTANCE  instance whose console is saved and read (needed for @ip@ and for diagnose)
#   VERIFY_PACKAGE   package folder that holds sysroot/ (a glob is fine), for diagnose --repair
#   VERIFY_IMAGE     image the repair copies files from
#   VERIFY_PROBE_INTERVAL  seconds between two probes, default 5
#
# Output: console-attempt-N.txt, up-attempt-N.log, diagnose-attempt-N.txt, diagnose-repair-attempt-N.txt
# and summary.txt in VERIFY_OUT. The last line printed is always
#   VERIFY result=ok|fail tries=N probe=...
# Exit status: 0 ok, 1 fail, 2 usage error.
# A green probe says that a port answered. It does not say that the program works.
set -euo pipefail

if [ "$#" -lt 2 ] || [ "$#" -gt 4 ]; then
  echo "usage: $0 COMPOSE_DIR PROBE [TRIES] [WAIT_SECONDS]" >&2
  exit 2
fi
dir=$1
probe=$2
tries=${3:-3}
wait_s=${4:-120}
case "$tries" in '' | *[!0-9]* | 0) echo "TRIES must be a positive number" >&2; exit 2 ;; esac
case "$wait_s" in '' | *[!0-9]*) echo "WAIT_SECONDS must be a number" >&2; exit 2 ;; esac
if [ ! -f "$dir/compose.yaml" ]; then
  echo "no compose.yaml in $dir" >&2
  exit 2
fi

out=${VERIFY_OUT:-./verify-out}
ops_home=${OPS_HOME:-$HOME}
d2n=${D2N:-dock2nano}
instance=${VERIFY_INSTANCE:-}
pkg_glob=${VERIFY_PACKAGE:-}
image=${VERIFY_IMAGE:-}
interval=${VERIFY_PROBE_INTERVAL:-5}
mkdir -p "$out"
compose=$(cd "$dir" && pwd)/compose.yaml

result=fail
attempt=0
last=not-run

# shellcheck disable=SC2317  # called by the trap
finish() {
  local line="VERIFY result=$result tries=$attempt probe=$probe last=$last"
  echo "$line" | tee "$out/summary.txt"
}
trap finish EXIT

ops() {
  sudo env OPS_HOME="$ops_home" PATH="$PATH" ops "$@"
}

# the address of the guest: the last "assigned 192.168.33.N" of its console
guest_ip() {
  [ -n "$instance" ] || return 0
  ops instance logs "$instance" 2>/dev/null | grep -o 'assigned 192\.168\.33\.[0-9]*' | tail -1 | awk '{print $2}' || true
}

# probe_once prints the answer: a status code, "open", "closed" or "noaddress"
probe_once() {
  local target=$probe ip
  if [[ "$target" == *@ip@* ]]; then
    ip=$(guest_ip)
    if [ -z "$ip" ]; then
      echo noaddress
      return 0
    fi
    target=${target//@ip@/$ip}
  fi
  if [[ "$target" == http://* || "$target" == https://* ]]; then
    curl -s -m 5 -o /dev/null -w '%{http_code}' "$target" || true
  else
    if timeout 5 bash -c "exec 3<>/dev/tcp/${target%:*}/${target##*:}" 2>/dev/null; then
      echo open
    else
      echo closed
    fi
  fi
}

# wait_probe polls for wait_s seconds; success is 2xx, 3xx or open
wait_probe() {
  local start=$SECONDS code=""
  while :; do
    code=$(probe_once)
    last=$code
    case "$code" in 2* | 3* | open) return 0 ;; esac
    [ $((SECONDS - start)) -lt "$wait_s" ] || return 1
    sleep "$interval"
  done
}

# repaired_count reads the last line of diagnose: "N finding(s), M repaired (...), K remaining"
repaired_count() {
  local n
  n=$(grep -o '[0-9]* repaired' "$1" | tail -1 | awk '{print $1}' || true)
  echo "${n:-0}"
}

up_pid=""
while [ "$attempt" -lt "$tries" ]; do
  attempt=$((attempt + 1))
  echo "VERIFY attempt $attempt of $tries: ops compose up -f $compose"
  if [ "$attempt" -gt 1 ]; then
    ops compose down >/dev/null 2>&1 || true
    sleep 5
  fi
  # in the background, to a file and not a pipe: the qemu processes outlive ops
  up_ok=ok
  ops compose up -f "$compose" >"$out/up-attempt-$attempt.log" 2>&1 &
  up_pid=$!

  if wait_probe; then
    echo "VERIFY probe answered $last on attempt $attempt"
    result=ok
    break
  fi
  echo "VERIFY probe did not answer on attempt $attempt (last answer: $last)"

  # ops compose up may have ended; collect its status without blocking when it still runs
  if kill -0 "$up_pid" 2>/dev/null; then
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
      pkg=""
      # shellcheck disable=SC2086  # the glob is wanted
      for pkg in $pkg_glob; do break; done
      if [ -n "$pkg" ] && [ -d "$pkg" ]; then
        "$d2n" diagnose --console "$out/console-attempt-$attempt.txt" --package "$pkg" --image "$image" --repair \
          >"$out/diagnose-repair-attempt-$attempt.txt" 2>&1 || true
        sed -n '1,80p' "$out/diagnose-repair-attempt-$attempt.txt" | cut -c1-260
        repaired=$(repaired_count "$out/diagnose-repair-attempt-$attempt.txt")
      else
        echo "VERIFY no package folder matches VERIFY_PACKAGE=$pkg_glob; no repair"
      fi
    fi
  else
    echo "VERIFY the console is empty: diagnose has nothing to read"
  fi

  # bring up again when something was repaired, or when ops compose up itself failed
  # (docs/limits.md: ip timeout, the dns instance can be late)
  if [ "$repaired" -gt 0 ] || [ "$up_ok" = failed ]; then
    echo "VERIFY again: repaired=$repaired up=$up_ok"
    continue
  fi
  echo "VERIFY nothing repaired and ops did not fail: another attempt would change nothing"
  break
done

if [ "$result" = ok ]; then
  exit 0
fi
exit 1
