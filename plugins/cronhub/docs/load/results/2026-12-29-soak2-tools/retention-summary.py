#!/usr/bin/env python3
"""retention-summary.py OUTDIR: summarise the 30 day deletion of a soak2 run from soak-retention.csv, soak-corejobs.csv(.gz) and
soak-relations.csv(.gz): old rows left per 30 minutes, deletion rate per hour, archive_reconcile durations per hour, dead tuples and autovacuum
counts of the two ledger tables."""
import csv, gzip, os, sys, statistics as st
d = sys.argv[1]
def rd(n):
    for f, op in ((f"{d}/{n}", open), (f"{d}/{n}.gz", gzip.open)):
        if os.path.exists(f):
            with op(f, "rt") as h: return list(csv.DictReader(h))
    return []
rt = rd("soak-retention.csv")
print("minute | attempts_old | exec_old | attempts_total | query_ms")
for i, r in enumerate(rt):
    if i % 30 == 0: print(r["t"], r["attempts_old"], r["exec_old"], r["attempts_total"], r["query_ms"])
if rt:
    a0, a1 = int(rt[0]["attempts_old"]), int(rt[-1]["attempts_old"]); h = (int(rt[-1]["t"]) - int(rt[0]["t"])) / 3600
    print(f"old attempts {a0} -> {a1}, {(a0 - a1) / h:.0f}/h over {h:.1f} h" if h else "")
cj = [r for r in rd("soak-corejobs.csv") if r["name"] == "cronhub.archive_reconcile" and r["duration_ms"] not in ("", None)]
byh = {}
for r in cj: byh.setdefault(r["finished_at"][:13], []).append(float(r["duration_ms"]))
print("archive_reconcile per hour (n, p50 ms, max ms):")
for h, v in sorted(byh.items()): print(h, len(v), round(st.median(v)), round(max(v)))
rel = [r for r in rd("soak-relations.csv") if r["rel"] in ("execution_attempts", "job_executions")]
for name in ("execution_attempts", "job_executions"):
    rr = [r for r in rel if r["rel"] == name]
    for i, r in enumerate(rr):
        if i % 60 == 0: print(name, r["t"], "dead", r["dead"], "live", r["live"], "av", r["autovacuum"], "total_bytes", r["total_bytes"])
