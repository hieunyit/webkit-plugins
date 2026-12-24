#!/usr/bin/env python3
import gzip, os
import json, sys, glob, datetime, collections, re
def _open(p):
    return gzip.open(p + ".gz", "rt") if not os.path.exists(p) else open(p)
base = sys.argv[1]
ts = lambda s: datetime.datetime.fromisoformat(s).timestamp()
print("| run | hosts / poll | req/s (2xx+503) | DB cores (cgroup) | user / sys | host load1 mean | statement time (core-eq, toplevel) | planning share of statement time | WAL B/req | fsync/req | claim p95 normal / burst ms | 5xx |")
print("|---|---|---|---|---|---|---|---|---|---|---|---|")
for d in sorted(glob.glob(base + "/2026-12-24-dbprof-*")):
    try: S = json.load(open(d + "/summary.json"))
    except Exception: continue
    a, b = ts(S["measure_from"]), ts(S["measure_to"])
    W = b - a
    rows = [json.loads(l) for l in _open(d + "/samples.jsonl")]
    cpu = [r for r in rows if r["k"] == "cpu" and a <= r["t"] <= b]
    dt = cpu[-1]["t"] - cpu[0]["t"]
    cores = (cpu[-1]["cg_usage_s"] - cpu[0]["cg_usage_s"]) / dt
    usr = (cpu[-1]["cg_user_s"] - cpu[0]["cg_user_s"]) / dt; sy = (cpu[-1]["cg_sys_s"] - cpu[0]["cg_sys_s"]) / dt
    load = sum(float(r["load"][0]) for r in cpu) / len(cpu)
    req = sum(c.get("n", 0) for op, cl in S["latency_by_op_and_class"].items() if not op.startswith("ui_") and op != "probe" for c in cl.values())
    wal = [r for r in rows if r["k"] == "wal" and a <= r["t"] <= b]
    wb = (wal[-1]["r"]["wal_bytes"] - wal[0]["r"]["wal_bytes"]); ws = wal[-1]["r"]["wal_sync"] - wal[0]["r"]["wal_sync"]
    wdt = wal[-1]["t"] - wal[0]["t"]; reqw = req * wdt / W
    # pgss
    snaps = collections.defaultdict(list)
    for r in rows:
        if r["k"] == "pgss" and r["t"] <= b: snaps[r["t"]].append(r["r"])
    st = ""; sh = ""
    if snaps:
        t = max(snaps); Wp = t - a
        top = [r for r in snaps[t] if r["top"]]; nest = [r for r in snaps[t] if not r["top"]]
        tp = sum(r["tp"] for r in top) / 1000; te = sum(r["te"] for r in top) / 1000; np_ = sum(r["tp"] for r in nest) / 1000
        if tp + te > 100:
            st = f"{(tp+te)/Wp:.2f}"; sh = f"{100*(tp+np_)/(tp+te):.0f} %"
    lat = S["latency_by_op_and_class"]["claim"]
    cl = f"{lat['normal']['p95_ms']:.0f} / {lat['burst']['p95_ms']:.0f}"
    resp = S["responses_by_op_class_code"]
    f5 = sum(n for op, c in resp.items() if not op.startswith("ui_") for cc in c.values() for code, n in cc.items() if code.startswith("5"))
    print(f"| {S['label']} | {S['hosts']} / {S['poll_seconds']} | {req/W:.0f} | {cores:.2f} | {usr:.2f} / {sy:.2f} | {load:.0f} | {st or 'n/a'} | {sh or 'n/a'} | {wb/reqw:.0f} | {ws/reqw:.2f} | {cl} | {f5} |")
