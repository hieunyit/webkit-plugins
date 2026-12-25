#!/usr/bin/env python3
"""rejects.py RESULTDIR: totals of webkit_plugin_rejected_total{reason} and max webkit_plugin_inflight per replica from
plugin-metrics.jsonl (5 s scrapes). Counters reset when a replica restarts: positive deltas are summed (a reset counts the new value);
the last scrape before a kill can be missed, so the totals are lower bounds for the restart minutes."""
import json, sys, re, collections
d = sys.argv[1]
tot = collections.defaultdict(float); prev = {}; mx = collections.defaultdict(float); samples = 0; errs = 0
for l in open(d + "/plugin-metrics.jsonl"):
    r = json.loads(l)
    if "err" in r: errs += 1; continue
    for k, v in r["s"].items():
        if k.startswith("webkit_plugin_rejected_total") or k.startswith("webkit_plugin_requests_total"):
            m = re.search(r'(reason|code)="([^"]+)"', k); name = k.split("{")[0].replace("webkit_plugin_", "") + ":" + m.group(2)
            p = prev.get((r["svc"], name))
            tot[(r["svc"], name)] += (v - p) if p is not None and v >= p else v
            prev[(r["svc"], name)] = v
        elif k.startswith("webkit_plugin_inflight"):
            mx[r["svc"]] = max(mx[r["svc"]], v)
    samples += 1
print(f"scrapes ok={samples} failed={errs}")
for (s, n), v in sorted(tot.items()): print(f"{s:8s} {n:28s} {v:.0f}")
for s, v in mx.items(): print(f"{s:8s} max inflight (5 s scrape) {v:.0f}")
