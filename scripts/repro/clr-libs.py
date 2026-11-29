#!/usr/bin/env python3
# Reads objdump -d output of libraries of the aspnet image and looks for the code behind the faults of the .NET rows:
#  - instructions at an address whose low 12 bits are the rip offset of the fault (0xbf7), that store through rdi
#  - call return addresses R in libcoreclr such that R-0x2a4 and R-0x2a4-0x9a are call return addresses too (frames 682, 3de, 344)
import re, sys
path, mode = sys.argv[1], sys.argv[2]
rx = re.compile(r'^\s*([0-9a-f]+):\s*(.*)$')
ins = []
for line in open(path, errors='replace'):
    m = rx.match(line)
    if m:
        ins.append((int(m.group(1), 16), m.group(2).strip()))
print("instructions:", len(ins))
if mode == 'rip':
    low = int(sys.argv[3], 16)
    n = 0
    for a, t in ins:
        if (a & 0xfff) == low:
            n += 1
            store = re.search(r',\s*[-0-9a-fx]*\(%rdi', t) or re.search(r',\s*\(%rax|,\s*[-0-9a-fx]*\(%rax', t)
            print(("STORE " if store else "      ") + "%x: %s" % (a, t))
    print("matches", n)
else:
    rets = set()
    for i, (a, t) in enumerate(ins[:-1]):
        if t.startswith('call'):
            rets.add(ins[i + 1][0])
    d1, d2 = int(sys.argv[3], 16), int(sys.argv[4], 16)
    low = int(sys.argv[5], 16)
    for r in sorted(rets):
        if (r & 0xfff) == low and (r - d1) in rets and (r - d1 - d2) in rets:
            print("chain: %x %x %x" % (r, r - d1, r - d1 - d2))
            idx = {a: i for i, (a, t) in enumerate(ins)}
            for a in (r,):
                i = idx[a]
                for j in range(max(0, i - 6), i + 1):
                    print("   %x: %s" % ins[j])
