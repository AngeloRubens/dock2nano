#!/bin/bash
# case NAME TOOL DIR POP
one() {
  name=$1 tool=$2 dir=$3 pop=$4
  R=/tmp/out/$name; mkdir -p "$R"
  "$tool" convert --dockerfile "probe/$dir/Dockerfile" --context "probe/$dir" --name "$name" -o "$R/compose" --ops-home "$OPS_HOME" --pull --seconds 20 > "$R/report.txt" 2> "$R/convert.stderr" || { echo "PROBE $name convert failed"; tail -c 600 "$R/convert.stderr"; return; }
  M=$(ls -d "$OPS_HOME"/.ops/local_packages/amd64/*_"$name")/package.manifest
  [ "$pop" = pop ] && sudo python3 -c 'import json,sys; p=sys.argv[1]; d=json.load(open(p)); d["ManifestPassthrough"].pop("uname",None); json.dump(d,open(p,"w"))' "$M"
  python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print("PROBE",sys.argv[2],"args",[len(x) for x in d["Args"]],d["ManifestPassthrough"])' "$M" "$name"
  INST=$(sed -n 's/^ *- pkg: *//p' "$R/compose/compose.yaml" | head -1)
  VERIFY_OUT="$R/verify" VERIFY_INSTANCE="$INST" ./scripts/verify.sh "$R/compose" 'http://@ip@:8080/' 2 90 > "$R/verify.log" 2>&1
  echo "PROBE $name $(tail -1 "$R/verify.log")"
  for f in "$R"/verify/console-attempt-*.txt; do [ -f "$f" ] && grep -aE "HELLO|LISTEN|Exception|assert|halt|frame" "$f" | cut -c1-200 | head -5; done
  sudo env OPS_HOME="$OPS_HOME" ops instance logs "$INST" 2>&1 | cut -c1-200 | tail -5
  (cd "$R/compose" && sudo env OPS_HOME="$OPS_HOME" ops compose down 2>&1 | tail -1)
  sleep 5
}
one longfix /tmp/d2n long keep
one longbase /tmp/d2n-base long keep
one jdkwith /tmp/d2n jdk8 keep
one jdkwithout /tmp/d2n jdk8 pop
