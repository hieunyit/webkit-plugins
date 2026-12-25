#!/usr/bin/env python3
"""latency.py DIR...: machine-request latency from summary.json (latency_by_op_and_class): p95/p99 of claim and heartbeat per class, and the
n-weighted mean of the per-op p95/p99 over all machine ops (claim, heartbeat, start, renew, check, result) per class (an approximation:
per-op percentiles cannot be merged exactly). Also audit_plugin_pending queue depth stats from audit-pending.csv (2 s samples)."""
import json, sys, os
MACH = ("claim", "heartbeat", "start", "renew", "check", "result")
for d in sys.argv[1:]:
    S = json.load(open(f"{d}/summary.json")); L = S["latency_by_op_and_class"]
    print(f"## {os.path.basename(d)}")
    for cls in ("normal", "burst", "recovery"):
        tot = sum(L[o].get(cls, {}).get("n", 0) for o in MACH if o in L)
        if not tot: continue
        w95 = sum(L[o][cls]["p95_ms"] * L[o][cls]["n"] for o in MACH if o in L and cls in L[o]) / tot
        w99 = sum(L[o][cls]["p99_ms"] * L[o][cls]["n"] for o in MACH if o in L and cls in L[o]) / tot
        mx = max(L[o][cls]["max_ms"] for o in MACH if o in L and cls in L[o])
        c = L["claim"].get(cls, {}); h = L["heartbeat"].get(cls, {})
        print(f"- {cls}: machine requests n={tot}, weighted p95 {w95:.0f} ms, p99 {w99:.0f} ms, max {mx:.0f} ms | claim p95 {c.get('p95_ms',0):.0f} p99 {c.get('p99_ms',0):.0f} | heartbeat p95 {h.get('p95_ms',0):.0f} p99 {h.get('p99_ms',0):.0f}")
    p = f"{d}/audit-pending.csv"
    if os.path.exists(p):
        v = []
        for l in open(p):
            a = l.strip().split(",")
            if len(a) == 2 and a[1].isdigit(): v.append((float(a[0]), int(a[1])))
        if v:
            v.sort(key=lambda x: x[1])
            over = [t for t, x in v if x > 200]
            # distinct episodes: samples above 200 separated by more than 10 s
            ep = 0; last = None
            for t in sorted(over):
                if last is None or t - last > 10: ep += 1
                last = t
            print(f"- audit_plugin_pending (core.audit_plugin_pending count, {len(v)} samples at 2 s): mean {sum(x for _, x in v)/len(v):.1f}, p95 {v[int(.95*len(v))-1][1]}, p99 {v[int(.99*len(v))-1][1]}, max {v[-1][1]}; samples > 200: {len(over)} in {ep} episode(s)")
