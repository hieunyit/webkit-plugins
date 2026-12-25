#!/usr/bin/env python3
"""extract.py RESULTDIR...: one-screen digest of summary.md (verdicts, key observed values), analysis.txt (cgroup DB cores, req/s)
and hostload.log (host CPU) for the report tables."""
import re, sys, os, statistics
for d in sys.argv[1:]:
    print("=====", os.path.basename(d))
    rows = {}
    for l in open(d + "/summary.md"):
        c = [x.strip() for x in l.split("|")]
        if len(c) > 5 and re.match(r"^[A-Z]\d", c[1]): rows[c[1]] = (c[4], c[5])
    print(re.search(r"\d+ passed.*", open(d + "/summary.md").read()).group(0))
    for k in ("C1","C2","C3","C4","C5","C6","D1","D2","D4","D5","D6","D7","R3-cpu","R1-cronhub-ch14r3-%s-webkit-1","R5","H3","H4"):
        for kk, (o, v) in rows.items():
            if kk == k or kk.startswith(k.split("%")[0]) and k.startswith("R1"):
                print(f"  {kk:8s} {v:5s} {o[:150]}")
    for k in sorted(rows):
        if k.startswith(("L","U")) and "p95" in rows[k][0]:
            m = re.search(r"p95=(\d+)", rows[k][0]); print(f"  {k:12s} {m.group(1):>5s} ms {rows[k][1]}", end=";")
    print()
    a = d + "/analysis.txt"
    if os.path.exists(a):
        t = open(a).read()
        print("  ", re.search(r"requests in window.*total (\d+) = ([\d.]+) req/s", t).group(0)[-40:], "|", re.search(r"CPU of the DB container.*", t).group(0)[:110])
        m = re.search(r"commits per HTTP request: ([\d.]+)", t); print("  ", m.group(0) if m else "", re.search(r"WAL bytes per request.*", t).group(0) if "WAL bytes" in t else "")
    g = d + "/groups.md"
    if os.path.exists(g): print("  ", open(g).readline().strip()[:170])
    h = d + "/hostload.log"
    if os.path.exists(h):
        l1 = []; idl = []
        for l in open(h):
            m = re.search(r"load=([\d.]+)", l) or re.match(r"\d+ ([\d.]+) ", l)
            if m: l1.append(float(m.group(1)))
            m = re.search(r"id=(\d+)", l)
            if m: idl.append(int(m.group(1)))
        print(f"   host load1 mean {statistics.mean(l1):.1f} max {max(l1):.1f}", f"cpu idle% mean {statistics.mean(idl):.0f} min {min(idl)}" if idl else "")
