#!/usr/bin/env python3
"""hoststat.py DIR...: load1 and idle CPU summary of each run's hostload.log, plus the idle/load recorded before the run."""
import re, sys, os
for d in sys.argv[1:]:
    l, idl, q = [], [], 0
    for line in open(f"{d}/hostload.log"):
        m = re.search(r"load=([\d.]+)", line); i = re.search(r" id=(\d+)", line); qq = re.search(r"qemu=(\d+)", line)
        if m: l.append(float(m.group(1)))
        if i: idl.append(int(i.group(1)))
        if qq: q = max(q, int(qq.group(1)))
    hb = open(f"{d}/host-before.txt").read()
    b = re.search(r"load average: ([\d.]+)", hb); bi = re.search(r"idle: (\d+)", hb); w = re.search(r"waited (\d+)s", hb)
    print(f"{os.path.basename(d)}: before load1={b.group(1) if b else '?'} idle={bi.group(1) if bi else '?'} % waited={w.group(1) if w else '?'}s | during load1 mean={sum(l)/len(l):.1f} max={max(l):.1f} | idle mean={sum(idl)/len(idl):.0f} % min={min(idl)} % | qemu max={q}")
