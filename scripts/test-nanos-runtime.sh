#!/usr/bin/env bash
# Tests of scripts/nanos-runtime.sh with a stub curl and a stub ops: no network, no ops.
set -euo pipefail

script=${NANOS_RUNTIME_SH:-$(cd "$(dirname "$0")" && pwd)/nanos-runtime.sh}
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
stub=$root/stub
mkdir -p "$stub" "$root/bin" "$root/home" "$root/tmp"
failed=0

check() { # name, command
  if eval "$2"; then
    echo "ok: $1"
  else
    echo "FAILED: $1"
    failed=1
  fi
}

cat >"$root/bin/curl" <<'STUB'
#!/usr/bin/env bash
out="" url="" head=""
while [ $# -gt 0 ]; do
  case "$1" in
  -o) out=$2; shift ;;
  -D) head=$2; shift ;;
  -H | --retry) shift ;;
  http*) url=$1 ;;
  esac
  shift
done
echo "$url" >>"$STUB/log"
case "$url" in
*/actions/artifacts\?name=*) if [ -f "$STUB/api-down" ]; then exit 22; fi; n=${url#*name=}; n=${n%%&*}; cat "$STUB/list-$n.json" 2>/dev/null || echo '{"artifacts":[]}'; exit 0 ;;
*/zip) id=${url%/zip}; cp "$STUB/${id##*/}.zip" "$out"; exit ;;
esac
if [ -f "$STUB/down" ]; then exit 22; fi
case "$url" in
*/latest.txt) file=latest ;;
*/nanos-release-linux-*) file=release.tar.gz ;;
*/common.tar.gz) file=common.tar.gz ;;
*nightly*) file=nightly.tar.gz ;;
*/manifest.json) file=manifest.json ;;
*) exit 22 ;;
esac
if [ -n "$head" ]; then echo "HTTP/2 200" >"$head"; fi
if [ -n "$out" ]; then cp "$STUB/$file" "$out"; else cat "$STUB/$file"; fi
STUB
cat >"$root/bin/ops" <<'STUB'
#!/usr/bin/env bash
echo "ops $*" >>"$STUB/log"
d=$OPS_HOME/.ops/packages/amd64/eyberg/ops-dns_0.0.1
mkdir -p "$d" && echo '{}' >"$d/package.manifest"
STUB
chmod +x "$root/bin/curl" "$root/bin/ops"

# what the servers answer
mkdir -p "$root/src/release" "$root/src/common" "$root/src/nightly"
echo k >"$root/src/release/kernel.img"
echo b >"$root/src/release/boot.img"
echo l >"$root/src/common/libnss_dns.so.2"
echo n >"$root/src/nightly/kernel.img"
tar -czf "$stub/release.tar.gz" -C "$root/src/release" .
tar -czf "$stub/common.tar.gz" -C "$root/src/common" .
tar -czf "$stub/nightly.tar.gz" -C "$root/src/nightly" .
cp "$stub/nightly.tar.gz" "$root/good-nightly"
echo 0.1.0 >"$stub/latest"
echo '{"Version":2,"Packages":[]}' >"$stub/manifest.json"
cp "$stub/manifest.json" "$root/good-manifest"

export STUB=$stub PATH=$root/bin:$PATH HOME=$root/home RUNNER_TEMP=$root/tmp GH_TOKEN=x GITHUB_REPOSITORY=o/r
export NANOS_RUNTIME_DIR=$root/copy NANOS_NIGHTLY_DIR=$root/nightly-out
mkdir -p "$NANOS_NIGHTLY_DIR"
unset XDG_CACHE_HOME OPS_HOME

run() { # command: sets status, writes out.log and gh.out
  : >"$stub/log"
  : >"$root/gh.out"
  status=0
  GITHUB_OUTPUT=$root/gh.out bash "$script" "$@" >"$root/out.log" 2>&1 || status=$?
}
# shellcheck disable=SC2317,SC2329 # called from the strings of check
upstream() { grep -cE 'googleapis|repo\.ops\.city|^ops ' "$stub/log" || true; }
publish() { # name, id, age in hours, head repository, zip content file
  local created
  created=$(date -u -d "-$3 hours" +%Y-%m-%dT%H:%M:%SZ)
  echo "{\"artifacts\":[{\"id\":$2,\"expired\":false,\"created_at\":\"$created\",\"workflow_run\":{\"repository_id\":1,\"head_repository_id\":$4}}]}" >"$stub/list-$1.json"
  cp "$5" "$stub/$2.zip"
}
zip_of() { # out, file
  rm -f "$1"
  (cd "$(dirname "$2")" && zip -q "$1" "$(basename "$2")")
}

run restore
check "miss: not fresh" "grep -qx fresh=false '$root/gh.out' && grep -q 'cache miss' '$root/out.log'"
run fetch
check "miss: fetch succeeds and packs the copy" "[ $status = 0 ] && [ -f '$root/copy.tar' ] && grep -qx fetched=true '$root/gh.out'"
check "miss: release, common, dns, nightly and hub list are fetched" "[ \"\$(upstream)\" = 6 ]"
cp "$root/copy.tar" "$root/nanos-runtime.tar"
zip_of "$root/full.zip" "$root/nanos-runtime.tar"

publish nanos-runtime-v2 7 1 1 "$root/full.zip"
run restore
check "fresh: a young copy of this repository is fresh" "grep -qx fresh=true '$root/gh.out' && [ \"\$(upstream)\" = 0 ]"
run install
check "fresh: install puts kernel, list and nightly in place" "[ $status = 0 ] && [ -f '$root/home/.ops/0.1.0/kernel.img' ] && ls '$root/home/.cache/dock2nano/'hub-manifest-v2-*.json >/dev/null && [ -f '$root/nightly-out/nanos-nightly.tar.gz' ]"

publish nanos-runtime-v2 7 48 1 "$root/full.zip"
run restore
check "stale: an old copy is not fresh" "grep -qx fresh=false '$root/gh.out' && grep -q 'cache hit' '$root/out.log'"
run fetch
check "stale: only latest.txt, nightly and hub list are read" "[ \"\$(upstream)\" = 3 ]"

echo 0.2.0 >"$stub/latest"
run restore
run fetch
check "new release: the release and the common files are fetched again" "grep -q nanos-release-linux-0.2.0 '$stub/log' && grep -q common.tar.gz '$stub/log'"
echo 0.1.0 >"$stub/latest"

touch "$stub/down"
run restore
run fetch
check "servers down: the old copy is used with a warning" "[ $status = 0 ] && grep -q '::warning::' '$root/out.log' && grep -qx fetched=false '$root/gh.out' && [ -f '$root/copy/nightly.tar.gz' ]"
rm "$stub/down"

echo "<html>" >"$stub/nightly.tar.gz"
run restore
run fetch
check "bad nightly: the old copy is kept" "grep -qx fetched=false '$root/gh.out' && tar -tzf '$root/copy/nightly.tar.gz' >/dev/null"
rm -f "$stub/list-nanos-runtime-v2.json"
run restore
run fetch
check "bad nightly with no copy: fetch fails and packs nothing" "[ $status != 0 ] && [ ! -f '$root/copy.tar' ]"
cp "$root/good-nightly" "$stub/nightly.tar.gz"

echo '{"Version":1}' >"$stub/manifest.json"
run restore
run fetch
check "bad hub list: fetch fails and packs nothing" "[ $status != 0 ] && [ ! -f '$root/copy.tar' ]"
cp "$root/good-manifest" "$stub/manifest.json"

echo "not a zip" >"$root/broken.zip"
publish nanos-runtime-v2 8 1 1 "$root/broken.zip"
run restore
check "corrupt zip: a miss" "[ $status = 0 ] && grep -qx fresh=false '$root/gh.out' && [ ! -e '$root/copy/.ops' ]"

publish nanos-runtime-v2 9 1 2 "$root/full.zip"
run restore
check "artifact of a fork: not downloaded" "grep -qx fresh=false '$root/gh.out' && ! grep -q '/9/zip' '$stub/log'"

mkdir -p "$root/partial" && tar -xf "$root/nanos-runtime.tar" -C "$root/partial"
rm "$root/partial/nightly.tar.gz"
rm "$root/nanos-runtime.tar"
tar -cf "$root/nanos-runtime.tar" -C "$root/partial" .ops nightly-headers.txt hub-manifest.json
zip_of "$root/partial.zip" "$root/nanos-runtime.tar"
publish nanos-runtime-v2 10 1 1 "$root/partial.zip"
run restore
check "incomplete copy: a miss" "grep -qx fresh=false '$root/gh.out' && grep -q 'incomplete' '$root/out.log' && [ ! -e '$root/copy/.ops' ]"

a=$(printf a | sha256sum | cut -c1-64).tar.gz
b=$(printf b | sha256sum | cut -c1-64).tar.gz
c=$(printf c | sha256sum | cut -c1-64).tar.gz

fresh_home() {
  HOME=$(mktemp -d "$root/home.XXXXXX")
  export HOME
  kept=$HOME/.cache/dock2nano/tarballs
}
set_of() { # NAME CONTENT pairs; sets zipped
  local d
  d=$(mktemp -d "$root/set.XXXXXX")
  while [ $# -gt 0 ]; do
    printf '%s' "$2" >"$d/$1"
    shift 2
  done
  zipped=$d.zip
  (cd "$d" && zip -q "$zipped" ./*)
}
add() { # name, content
  mkdir -p "$kept"
  printf '%s' "$2" >"$kept/$1"
}
# shellcheck disable=SC2317,SC2329 # called from the strings of check
in_dir() { # dir_new or dir_all: the names in that folder
  local d
  d=$(sed -n "s/^$1=//p" "$root/gh.out")
  if [ -n "$d" ]; then ls "$d"; fi
}
# shellcheck disable=SC2317,SC2329
said() { grep -qx "$1" "$root/gh.out"; }

fresh_home
set_of "$a" a hub-package-123.tar.gz x
publish hub-tarballs-v1 11 100 1 "$zipped"
run tarballs-restore
check "tarballs: restored by digest name only, whatever their age" "[ -f '$kept/$a' ] && [ ! -e '$kept/hub-package-123.tar.gz' ]"
run tarballs-new
check "tarballs: nothing new right after the restore" "said new=false && said publish=false"
add "$b" b
add hub-package-9.tar.gz y
run tarballs-new
check "tarballs: only the downloaded one is new" "said new=true && [ \"\$(in_dir dir_new)\" = '$b' ]"
check "tarballs: the set to publish holds digest names only" "said publish=true && [ \"\$(in_dir dir_all | wc -l)\" = 2 ] && ! in_dir dir_all | grep -q hub-package"

echo "not a zip" >"$root/broken.zip"
fresh_home
publish hub-tarballs-v1 12 1 1 "$root/broken.zip"
run tarballs-restore
add "$b" b
run tarballs-new
check "tarballs: a broken shared set is not replaced" "said new=true && said publish=false"

fresh_home
touch "$stub/api-down"
run tarballs-restore
mv "$stub/api-down" "$stub/api-was-down"
add "$b" b
run tarballs-new
check "tarballs: a list that cannot be read does not replace the set" "said new=true && said publish=false"

fresh_home
echo '{"artifacts":[]}' >"$stub/list-hub-tarballs-v1.json"
run tarballs-restore
add "$b" b
run tarballs-new
check "tarballs: with no artifact yet the set is published" "said publish=true"

fresh_home
set_of "$a" a "$b" corrupt
publish hub-tarballs-v1 13 1 1 "$zipped"
run tarballs-restore
check "tarballs: one with another sha256 is left out at the restore" "[ -f '$kept/$a' ] && [ ! -e '$kept/$b' ]"
run tarballs-new
check "tarballs: and the set is published without it" "said publish=true && [ \"\$(in_dir dir_all)\" = '$a' ]"
add "$b" b
run tarballs-new
check "tarballs: the one downloaded again is new" "[ \"\$(in_dir dir_new)\" = '$b' ]"

fresh_home
set_of "$a" a "$b" b
publish hub-tarballs-v1 14 1 1 "$zipped"
run tarballs-restore
echo "{\"Version\":2,\"Packages\":[{\"sha256\":\"${a%.tar.gz}\"}]}" >"$root/list.json"
run install-hub "$root/list.json"
run tarballs-new
check "tarballs: a digest that the hub list no longer names is left out" "said publish=true && [ \"\$(in_dir dir_all)\" = '$a' ] && grep -q 'takes 1 bytes' '$root/out.log'"

fresh_home
set_of "$a" a "$c" c
publish hub-tarballs-v1 15 1 1 "$zipped"
run tarballs-restore
touch -d '2 days ago' "$kept/$a" || true
export HUB_TARBALLS_MAX_BYTES=1
run tarballs-new
unset HUB_TARBALLS_MAX_BYTES
check "tarballs: above the cap the oldest is left out" "[ \"\$(in_dir dir_all)\" = '$c' ] && grep -q '::warning::' '$root/out.log'"

exit $failed
