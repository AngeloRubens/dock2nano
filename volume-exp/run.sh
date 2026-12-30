#!/bin/bash
# Experiment: does an ops volume keep the data of a database across restarts under ops compose?
DB=$1
OUT=/tmp/out
PK=$(ls -d "$OPS_HOME"/.ops/local_packages/amd64/*_db | head -1)
MAN=$PK/package.manifest
VOLDIR=$OPS_HOME/.ops/volumes
if [ "$DB" = mysql ]; then DATA=/var/lib/mysql; PORT=3306; else DATA=/var/lib/postgresql/data; PORT=5432; fi
export MYSQL_PWD=rootpass PGPASSWORD=rootpass
cp "$MAN" /tmp/manifest.orig
echo "package $PK"; echo "--- data dir in the sysroot"
sudo ls -ln "$PK/sysroot$DATA" | head -30; sudo du -sh "$PK/sysroot$DATA"
sudo find "$PK/sysroot$DATA" -type l -ls | head
sudo stat -c '%a %u:%g %n' "$PK/sysroot$DATA"
if [ "$DB" = mysql ]; then
  python3 - "$MAN" <<'PY'
import json,sys
p=sys.argv[1]; m=json.load(open(p))
if "--skip-name-resolve" not in m["Args"]: m["Args"].append("--skip-name-resolve")
json.dump(m,open(p,"w"),indent=2)
PY
  cp "$MAN" /tmp/manifest.orig
fi

ops_() { sudo env OPS_HOME="$OPS_HOME" PATH="$PATH" ops "$@"; }
q() { if [ "$DB" = mysql ]; then timeout 30 mysql -h "$IP" -uroot app -N -e "$1" 2>&1; else timeout 30 psql -h "$IP" -U postgres -d app -At -c "$1" 2>&1; fi; }
console() { cp /tmp/db.log $OUT/console-$CASE.txt 2>/dev/null; echo "--- console ($CASE), last ${1:-25} lines"; sudo tail -${1:-25} /tmp/db.log | cut -c1-300; }
down() { (cd $OUT && ops_ compose down 2>&1 | grep -v '^$' | tail -4); sleep 4; pgrep -af qemu-system | cut -c1-80 && { echo "qemu still alive, killing"; sudo pkill -9 -f qemu-system; sleep 2; }; true; }
up() { # $1 = label of the case
  CASE=$1; IP=
  echo; echo "################ up: $CASE"
  sudo rm -f /tmp/db.log
  local a
  for a in 1 2 3; do
    (cd $OUT && ops_ compose up -f $OUT/compose.yaml --show-debug > $OUT/up-$CASE.log 2>&1); rc=$?
    echo "compose up rc=$rc (attempt $a)"
    [ $rc = 0 ] && ! grep -q "^adding record .* for *$" $OUT/up-$CASE.log && break
    grep -v "^no ip found\|^couldn't find mac\|^mac is an empty" $OUT/up-$CASE.log | tail -8 | cut -c1-300
    grep -q 'panic\|not found\|ambiguous' $OUT/up-$CASE.log && [ $a = 2 ] && break
    [ $a = 3 ] || down
  done
  echo "--- qemu drives"
  ps -eo args | grep '[q]emu-system' | tr ' ' '\n' | grep -E 'file=|scsi-hd|virtfs|local,|^-virtfs|/images/' | tee $OUT/qemu-$CASE.txt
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
  echo "database does NOT answer (ip=$IP)"; [ -n "$IP" ] && q 'select 1' | head -3
  console 40; return 1
}
write() { q "create table if not exists t (v varchar(64))" ; q "insert into t values ('$1')"; echo "wrote $1: rows now: $(q 'select v from t' | tr '\n' ' ')"; }
readrows() { echo "READ($CASE): $(q 'select v from t' | tr '\n' ' ')"; }
setmount() { cp /tmp/manifest.orig "$MAN"; python3 - "$MAN" "$1" "$DATA" <<'PY'
import json,sys
p=sys.argv[1]; m=json.load(open(p)); m["Mounts"]={sys.argv[2]:sys.argv[3]}; json.dump(m,open(p,"w"),indent=2)
PY
grep -A3 '"Mounts"' "$MAN"; }
vols() { echo "--- volumes"; sudo ls -ln $VOLDIR 2>&1; }
clean_sql() {
  if [ "$DB" = mysql ]; then
    echo "--- clean stop: SHUTDOWN"; q 'shutdown'; sleep 20
    pgrep -af 'qemu-system.*images/db' >/dev/null && echo "qemu of db still alive after SHUTDOWN" || echo "qemu of db exited"
    console 15
  fi
}
powerdown() {
  echo "--- clean stop: QMP system_powerdown"
  sudo python3 - "$OPS_HOME/.ops/instances" <<'PY'
import glob,json,socket,sys,time
for f in glob.glob(sys.argv[1]+"/*"):
    i=json.load(open(f))
    if i.get("instance")!="db": continue
    s=socket.create_connection(("127.0.0.1",int(i["mgmt"])),5); r=s.makefile()
    print(r.readline().strip())
    for c in ("qmp_capabilities","system_powerdown"):
        s.sendall((json.dumps({"execute":c})+"\n").encode()); print(r.readline().strip())
    time.sleep(1)
PY
  sleep 20
  pgrep -af 'qemu-system.*images/db' >/dev/null && echo "qemu of db still alive after system_powerdown" || echo "qemu of db exited"
  console 15
}

sudo rm -rf $VOLDIR/*; vols

echo; echo "======== A: control, no Mounts"
up A1; waitdb && { write a1; }; down
up A2; waitdb && readrows; down

echo; echo "======== B: Mounts names a volume that was not created"
setmount dbdata
up B1; waitdb && { write b1; }; console 15; down
up B2; waitdb && readrows; down
vols

echo; echo "======== C: empty volume (no -d), 1g: what happens to the files under the mount point"
ops volume create dbdata -s 1g; vols
up C1; waitdb && { write c1; }; console 30; down
ops volume ls dbdata / 2>&1 | head -20
ops volume delete dbdata; vols

echo; echo "======== D0: volume from the sysroot, no -s"
ops volume create dbdata -d "$PK/sysroot$DATA"; echo "rc=$?"; vols
up D0; if waitdb; then write d0; q "$([ $DB = mysql ] && echo 'create table big (x longblob)' || echo 'create table big (x text)')"; q "insert into big select repeat('x', 8000000)"; q "insert into big select repeat('x', 8000000) from big"; q "insert into big select x from big"; q 'select count(*) from big'; console 15; fi; down
ops volume delete dbdata; vols

echo; echo "======== D: volume from the sysroot, -s 1g"
if ! ops volume create dbdata -d "$PK/sysroot$DATA" -s 1g; then
  echo "volume create as user failed, trying with sudo"; ops_ volume create dbdata -d "$PK/sysroot$DATA" -s 1g
fi
vols
echo "--- volume contents"; ops volume ls dbdata / -l 2>&1 | head -30
up D1; waitdb && { write d1; }; 
clean_sql
[ "$DB" = mysql ] || powerdown
down
up D2; waitdb && { readrows; write d2-before-kill; }; down   # ops compose down is kill -9, right after the commit
up D3; waitdb && { readrows; write d3-before-powerdown; powerdown; }; down
up D4; waitdb && { readrows; write d4-before-sigkill; sudo pkill -9 -f qemu-system; echo "qemu killed"; }; down
up D5; waitdb && readrows; console 20; down
vols
echo "--- volume contents after"; ops volume ls dbdata / -l 2>&1 | head -30

echo; echo "======== E: volume created a second time with the same name"
ops volume create dbdata -s 1g; echo "rc=$?"; vols
up E1; grep -iE 'ambiguous|panic|error' $OUT/up-E1.log | head -5 | cut -c1-300; down
ops volume delete dbdata; echo "after delete by name:"; vols

echo; echo "======== F: Mounts removed again, volume files still there"
cp /tmp/manifest.orig "$MAN"
up F1; waitdb && readrows; down
true
