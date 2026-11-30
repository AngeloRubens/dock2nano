#!/usr/bin/env bash
# micronaut-run.sh: one run (convert, up, probes) of the Micronaut project on the image that
# the docker build step of the workflow made. Used by .github/workflows/corpus-micronaut.yml.
# usage: scripts/micronaut-run.sh SLUG REP
# environment: W (project dir), DF (Dockerfile name), D2N, OPS_HOME, TOOL, TOOLSHA, B (dir of the
# docker build results: build.state, build.tries, build.secs, docker-build.log), OUT (dir of the runs).
# It prints ONE line "MICRONAUT ..." and writes it to $OUT/$SLUG/micronaut-line.txt. It never exits non-zero
# because of the app: a failure is a result.
set -uo pipefail
SLUG=$1; REP=$2
R=$OUT/$SLUG
mkdir -p "$R"
cp "$B"/* "$R"/ 2>/dev/null || true
st() { cat "$R/$1" 2>/dev/null || echo "$2"; }

echo "== run $SLUG (tool $TOOL $TOOLSHA, $DF, rep $REP)"
# the image as docker runs it (the control: does the app answer under docker, with the user of the image)
if [ "$(st build.state notrun)" = ok ]; then
  img=$(cat "$B/image.txt" 2>/dev/null)
  cid=$(docker run -d -p 18080:8080 "$img" 2>&1 | tail -1)
  sleep 20
  dc=$(curl -s -m 5 -o /dev/null -w '%{http_code}' http://127.0.0.1:18080/hello || true)
  dr=$(curl -s -m 5 -o /dev/null -w '%{http_code}' http://127.0.0.1:18080/ || true)
  echo "docker run control: /hello=$dc /=$dr" | tee "$R/docker-control.txt"
  docker logs "$cid" > "$R/docker-control.log" 2>&1 || true
  tail -15 "$R/docker-control.log" | cut -c1-250
  docker rm -f "$cid" >/dev/null 2>&1 || true
fi
echo failed > "$R/convert.state"
rc=0
"$D2N" convert --dockerfile "$W/$DF" --context "$W" --name "$SLUG" -o "$R/compose" \
  --ops-home "$OPS_HOME" --pull --seconds 90 > "$R/report.txt" 2> "$R/convert.stderr" || rc=$?
echo "convert exit $rc"
echo "--- stderr (first 60 lines)"; head -60 "$R/convert.stderr" | cut -c1-300
echo "--- stdout (first 80 lines)"; head -80 "$R/report.txt" | cut -c1-300
if [ "$rc" = 0 ] && [ -f "$R/compose/compose.yaml" ]; then
  echo ok > "$R/convert.state"; cat "$R/compose/compose.yaml"
else
  echo "--- convert failed: first 30 lines of the error and the hint"
  head -30 "$R/convert.stderr" | cut -c1-300
fi

if [ "$(st convert.state failed)" = ok ]; then
  INST=$(sed -n 's/^ *- pkg: *//p' "$R/compose/compose.yaml" | head -1)
  [ -n "$INST" ] || INST=$SLUG
  echo "$INST" > "$R/instance.txt"; echo "instance $INST"
  # what the package holds (the manifest, the loaders and libcs, the size), kept in the artifact
  for pd in "$OPS_HOME"/.ops/local_packages/*/*"$SLUG"*; do
    [ -d "$pd" ] || continue
    cp "$pd/package.manifest" "$R/package.manifest" 2>/dev/null || true
    ( cd "$pd" && find . -maxdepth 6 \( -name 'ld-*' -o -name 'libc.*' -o -name 'libc-*' -o -name 'libjvm.so' -o -name 'java' -o -name 'application.jar' -o -name 'passwd' -o -name 'group' \) -printf '%p %s\n' 2>/dev/null; du -sh . ) > "$R/package-files.txt" 2>&1 || true
    head -c 3000 "$R/package.manifest" > "$R/package.manifest.head" 2>/dev/null || true
    echo "package $pd: $(wc -l < "$R/package-files.txt") lines in package-files.txt"
  done
  echo "pkg and name in compose.yaml: $(sed -n 's/^ *\(- \)\?\(pkg\|name\): *//p' "$R/compose/compose.yaml" | tr '\n' ' ')"
  VERIFY_OUT="$R/verify-out" VERIFY_INSTANCE="$INST" \
    ./scripts/verify.sh "$R/compose" "http://@ip@:8080/hello" 1 150 2>&1 | tee "$R/verify.log"
fi

INST=$(cat "$R/instance.txt" 2>/dev/null || echo "$SLUG")
sudo env OPS_HOME="$OPS_HOME" ops instance list > "$R/instances-final.txt" 2>&1 || true
cut -c1-200 "$R/instances-final.txt"
for n in $(sed -n 's/^ *- pkg: *//p' "$R/compose/compose.yaml" 2>/dev/null) dns; do
  sudo env OPS_HOME="$OPS_HOME" ops instance logs "$n" > "$R/console-$n.txt" 2>&1 || true
done
cp "$R/console-$INST.txt" "$R/console-final.txt" 2>/dev/null || : > "$R/console-final.txt"
echo "console of $INST: $(wc -l < "$R/console-final.txt") lines, last 30:"; tail -30 "$R/console-final.txt" | cut -c1-250
ip=$(grep -a -o 'assigned 192\.168\.33\.[0-9]*' "$R/console-final.txt" | tail -1 | awk '{print $2}')
echo "$ip" > "$R/ip.txt"
echo "address: ${ip:-none}"
: > "$R/extra-probes.txt"
if [ -n "$ip" ]; then
  for p in / /hello; do
    codes=""; f="$R/body-$(echo "$p" | tr '/' '_').txt"
    for i in 1 2 3; do
      c=$(curl -s -m 5 -o "$R/body.tmp" -w '%{http_code}' "http://$ip:8080$p" || true)
      codes="$codes $c"
      if [ "$c" != 000 ]; then cp "$R/body.tmp" "$f" 2>/dev/null || true; fi
      case "$c" in 2*|3*) break;; esac
      sleep 3
    done
    echo "probe $p codes:$codes" | tee -a "$R/extra-probes.txt"
    head -c 300 "$f" 2>/dev/null || true; echo
  done
  if timeout 5 bash -c "exec 3<>/dev/tcp/$ip/8080" 2>/dev/null; then echo "tcp 8080 open" | tee -a "$R/extra-probes.txt"; else echo "tcp 8080 closed" | tee -a "$R/extra-probes.txt"; fi
fi
if [ -s "$R/console-final.txt" ]; then "$D2N" diagnose --console "$R/console-final.txt" > "$R/diagnose-final.txt" 2>&1 || true; fi

# the line
b=$(st build.state notrun)
c=$(st convert.state failed)
[ -f "$R/convert.stderr" ] || : > "$R/convert.stderr"
wl=$(grep -E '^[^ ]+: warning: ' "$R/convert.stderr" || true)
nwarn=$(printf '%s\n' "$wl" | grep -c . || true)
up=failed
if [ ! -f "$R/verify.log" ]; then up=not-run; elif [ -n "$ip" ]; then up=ok; fi
code() { grep -a "^probe $1 " "$R/extra-probes.txt" 2>/dev/null | sed 's/.*codes://' | awk '{for(i=NF;i>0;i--) if($i!="000"){print $i; exit}}'; }
r=$(code /); a=$(code /hello)
tcp=none; grep -q 'tcp 8080 open' "$R/extra-probes.txt" 2>/dev/null && tcp=open; grep -q 'tcp 8080 closed' "$R/extra-probes.txt" 2>/dev/null && tcp=closed
v=$(grep -a '^VERIFY result=' "$R/verify.log" 2>/dev/null | tail -1 | sed 's/ probe=[^ ]* / /' || true); [ -n "$v" ] || v="VERIFY not-run"
flake=none
if grep -a -q 'ip timeout' "$R"/verify-out/up-attempt-*.log "$R/verify.log" 2>/dev/null; then flake=iptimeout; fi
if grep -a -q 'panic:\|goroutine [0-9]' "$R"/verify-out/up-attempt-*.log 2>/dev/null; then flake=panic; fi
line="MICRONAUT tool=$TOOL($TOOLSHA) df=$DF rep=$REP build=$b(tries=$(st build.tries 0),secs=$(st build.secs 0)) convert=$c warnings=$nwarn up=$up hello=${a:-none} root=${r:-none} tcp=$tcp flake=$flake verify=[$v] run=$GITHUB_RUN_ID"
echo "$line"
echo "$line" > "$R/micronaut-line.txt"
mkdir -p /tmp/line && echo "$line" > "/tmp/line/$SLUG.txt"
printf '%s\n' "$wl" | cut -c1-600 > "$R/warnings.txt"

# down: the next run starts clean
( cd "$R/compose" 2>/dev/null && sudo env OPS_HOME="$OPS_HOME" ops compose down 2>&1 | tail -3 ) || true
sudo env OPS_HOME="$OPS_HOME" ops instance list 2>&1 | head -5 || true
exit 0
