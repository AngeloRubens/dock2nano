#!/usr/bin/env bash
# nanos-runtime.sh: what "ops" needs to boot an image, downloaded from the servers of nanos and ops at
# most once a day, instead of once per job. It replaces "ops update", which downloads the whole ops binary
# (about 243 MB) before it compares versions, even when ops was built from source.
#
# usage: nanos-runtime.sh restore|fetch|install
#
#   restore  take the newest copy that a run of this repository uploaded as an artifact (GitHub Actions
#            only; needs GH_TOKEN with actions: read). Prints fresh=true in GITHUB_OUTPUT when the copy is
#            younger than 24 hours, so that nothing has to be fetched.
#   fetch    complete the copy: the nightly kernel and the list of the hub are read again; the release
#            kernel, the common files and the dns package only when the copy does not have them.
#   install  put the copy into OPS_HOME (default HOME) and the list of the hub where dock2nano keeps it;
#            the nightly archive goes to /tmp/nanos-nightly.tar.gz
#
# NANOS_RUNTIME_DIR is the folder of the copy (default RUNNER_TEMP/nanos-runtime); the packed copy is
# NANOS_RUNTIME_DIR.tar.
set -euo pipefail

dir=${NANOS_RUNTIME_DIR:-${RUNNER_TEMP:-/tmp}/nanos-runtime}
name=nanos-runtime-v1
release_url=https://storage.googleapis.com/nanos/release
common_url=https://storage.googleapis.com/nanos/common/common.tar.gz
hub_url=https://repo.ops.city
dns_package=eyberg/ops-dns:0.0.1
dns_dir=.ops/packages/amd64/eyberg/ops-dns_0.0.1
ops_sha=2177c549df3fab2662d6386042c74bec859275bd

get() { # url, file
  curl --retry 3 -fsSL "$1" -o "$2"
  echo "nanos-runtime: downloaded $1 ($(stat -c %s "$2") bytes)"
}

restore() {
  rm -rf "$dir" "$dir.tar"
  mkdir -p "$dir"
  local api=${GITHUB_API_URL:-https://api.github.com}/repos/$GITHUB_REPOSITORY/actions/artifacts
  local found="" id created age fresh=false
  # only artifacts of runs of this repository: a pull request of a fork can upload one with this name
  found=$(curl --retry 3 -fsSL -H "Authorization: Bearer $GH_TOKEN" "$api?name=$name&per_page=100" |
    jq -r '[.artifacts[] | select((.expired | not) and .workflow_run.head_repository_id == .workflow_run.repository_id)]
      | sort_by(.created_at) | last // empty | "\(.id) \(.created_at)"') || echo "nanos-runtime: the list of artifacts could not be read"
  if [ -n "$found" ]; then
    read -r id created <<<"$found"
    if curl --retry 3 -fsSL -H "Authorization: Bearer $GH_TOKEN" "$api/$id/zip" -o "$dir.zip" &&
      unzip -p "$dir.zip" nanos-runtime.tar >"$dir.tar" && tar -xf "$dir.tar" -C "$dir"; then
      age=$(($(date -u +%s) - $(date -u -d "$created" +%s)))
      if [ "$age" -lt 86400 ]; then fresh=true; fi
      echo "nanos-runtime: cache hit, artifact $id of $created (age ${age}s, fresh=$fresh)"
    else
      echo "nanos-runtime: artifact $id could not be used"
      rm -rf "$dir" "$dir.tar"
      mkdir -p "$dir"
    fi
    rm -f "$dir.zip"
  else
    echo "nanos-runtime: cache miss"
  fi
  if [ -n "${GITHUB_OUTPUT:-}" ]; then echo "fresh=$fresh" >>"$GITHUB_OUTPUT"; fi
}

fetch_release() {
  local v
  v=$(curl --retry 3 -fsSL "$release_url/latest.txt")
  [[ "$v" =~ ^[0-9]+(\.[0-9]+)+$ ]] || { echo "nanos-runtime: unexpected release version: $v" >&2; exit 1; }
  if [ -f "$dir/.ops/$v/kernel.img" ]; then
    echo "nanos-runtime: release $v is already there"
  else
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

fetch() {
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
  curl --retry 3 -fsSL -D "$dir/nightly-headers.txt" "$release_url/nightly/nanos-nightly-linux.tar.gz" -o "$dir/nightly.tar.gz"
  echo "nanos-runtime: downloaded the nightly kernel ($(stat -c %s "$dir/nightly.tar.gz") bytes)"
  get "$hub_url/v2/manifest.json" "$dir/hub-manifest.json"
  tar -cf "$dir.tar" -C "$dir" .ops nightly.tar.gz nightly-headers.txt hub-manifest.json
}

install_copy() {
  local home=${OPS_HOME:-$HOME} sum cache
  mkdir -p "$home/.ops"
  cp -a "$dir/.ops/." "$home/.ops/"
  # the name that internal/hub gives the copy of the list; the date is now, so it is not read again
  sum=$(printf '%s' "$hub_url" | sha256sum | cut -c1-8)
  cache=${XDG_CACHE_HOME:-$HOME/.cache}/dock2nano
  mkdir -p "$cache"
  cp "$dir/hub-manifest.json" "$cache/hub-manifest-v2-$sum.json"
  cp "$dir/nightly.tar.gz" /tmp/nanos-nightly.tar.gz
  cp "$dir/nightly-headers.txt" /tmp/nanos-nightly-headers.txt
  echo "nanos-runtime: installed release $(cat "$home/.ops/latest.txt") into $home/.ops"
}

case "${1:-}" in
restore) restore ;;
fetch) fetch ;;
install) install_copy ;;
*)
  echo "usage: $0 restore|fetch|install" >&2
  exit 2
  ;;
esac
