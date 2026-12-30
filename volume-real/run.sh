#!/bin/bash
# The real run of convert --volumes: run the generated script, up, write a row, down, up, read it.
set -u
OUT=/tmp/out
VOLDIR=$OPS_HOME/.ops/volumes
export MYSQL_PWD=rootpass
fail=0
check() { if eval "$2"; then echo "ASSERT ok: $1"; else echo "ASSERT FAILED: $1"; fail=1; fi; }
ops_() { sudo env OPS_HOME="$OPS_HOME" PATH="$PATH" ops "$@"; }
q() { timeout 30 mysql -h "$IP" -uroot app -N -e "$1" 2>&1; }
down() {
  (cd $OUT && ops_ compose down 2>&1 | grep -v '^$' | tail -4)
  sleep 5
  if pgrep -f qemu-system >/dev/null; then echo "qemu still alive, killing"; sudo pkill -9 -f qemu-system; sleep 2; fi
}
up() {
  CASE=$1; IP=
  echo; echo "################ up: $CASE"
  local a
  for a in 1 2 3; do
    sudo rm -f /tmp/db.log /tmp/web.log
    (cd $OUT && ops_ compose up -f $OUT/compose.yaml --show-debug > $OUT/up-$CASE.log 2>&1); rc=$?
    echo "compose up rc=$rc (attempt $a)"
    [ $rc = 0 ] && ! grep -q "^adding record .* for *$" $OUT/up-$CASE.log && break
    grep -v "^no ip found\|^couldn't find mac\|^mac is an empty" $OUT/up-$CASE.log | tail -8 | cut -c1-300
    [ $a = 3 ] || down
  done
  echo "--- qemu volume drives"
  ps -eo args | grep '[q]emu-system' | while read -r line; do
    echo "$line" | grep -o 'images/[a-z0-9-]*\|file=[^ ,]*volumes/[^ ,]*' | tr '\n' ' '; echo
  done | tee $OUT/qemu-$CASE.txt
}
waitdb() {
  local i
  for i in $(seq 1 36); do
    IP=$(sudo grep -ao 'assigned 192\.168\.33\.[0-9]*' /tmp/db.log 2>/dev/null | tail -1 | awk '{print $2}')
    if [ -n "$IP" ] && q 'select 1' | grep -qx 1; then
      sleep 5; if q 'select 1' | grep -qx 1; then echo "database answers at $IP"; return 0; fi
    fi
    sleep 5
  done
  echo "database does NOT answer (ip=$IP)"; sudo tail -40 /tmp/db.log | cut -c1-300; return 1
}
vols() { echo "--- volumes"; ls -ln "$VOLDIR"; }
sums() { (cd "$VOLDIR" && sha256sum ./*.raw); }

echo "======== the script, before any volume"
cat $OUT/create-volumes.sh
shellcheck -s sh $OUT/create-volumes.sh; check "shellcheck of the script" "[ $? = 0 ]"
vols
sh $OUT/create-volumes.sh; rc=$?; check "first run of the script" "[ $rc = 0 ]"
vols
sums > /tmp/sum1
sh $OUT/create-volumes.sh | tee /tmp/second.txt; rc=${PIPESTATUS[0]}; check "second run of the script" "[ $rc = 0 ]"
check "second run keeps the volume" "grep -q 'exists: it is kept' /tmp/second.txt"
sums > /tmp/sum2
check "second run changes no byte and makes no volume" "cmp -s /tmp/sum1 /tmp/sum2"

up U1
check "database answers on the first up" "waitdb"
q "create table t (v varchar(64))"; q "insert into t values ('row-written-before-down')"
r=$(q 'select v from t'); echo "rows: $r"; check "row written" "[ \"$r\" = row-written-before-down ]"
check "db has the volume drive" "grep 'images/db' $OUT/qemu-U1.txt | grep -q volumes/"
check "web has no volume drive" "grep 'images/web' $OUT/qemu-U1.txt >/dev/null && ! grep 'images/web' $OUT/qemu-U1.txt | grep -q volumes/"
down

echo; echo "======== the script again, the volume holding data"
sums > /tmp/sum3
sh $OUT/create-volumes.sh | tee /tmp/third.txt; rc=${PIPESTATUS[0]}; check "third run of the script" "[ $rc = 0 ]"
check "third run keeps the volume" "grep -q 'exists: it is kept' /tmp/third.txt"
sums > /tmp/sum4
check "third run changes no byte and makes no volume" "cmp -s /tmp/sum3 /tmp/sum4"
cat /tmp/sum3 /tmp/sum4

up U2
check "database answers on the second up" "waitdb"
r=$(q 'select v from t'); echo "rows after down, script, up: $r"; check "row read back" "[ \"$r\" = row-written-before-down ]"
down
vols

echo; echo "======== can ops make a volume from an empty directory?"
mkdir -p /tmp/emptyseed
ops volume create emptyseed -d /tmp/emptyseed -s 16m; echo "rc=$?"; vols
[ $fail = 0 ] && echo "RESULT ok" || echo "RESULT fail"
exit $fail
