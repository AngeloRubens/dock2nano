#!/bin/bash
# Postgres (hub package): the data directory of the package is /db.
OUT=/tmp/out
PK=$(ls -d "$OPS_HOME"/.ops/local_packages/amd64/*_db | head -1)
MAN=$PK/package.manifest
VOLDIR=$OPS_HOME/.ops/volumes
DATA=/db
export PGPASSWORD=rootpass
cp "$MAN" /tmp/manifest.orig
echo "package $PK"; echo "--- data dir in the sysroot"
ls -ln "$PK/sysroot$DATA" | head -40; du -sh "$PK/sysroot$DATA"

ops_() { sudo env OPS_HOME="$OPS_HOME" PATH="$PATH" ops "$@"; }
q() { timeout 30 psql -h "$IP" -U postgres -d postgres -At -c "$1" 2>&1; }
console() { cp /tmp/db.log $OUT/console-$CASE.txt 2>/dev/null; echo "--- console ($CASE), last ${1:-25} lines"; sudo tail -${1:-25} /tmp/db.log | cut -c1-300; }
down() { (cd $OUT && ops_ compose down 2>&1 | grep -v '^$' | tail -4); sleep 4; }
up() {
  CASE=$1; IP=
  echo; echo "################ up: $CASE"
  sudo truncate -s 0 /tmp/db.log 2>/dev/null
  local a
  for a in 1 2 3; do
    (cd $OUT && ops_ compose up -f $OUT/compose.yaml --show-debug > $OUT/up-$CASE.log 2>&1); rc=$?
    echo "compose up rc=$rc (attempt $a)"
    [ $rc = 0 ] && ! grep -q "^adding record .* for *$" $OUT/up-$CASE.log && break
    grep -v "^no ip found\|^couldn't find mac\|^mac is an empty" $OUT/up-$CASE.log | tail -8 | cut -c1-300
    [ $a = 3 ] || down
  done
  echo "--- qemu drives"
  ps -eo args | grep '[q]emu-system' | tr ' ' '\n' | grep -E 'file=|virtfs'
}
waitdb() {
  local i
  for i in $(seq 1 18); do
    IP=$(sudo grep -ao 'assigned 192\.168\.33\.[0-9]*' /tmp/db.log 2>/dev/null | tail -1 | awk '{print $2}')
    if [ -n "$IP" ] && q 'select 1' | grep -qx 1; then echo "database answers at $IP"; return 0; fi
    sleep 5
  done
  echo "database does NOT answer (ip=$IP)"; [ -n "$IP" ] && q 'select 1' | head -3
  console 40; return 1
}
write() { q "create table if not exists t (v varchar(64))"; q "insert into t values ('$1')"; echo "wrote $1: rows now: $(q 'select v from t' | tr '\n' ' ')"; }
readrows() { echo "READ($CASE): $(q 'select v from t' | tr '\n' ' ')"; }
setmount() { cp /tmp/manifest.orig "$MAN"; python3 - "$MAN" "$DATA" <<'PY'
import json,sys
p=sys.argv[1]; m=json.load(open(p)); m["Mounts"]={"dbdata":sys.argv[2]}; json.dump(m,open(p,"w"),indent=2)
PY
grep -A3 '"Mounts"' "$MAN"; }
vols() { echo "--- volumes"; ls -ln $VOLDIR 2>&1; }
alive() { pgrep -f 'qemu-system.*images/db' >/dev/null && echo "qemu of db still alive" || echo "qemu of db exited"; }
powerdown() {
  echo "--- clean stop: QMP system_powerdown"
  sudo python3 - "$OPS_HOME/.ops/instances" <<'PY'
import glob,json,socket,sys,time
for f in glob.glob(sys.argv[1]+"/*"):
    i=json.load(open(f))
    if i.get("instance")!="db": continue
    try:
        s=socket.create_connection(("127.0.0.1",int(i["mgmt"])),5)
    except OSError as e:
        print("no qmp", e); continue
    r=s.makefile(); r.readline()
    for c in ("qmp_capabilities","system_powerdown"):
        s.sendall((json.dumps({"execute":c})+"\n").encode()); print(r.readline().strip())
    time.sleep(1)
PY
  sleep 20; alive; console 15
}
pidfile() { echo "--- postmaster.pid in the volume:"; ops volume ls dbdata / -l 2>&1 | grep -E 'postmaster|PG_VERSION' || echo "(none)"; }
mk() { ops volume delete dbdata; ops volume create dbdata -d "$PK/sysroot$DATA" -s 1g; echo "rc=$?"; vols; }

echo "======== A: control, no Mounts"
up A1; waitdb && write a1; down
up A2; waitdb && readrows; down

echo; echo "======== D: volume from the sysroot, clean stop by system_powerdown"
setmount; mk
echo "--- volume contents"; ops volume ls dbdata / -l 2>&1 | head -40
up P1; waitdb && { write p1; powerdown; }; down; pidfile
up P2; waitdb && { readrows; write p2; powerdown; }; console 30; down; pidfile
up P3; waitdb && readrows; console 30; down

echo; echo "======== K: ops compose down (kill -9) right after a commit"
mk
up K1; waitdb && write k1; down; pidfile
up K2; waitdb && { readrows; write k2; }; console 30; down; pidfile
up K3; waitdb && readrows; console 30; down
true
