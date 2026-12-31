#!/usr/bin/env python3
# Trials of "ops compose up" of one converted project, one variant after the other, to measure the ip timeout.
import collections, glob, json, os, random, re, subprocess, sys, time

OPS_HOME = os.environ["OPS_HOME"]
R = os.environ["R"]
COMPOSE = R + "/compose/compose.yaml"
REL = "/tmp/ops-rel/ops"   # what "ops update" installs
PIN = "/tmp/ops-pin/ops"   # built from 2177c549

# name: (binary, wait secs, mac mode, arp shim)
V = {
    "rel": (REL, 0, "asis", False),
    "rel_wait60": (REL, 60, "asis", False),
    "rel_zero": (REL, 0, "zero", False),
    "rel_zero_wait60": (REL, 60, "zero", False),
    "rel_nozero": (REL, 0, "nozero", False),
    "rel_shim": (REL, 0, "asis", True),
    "rel_zero_shim": (REL, 0, "zero", True),
    "pin": (PIN, 0, "asis", False),
    "pin_zero": (PIN, 0, "zero", False),
}
ROUNDS = [
    ["rel", "rel_wait60", "rel_zero", "rel_zero_wait60", "rel_nozero", "rel_shim", "rel_zero_shim", "pin", "pin_zero"],
    ["rel", "rel_wait60", "rel_zero", "rel_zero_wait60", "rel_nozero", "rel_shim", "rel_zero_shim", "pin", "pin_zero"],
    ["rel", "rel_wait60", "rel_nozero", "rel_shim", "pin"],
    ["rel", "rel_wait60", "rel_nozero", "rel_shim", "pin"],
    ["rel", "rel_wait60", "rel_shim", "pin"],
    ["rel", "rel_wait60", "rel_shim", "pin"],
    ["rel", "rel_wait60", "rel_shim", "pin"],
    ["rel", "rel_wait60", "rel_shim", "pin"],
]


def sh(cmd, timeout=120):
    try:
        p = subprocess.run(cmd, shell=True, capture_output=True, text=True, errors="replace", timeout=timeout)
        return p.returncode, p.stdout + p.stderr
    except subprocess.TimeoutExpired as e:
        return 124, "timeout: %s" % e


names = re.findall(r"^\s*- pkg:\s*(\S+)", open(COMPOSE).read(), re.M)
pk = re.findall(r"^\s*name:\s*(\S+)", open(COMPOSE).read(), re.M)
manifests = glob.glob(OPS_HOME + "/.ops/packages/amd64/eyberg/ops-dns_0.0.1/package.manifest")
for n in pk:
    manifests += glob.glob(OPS_HOME + "/.ops/local_packages/amd64/%s/package.manifest" % n.replace(":", "_"))
print("manifests", len(manifests), manifests)
assert len(manifests) == len(names) + 1
originals = {m: open(m).read() for m in manifests}


def set_wait(secs):
    for m, text in originals.items():
        d = json.loads(text)
        if secs:
            d.setdefault("ManifestPassthrough", {})["exec_wait_for_ip4_secs"] = str(secs)
        open(m, "w").write(json.dumps(d, indent=2) if secs else text)


def cleanup():
    sh("cd %s/compose && sudo env OPS_HOME=%s %s compose down > /tmp/down.log 2>&1 < /dev/null" % (R, OPS_HOME, REL), 90)
    sh("sudo pkill -9 -f qemu-system")
    sh("sudo ip neigh flush dev ops0")
    time.sleep(3)


def lz(mac):
    # an octet after the first with a leading zero: ops 0.1.47 writes it "f" and arp of linux "0f"
    return any(o.startswith("0") for o in mac.split(":")[1:])


def trial(i, name):
    binary, wait, mode, shim = V[name]
    cleanup()
    set_wait(wait)
    sh("echo %s | sudo tee /tmp/macmode" % mode)
    sh("sudo rm -f /tmp/qemu-err.log; sudo rm -rf %s/.ops/images/dns" % OPS_HOME)
    path = ("/tmp/shim:" if shim else "") + os.environ["PATH"]
    t = time.time()
    # into a file, not a pipe: the qemu processes keep the output of ops open after it ends
    rc, _ = sh("cd %s/compose && timeout 600 sudo env OPS_HOME=%s PATH='%s' %s compose up -f %s > /tmp/up.log 2>&1 < /dev/null"
               % (R, OPS_HOME, path, binary, COMPOSE), 660)
    log = open("/tmp/up.log", errors="replace").read()
    took = time.time() - t
    time.sleep(20)  # a guest that was late has an address by now
    _, ps = sh("ps -ww -eo pid=,etimes=,args= | grep '[q]emu-system'")
    _, arp = sh("arp -a")
    _, neigh = sh("ip neigh show dev ops0")
    _, qerr = sh("sudo cat /tmp/qemu-err.log")
    _, wrap = sh("tail -n 12 /tmp/qemu-wrapper.log | cut -c1-600")
    macs = {}
    for line in ps.splitlines():
        m = re.search(r",mac=([0-9a-fA-F:]+)", line)
        img = re.search(r"/images/([^ ,]+?)(?:\.img)?(?:[ ,]|$)", line)
        if m and img:
            macs[img.group(1)] = m.group(1)
    guests = {}
    consoles = ""
    for n in ["dns"] + names:
        _, con = sh("sudo env OPS_HOME=%s %s instance logs %s 2>&1" % (OPS_HOME, REL, n), 60)
        ip = re.findall(r"assigned (192\.168\.33\.\d+)", con)
        consoles += "=== %s\n%s\n" % (n, con[-4000:])
        guests[n] = {"mac": macs.get(n), "lz": lz(macs[n]) if n in macs else None,
                     "console_ip": ip[-1] if ip else None,
                     "in_arp": bool(n in macs and macs[n] in arp)}
    # "booting X ..." then "ip timeout" before the next "booting": ops did not find X
    cur, seen, lost = None, [], []
    for line in log.splitlines():
        b = re.match(r"booting (\S+) \.\.\.", line)
        if b:
            cur = b.group(1)
            seen.append(cur)
        elif line.strip() == "ip timeout" and cur:
            lost.append(cur)
    panic = "panic:" in log
    ok = rc == 0 and not panic and "ip timeout" not in log
    res = dict(trial=i, variant=name, ok=ok, rc=rc, panic=panic, secs=round(took), booted=seen, lost=lost,
               no_mac=log.count("couldn't find mac"), guests=guests)
    d = "%s/trials/%02d-%s" % (R, i, name)
    os.makedirs(d, exist_ok=True)
    for f, text in (("up.log", log), ("ps.txt", ps), ("arp.txt", arp), ("neigh.txt", neigh), ("qemu-err.log", qerr),
                    ("wrapper.log", wrap), ("consoles.txt", consoles), ("result.json", json.dumps(res, indent=1))):
        open(d + "/" + f, "w").write(text)
    if wait:
        _, c = sh("sudo grep -a -c exec_wait_for_ip4_secs %s/.ops/images/*" % OPS_HOME)
        print("images with the option:", c.replace("\n", " "))
    print("TRIAL %d %s ok=%s rc=%d panic=%s secs=%d booted=%s lost=%s no_mac=%d" %
          (i, name, ok, rc, panic, took, ",".join(seen), ",".join(lost) or "-", res["no_mac"]))
    for n, g in guests.items():
        print("  GUEST %s mac=%s lz=%s console_ip=%s in_arp=%s lost=%s" %
              (n, g["mac"], g["lz"], g["console_ip"], g["in_arp"], n in lost))
    if not ok:
        print("  arp -a: " + " / ".join(arp.split("\n"))[:1500])
        print("  ip neigh: " + " / ".join(neigh.split("\n"))[:1500])
        print("  log tail: " + " / ".join(l for l in log.split("\n")[:60] if "goroutine" not in l)[:900])
        if qerr.strip():
            print("  qemu stderr: " + qerr[-600:].replace("\n", " / "))
    sys.stdout.flush()
    return res


results = []
start = time.time()
i = 0
for round_ in ROUNDS:
    for name in round_:
        if time.time() - start > float(os.environ.get("BUDGET", "7000")):
            break
        i += 1
        results.append(trial(i, name))
cleanup()
set_wait(0)

tot = collections.OrderedDict()
for name in V:
    rs = [r for r in results if r["variant"] == name]
    lost = [(r, n) for r in rs for n in r["lost"]]
    line = "SUMMARY %s %s trials=%d ok=%d lost_guests=%d lost_with_leading_zero=%d lost_without=%d lost_mac_unknown=%d" % (
        os.environ["SLUG"], name, len(rs), sum(r["ok"] for r in rs), len(lost),
        sum(r["guests"][n]["lz"] is True for r, n in lost if n in r["guests"]),
        sum(r["guests"][n]["lz"] is False for r, n in lost if n in r["guests"]),
        sum(r["guests"][n]["lz"] is None for r, n in lost if n in r["guests"]))
    print(line)
    open(R + "/summary.txt", "a").write(line + "\n")
json.dump(results, open(R + "/results.json", "w"))
