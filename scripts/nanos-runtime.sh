#!/usr/bin/env bash
# nanos-runtime.sh: what "ops" needs to boot an image, kept between the jobs of a CI instead of being
# downloaded from the servers of nanos and ops by every job. It replaces "ops update", which downloads the
# whole ops binary (about 243 MB) before it compares versions, even when ops was built from source.
#
# A copy is fetched again when the newest one is older than 24 hours. Jobs that start together and find no
# fresh copy each fetch it. ops itself still reads the file latest.txt (7 bytes) of the nanos releases at
# every invocation, which nothing here can avoid.
#
# usage: nanos-runtime.sh COMMAND
#
#   restore  take the newest copy that a run of this repository uploaded as an artifact (GitHub Actions
#            only; needs GH_TOKEN with actions: read). Writes fresh=true to GITHUB_OUTPUT when the copy is
#            complete and younger than 24 hours, so that nothing has to be fetched.
#   fetch    complete the copy: the nightly kernel and the list of the hub are read again; the release
#            kernel, the common files and the dns package only when the copy does not have them (the common
#            files also when the release changed). When that fails and a complete older copy is there, the
#            older copy is used, with a warning. Writes fetched=true or false to GITHUB_OUTPUT.
#   install  put the copy into OPS_HOME (default HOME) and the list of the hub where dock2nano keeps it;
#            the nightly archive goes to NANOS_NIGHTLY_DIR (default /tmp) as nanos-nightly.tar.gz
#   install-hub FILE  put only FILE, a list of the hub, where dock2nano keeps it
#   tarballs-restore  put the package tarballs of the hub that earlier jobs uploaded where dock2nano keeps
#            them; one whose sha256 is not its name is left out
#   tarballs-new      link the tarballs that were not there after tarballs-restore (dir_new, new=true) and the
#            set to publish (dir_all, publish=true). The set leaves out the digests that the list of the hub
#            no longer names and, above HUB_TARBALLS_MAX_BYTES (default 3 GiB), the oldest. publish=false
#            when the shared set could not be read, so that a smaller one does not replace it.
#   pins     print OPS_SHA, DNS_PACKAGE and NANOS_URL; ops-sha and dns-package print one value
#   has-dns  succeed when OPS_HOME holds the dns package
#
# NANOS_RUNTIME_DIR is the folder of the copy (default RUNNER_TEMP/nanos-runtime); the packed copy is
# NANOS_RUNTIME_DIR.tar.
set -euo pipefail

tmp=${RUNNER_TEMP:-/tmp}
dir=${NANOS_RUNTIME_DIR:-$tmp/nanos-runtime}
name=nanos-runtime-v2
tarballs_name=hub-tarballs-v1
release_url=https://storage.googleapis.com/nanos/release
nightly_url=$release_url/nightly/nanos-nightly-linux.tar.gz
common_url=https://storage.googleapis.com/nanos/common/common.tar.gz
hub_url=https://repo.ops.city
dns_package=eyberg/ops-dns:0.0.1
dns_dir=.ops/packages/amd64/${dns_package%:*}_${dns_package#*:}
ops_sha=2177c549df3fab2662d6386042c74bec859275bd
cache=${XDG_CACHE_HOME:-$HOME/.cache}/dock2nano

output() {
  if [ -n "${GITHUB_OUTPUT:-}" ]; then echo "$1" >>"$GITHUB_OUTPUT"; fi
}

get() { # url, file
  curl --retry 3 -fsSL "$1" -o "$2"
  echo "nanos-runtime: downloaded $1 ($(stat -c %s "$2") bytes)"
}

artifacts_api() {
  echo "${GITHUB_API_URL:-https://api.github.com}/repos/$GITHUB_REPOSITORY/actions/artifacts"
}

# prints "ID CREATED" of the newest artifact with this name. Only artifacts of runs of this repository: a
# pull request of a fork can upload one with the same name.
newest_artifact() { # name
  curl --retry 3 -fsSL -H "Authorization: Bearer $GH_TOKEN" "$(artifacts_api)?name=$1&per_page=100" |
    jq -r '[.artifacts[] | select((.expired | not) and .workflow_run.head_repository_id == .workflow_run.repository_id)]
      | sort_by(.created_at) | last // empty | "\(.id) \(.created_at)"'
}

download_artifact() { # id, file
  curl --retry 3 -fsSL -H "Authorization: Bearer $GH_TOKEN" "$(artifacts_api)/$1/zip" -o "$2"
}

# the copy holds all that install and the workflows read
copy_complete() {
  local v f
  [ -f "$dir/.ops/latest.txt" ] || return 1
  v=$(cat "$dir/.ops/latest.txt")
  for f in ".ops/$v/kernel.img" ".ops/$v/boot.img" .ops/common/libnss_dns.so.2 "$dns_dir/package.manifest" \
    nightly.tar.gz nightly-headers.txt hub-manifest.json; do
    [ -f "$dir/$f" ] || return 1
  done
}

empty_copy() {
  rm -rf "$dir" "$dir.tar"
  mkdir -p "$dir"
}

restore() {
  empty_copy
  local found="" id created age fresh=false
  found=$(newest_artifact "$name") || echo "nanos-runtime: the list of artifacts could not be read"
  if [ -n "$found" ]; then
    read -r id created <<<"$found"
    if download_artifact "$id" "$dir.zip" && unzip -p "$dir.zip" nanos-runtime.tar >"$dir.tar" &&
      tar -xf "$dir.tar" -C "$dir" && copy_complete; then
      age=$(($(date -u +%s) - $(date -u -d "$created" +%s)))
      if [ "$age" -lt 86400 ]; then fresh=true; fi
      echo "nanos-runtime: cache hit, artifact $id of $created (age ${age}s, fresh=$fresh)"
    else
      echo "nanos-runtime: cache miss, artifact $id is broken or incomplete"
      empty_copy
    fi
    rm -f "$dir.zip"
  else
    echo "nanos-runtime: cache miss"
  fi
  output "fresh=$fresh"
}

fetch_release() {
  local v
  v=$(curl --retry 3 -fsSL "$release_url/latest.txt")
  [[ "$v" =~ ^[0-9]+(\.[0-9]+)+$ ]] || { echo "nanos-runtime: unexpected release version: $v" >&2; exit 1; }
  if [ -f "$dir/.ops/$v/kernel.img" ]; then
    echo "nanos-runtime: release $v is already there"
  else
    # a new release: the common files are read again with it
    rm -rf "$dir/.ops/common" "$dir/.ops/common.tar.gz"
    find "$dir/.ops" -maxdepth 1 -type d -name '[0-9]*' -exec rm -rf {} +
    mkdir -p "$dir/.ops/$v"
    get "$release_url/$v/nanos-release-linux-$v.tar.gz" "$dir/release.tar.gz"
    tar -xzf "$dir/release.tar.gz" -C "$dir/.ops/$v"
    rm "$dir/release.tar.gz"
    if [ ! -f "$dir/.ops/$v/kernel.img" ]; then mv "$dir/.ops/$v/stage3.img" "$dir/.ops/$v/kernel.img"; fi
  fi
  printf '%s' "$v" >"$dir/.ops/latest.txt"
}

fetch_dns() {
  if [ -f "$dir/$dns_dir/package.manifest" ]; then
    echo "nanos-runtime: $dns_package is already there"
    return
  fi
  local ops
  if ! ops=$(command -v ops); then
    local src
    src=$(mktemp -d)
    git -C "$src" init -q
    git -C "$src" fetch -q --depth=1 https://github.com/nanovms/ops.git "$ops_sha"
    git -C "$src" checkout -q FETCH_HEAD
    ops=$src/ops-bin
    (cd "$src" && GOTOOLCHAIN=auto go build -o "$ops" .)
  fi
  OPS_HOME=$dir "$ops" pkg get "$dns_package" >/dev/null
  test -f "$dir/$dns_dir/package.manifest"
  echo "nanos-runtime: downloaded $dns_package"
}

fetch_all() {
  mkdir -p "$dir/.ops"
  fetch_release
  if [ -f "$dir/.ops/common/libnss_dns.so.2" ]; then
    echo "nanos-runtime: the common files are already there"
  else
    mkdir -p "$dir/.ops/common"
    get "$common_url" "$dir/.ops/common.tar.gz"
    tar -xzf "$dir/.ops/common.tar.gz" -C "$dir/.ops/common"
  fi
  fetch_dns
  curl --retry 3 -fsSL -D "$dir/nightly-headers.txt" "$nightly_url" -o "$dir/nightly.tar.gz"
  echo "nanos-runtime: downloaded the nightly kernel ($(stat -c %s "$dir/nightly.tar.gz") bytes)"
  # an error page or a cut download must not become the copy of all the jobs
  tar -tzf "$dir/nightly.tar.gz" >/dev/null
  get "$hub_url/v2/manifest.json" "$dir/hub-manifest.json"
  jq -e '.Version == 2' "$dir/hub-manifest.json" >/dev/null
  copy_complete
  tar -cf "$dir.tar" -C "$dir" .ops nightly.tar.gz nightly-headers.txt hub-manifest.json
}

fetch() {
  local old=false status
  mkdir -p "$dir"
  rm -rf "$dir.old"
  if copy_complete; then
    cp -a "$dir" "$dir.old"
    old=true
  fi
  # not in a condition, so that set -e holds inside
  set +e
  (
    set -e
    fetch_all
  )
  status=$?
  set -e
  if [ "$status" -ne 0 ]; then
    if [ "$old" != true ]; then exit "$status"; fi
    rm -rf "$dir" "$dir.tar"
    mv "$dir.old" "$dir"
    echo "::warning::nanos-runtime: the copy could not be refreshed, the older one is used"
    output fetched=false
    return
  fi
  rm -rf "$dir.old"
  output fetched=true
}

# the name that internal/hub gives the copy of the list
hub_list() {
  echo "$cache/hub-manifest-v2-$(printf '%s' "$hub_url" | sha256sum | cut -c1-8).json"
}

install_hub() { # file
  mkdir -p "$cache"
  # the date is now, so it is not read again
  cp "$1" "$(hub_list)"
}

install_copy() {
  local home=${OPS_HOME:-$HOME}
  copy_complete || { echo "nanos-runtime: the copy in $dir is not complete" >&2; exit 1; }
  mkdir -p "$home/.ops"
  cp -a "$dir/.ops/." "$home/.ops/"
  install_hub "$dir/hub-manifest.json"
  local out=${NANOS_NIGHTLY_DIR:-/tmp}
  cp "$dir/nightly.tar.gz" "$out/nanos-nightly.tar.gz"
  cp "$dir/nightly-headers.txt" "$out/nanos-nightly-headers.txt"
  echo "nanos-runtime: installed release $(cat "$home/.ops/latest.txt") into $home/.ops"
}

# the names that internal/hub gives the kept tarballs
is_tarball() { [[ "$1" =~ ^[0-9a-f]{64}\.tar\.gz$ ]]; }

has_digest() { # file named DIGEST.tar.gz
  local name=${1##*/}
  [ "$(sha256sum "$1" | cut -d' ' -f1)" = "${name%.tar.gz}" ]
}

tarballs_restore() {
  local kept=$cache/tarballs found="" id="" f n=0 dropped=0 state=none unpacked
  mkdir -p "$kept"
  if ! found=$(newest_artifact "$tarballs_name"); then
    echo "nanos-runtime: the list of artifacts could not be read"
    state=unreadable
    found=""
  fi
  if [ -n "$found" ]; then
    read -r id _ <<<"$found"
    unpacked=$(mktemp -d "$tmp/hub-tarballs.XXXXXX")
    if download_artifact "$id" "$unpacked.zip" && unzip -q -j "$unpacked.zip" -d "$unpacked"; then
      state="read"
      for f in "$unpacked"/*; do
        if [ -f "$f" ] && is_tarball "${f##*/}"; then
          if has_digest "$f"; then
            mv "$f" "$kept/"
            n=$((n + 1))
          else
            echo "nanos-runtime: left out ${f##*/}, its sha256 is another"
            dropped=$((dropped + 1))
          fi
        fi
      done
    else
      echo "nanos-runtime: artifact $id could not be used"
      state=unreadable
    fi
    rm -rf "$unpacked" "$unpacked.zip"
  fi
  (cd "$kept" && find . -maxdepth 1 -type f -printf '%f\n') >"$tmp/hub-tarballs.restored"
  echo "$state $dropped" >"$tmp/hub-tarballs.state"
  echo "nanos-runtime: $n hub tarballs restored${id:+ from artifact $id}"
  output "dir=$kept"
}

# links into a folder the tarballs of the shared set; sets in_set and left_out
build_set() { # folder
  local kept=$cache/tarballs max=${HUB_TARBALLS_MAX_BYTES:-3221225472} list digests="" f size total=0
  in_set=0
  left_out=0
  list=$(hub_list)
  if [ -f "$list" ]; then
    digests=$(jq -r '.Packages[].sha256 // empty | ascii_downcase' "$list") || digests=""
  fi
  # newest first, so that above the cap the oldest are left out
  while read -r _ f; do
    is_tarball "$f" || continue
    if [ -n "$digests" ] && ! grep -qxF "${f%.tar.gz}" <<<"$digests"; then
      echo "nanos-runtime: left out $f, the list of the hub no longer names it"
      left_out=$((left_out + 1))
      continue
    fi
    size=$(stat -c %s "$kept/$f")
    if [ $((total + size)) -gt "$max" ]; then
      echo "::warning::nanos-runtime: the hub tarballs are above $max bytes, left out $f"
      left_out=$((left_out + 1))
      continue
    fi
    ln "$kept/$f" "$1/" 2>/dev/null || cp "$kept/$f" "$1/"
    total=$((total + size))
    in_set=$((in_set + 1))
  done < <(cd "$kept" && find . -maxdepth 1 -type f -printf '%T@ %f\n' | sort -rn)
  echo "nanos-runtime: the set of hub tarballs takes $total bytes (cap $max)"
}

tarballs_new() {
  local kept=$cache/tarballs new all f n=0 state=unreadable dropped=0 publish=false
  new=$(mktemp -d "$tmp/hub-new.XXXXXX")
  all=$(mktemp -d "$tmp/hub-set.XXXXXX")
  mkdir -p "$kept"
  if [ -f "$tmp/hub-tarballs.state" ]; then read -r state dropped <"$tmp/hub-tarballs.state"; fi
  for f in "$kept"/*; do
    if [ -f "$f" ] && is_tarball "${f##*/}" && ! grep -qxF "${f##*/}" "$tmp/hub-tarballs.restored" 2>/dev/null; then
      ln "$f" "$new/" 2>/dev/null || cp "$f" "$new/"
      echo "nanos-runtime: new hub tarball ${f##*/} ($(stat -c %s "$f") bytes)"
      n=$((n + 1))
    fi
  done
  echo "nanos-runtime: $n new hub tarballs"
  if [ "$n" -gt 0 ]; then output new=true; else output new=false; fi
  # only files named by a digest go in the set
  build_set "$all"
  if [ "$state" = unreadable ]; then
    echo "nanos-runtime: the shared set was not read, it is not replaced"
  elif [ "$in_set" -gt 0 ] && [ $((n + dropped + left_out)) -gt 0 ]; then
    publish=true
  fi
  output "publish=$publish"
  output "dir_new=$new"
  output "dir_all=$all"
}

case "${1:-}" in
restore) restore ;;
fetch) fetch ;;
install) install_copy ;;
install-hub) install_hub "${2:?list of the hub}" ;;
tarballs-restore) tarballs_restore ;;
tarballs-new) tarballs_new ;;
pins) printf 'OPS_SHA=%s\nDNS_PACKAGE=%s\nNANOS_URL=%s\n' "$ops_sha" "$dns_package" "$nightly_url" ;;
ops-sha) echo "$ops_sha" ;;
dns-package) echo "$dns_package" ;;
has-dns) test -f "${OPS_HOME:-$HOME}/$dns_dir/package.manifest" ;;
*)
  echo "usage: $0 restore|fetch|install|install-hub|tarballs-restore|tarballs-new|pins|ops-sha|dns-package|has-dns" >&2
  exit 2
  ;;
esac
