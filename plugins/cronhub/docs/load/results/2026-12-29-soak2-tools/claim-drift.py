#!/usr/bin/env python3
"""claim-drift.py RESULTDIR: the CronHub claim statement (pg_stat_statements, toplevel, 20-minute snapshots of samples.jsonl) per snapshot interval:
mean execution time, mean planning time, planner runs, shared blocks hit per call. Counters are cumulative since the window-start reset; each row is the delta
between two snapshots. Prints a table and, per hour, total statement time (planning + execution) in seconds."""
import json, re, sys, time, collections, os, gzip
d = sys.argv[1]
S = json.load(open(d + "/summary.json"))
t0 = __import__("datetime").datetime.fromisoformat(S["measure_from"]).timestamp()
f = open(d + "/samples.jsonl") if os.path.exists(d + "/samples.jsonl") else gzip.open(d + "/samples.jsonl.gz", "rt")
cl = {}
for l in f:
    if '"k":"pgss"' not in l: continue
    o = json.loads(l); r = o["r"]
    if r["top"] and (re.search(r"WITH cand AS MATERIALIZED|SET status='claimed'", r["qt"]) or r["qt"].startswith("WITH mine AS MATERIALIZED")): cl.setdefault(o["t"], []).append(r)
ts = sorted(cl); p = None; hour = collections.defaultdict(float); rows = []
for t in ts:
    s = lambda k: sum(x[k] for x in cl[t])
    cur = (s("calls"), s("te"), s("tp"), s("sh"), s("plans"))
    if p:
        dd = [a - b for a, b in zip(cur, p)]
        if dd[0] > 0:
            rows.append((t, dd)); hour[int((t - t0) // 3600)] += (dd[1] + dd[2]) / 1000
    p = cur
print("| UTC | calls | exec mean ms | plan mean ms | planner runs | blocks hit per call |\n|---|---|---|---|---|---|")
for t, dd in rows: print(f"| {time.strftime('%m-%d %H:%M', time.gmtime(t))} | {dd[0]:.0f} | {dd[1]/dd[0]:.2f} | {dd[2]/dd[0]:.2f} | {dd[4]:.0f} | {dd[3]/dd[0]:.0f} |")
print("\n| hour | claim statement time s (plan+exec) | cores |\n|---|---|---|")
for h in sorted(hour): print(f"| {h} | {hour[h]:.0f} | {hour[h]/3600:.2f} |")
