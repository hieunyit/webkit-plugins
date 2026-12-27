#!/usr/bin/env python3
"""retention-summary.py RESULTDIR: the 30 day ledger deletion of a soak2 run, per measured hour (hour k = [measure_from + k h, +1 h) of summary.json).
Inputs: soak-retention.csv (collector, every minute: old attempts left), soak-corejobs.csv(.gz) (cronhub.archive_reconcile runs), soak-relations.csv(.gz)
(dead tuples, autovacuum, sizes), soak-bloat.csv (pgstattuple_approx hourly), samples.jsonl(.gz) (pg_stat_statements every 20 min: the DELETE statements).
Prints Markdown. Old attempts only ever fall (the ledger of the run itself is younger than 30 days), so the fall is the number of deleted attempts."""
import csv, gzip, json, os, sys, datetime, statistics as st, collections
d = sys.argv[1].rstrip("/")
def op(n):
    for f, o in ((f"{d}/{n}", open), (f"{d}/{n}.gz", gzip.open)):
        if os.path.exists(f): return o(f, "rt")
def rd(n):
    h = op(n); return list(csv.DictReader(h)) if h else []
iso = lambda s: datetime.datetime.fromisoformat(s.replace("Z", "+00:00")).timestamp()
S = json.load(open(f"{d}/summary.json")); T0, T1 = iso(S["measure_from"]), iso(S["measure_to"])
NH = int((T1 - T0) // 3600)
hr = lambda t: int((t - T0) // 3600) if T0 <= t < T1 else None
rt = [r for r in rd("soak-retention.csv") if T0 <= int(r["t"]) < T1]
old = {int(r["t"]): int(r["attempts_old"]) for r in rt}
ts = sorted(old)
runs = [r for r in rd("soak-corejobs.csv") if r["name"] == "cronhub.archive_reconcile" and r["duration_ms"]]
def fts(s): return iso(s.replace(" ", "T").replace("+00", "+00:00"))
byh = collections.defaultdict(list)
for r in runs:
    t = fts(r["started_at"])
    if hr(t) is not None: byh[hr(t)].append((float(r["duration_ms"]), r["status"]))
# pg_stat_statements: DELETE statements, deltas per hour from the 20 minute snapshots (cumulative since the window-start reset)
pat = {"attempts": "DELETE FROM cronhub.execution_attempts WHERE", "targets": "DELETE FROM cronhub.execution_targets WHERE", "events": "DELETE FROM cronhub.execution_events WHERE",
       "results": "DELETE FROM cronhub.attempt_results WHERE", "executions": "DELETE FROM cronhub.job_executions WHERE", "candidates": "SELECT c.id, c.created_at, (SELECT count(*) FROM cronhub.execution_targets"}
snap = collections.defaultdict(lambda: collections.defaultdict(lambda: [0, 0.0, 0]))  # t -> name -> [calls, exec ms, rows]
for l in op("samples.jsonl"):
    if '"k":"pgss"' not in l: continue
    o = json.loads(l); r = o["r"]
    if not r.get("top") or "qt" not in r: continue
    for k, p in pat.items():
        if r["qt"].startswith(p):
            a = snap[o["t"]][k]; a[0] += r["calls"]; a[1] += r["te"] + r["tp"]; a[2] += r["rows"]
# the counters were reset at the window start (T0): a snapshot taken before T0 belongs to the previous counting period and is dropped; the first snapshot
# inside the window counts in full (baseline 0 at the reset). Each delta is assigned to the hour in which its snapshot ended (20 minute granularity).
st_t = sorted(t for t in snap if t >= T0); ph = collections.defaultdict(lambda: collections.defaultdict(lambda: [0, 0.0, 0]))
zero = collections.defaultdict(lambda: [0, 0.0, 0])
for a, b in zip([None] + st_t, st_t):
    h = hr(b)
    if h is None: continue
    for k in pat:
        base = zero[k] if a is None else snap[a][k]
        for i in range(3): ph[h][k][i] += snap[b][k][i] - base[i]
rel = rd("soak-relations.csv")
def relser(name): return [(int(r["t"]), r) for r in rel if r["rel"] == name and r["schema"] == "cronhub"]
print("| hour (UTC start) | runs | run ms p50 / max | not succeeded | old attempts left at end of hour | deleted attempts | per run | DELETE attempts calls | rows per call | ms per call | attempts per s of DELETE time | all retention statements, cores |\n|---|---|---|---|---|---|---|---|---|---|---|---|")
prev = None
for h in range(NH):
    end = [t for t in ts if hr(t) == h]
    left = old[end[-1]] if end else None
    start_left = old[end[0]] if end else None
    dele = (prev if prev is not None else start_left) - left if end else None
    prev = left
    v = byh.get(h, []); dur = [x[0] for x in v]
    a = ph[h]["attempts"]; tot_ms = sum(ph[h][k][1] for k in pat)
    print(f"| {h} ({datetime.datetime.fromtimestamp(T0 + 3600 * h, datetime.timezone.utc):%H:%M}) | {len(v)} | {st.median(dur):.0f} / {max(dur):.0f} | {sum(1 for x in v if x[1] != 'succeeded')} | {left} | {dele} | {dele / len(v):.0f} | {a[0]} | {a[2] / max(a[0], 1):.0f} | {a[1] / max(a[0], 1):.0f} | {a[2] / max(a[1] / 1000, 1e-9):.0f} | {tot_ms / 1000 / 3600:.3f} |")
allv = [x for v in byh.values() for x in v]
print(f"\nruns in window {len(allv)}, duration ms p50 {st.median(x[0] for x in allv):.0f}, min {min(x[0] for x in allv):.0f}, max {max(x[0] for x in allv):.0f}, over 10 000 ms: {sum(1 for x in allv if x[0] > 10000)}, over 10 500 ms: {sum(1 for x in allv if x[0] > 10500)}, not succeeded: {sum(1 for x in allv if x[1] != 'succeeded')}")
print(f"old attempts {old[ts[0]]} at the first minute of the window -> {old[ts[-1]]} at the last: {old[ts[0]] - old[ts[-1]]} deleted in {(ts[-1] - ts[0]) / 3600:.1f} h = {(old[ts[0]] - old[ts[-1]]) / ((ts[-1] - ts[0]) / 3600):.0f} per hour")
last = [old[t] for t in ts[-60:]]; first_h = [old[t] for t in ts[:60]]
print(f"rate in the last hour {last[0] - last[-1]} per hour, in the first hour {first_h[0] - first_h[-1]} per hour")
print("\n| minute (UTC) | old attempts | old executions | attempts total | collector count query ms |\n|---|---|---|---|---|")
for i, r in enumerate(rt):
    if i % 60 == 0: print(f"| {datetime.datetime.fromtimestamp(int(r['t']), datetime.timezone.utc):%H:%M} | {r['attempts_old']} | {r['exec_old']} | {r['attempts_total']} | {r['query_ms']} |")
qm = [int(r["query_ms"]) for r in rt]
print(f"\ncollector count query: n {len(qm)}, ms p50 {st.median(qm):.0f}, p95 {sorted(qm)[int(.95 * len(qm))]}, max {max(qm)}")
print("\nTables (cronhub), pg_stat_user_tables via the collector, every 60 minutes: size = total relation bytes, live and dead tuples, autovacuum runs so far\n")
print("| table | UTC | MiB | live | dead | autovacuum | autoanalyze |\n|---|---|---|---|---|---|---|")
for name in ("execution_attempts", "execution_targets", "execution_events", "attempt_results", "job_executions"):
    ser = [x for x in relser(name) if T0 <= x[0] < T1]
    for i, (t, r) in enumerate(ser):
        if i % 60 == 0 or i == len(ser) - 1:
            print(f"| {name} | {datetime.datetime.fromtimestamp(t, datetime.timezone.utc):%H:%M} | {int(r['total_bytes']) / 2**20:.0f} | {r['live']} | {r['dead']} | {r['autovacuum']} | {r['autoanalyze']} |")
    dm = max(int(r["dead"]) for t, r in ser); dp = max(int(r["dead"]) / max(1, int(r["dead"]) + int(r["live"])) for t, r in ser)
    print(f"| {name} max dead | | | | {dm} ({100 * dp:.0f} % of live+dead) | | |")
print("\nBloat (pgstattuple_approx hourly): free space percent of the table\n\n| table | " + " | ".join(f"h{h}" for h in range(0, NH + 1, 2)) + " |\n|---|" + "---|" * len(range(0, NH + 1, 2)))
bl = [r for r in rd("soak-bloat.csv") if r["kind"] == "table"]
for name in ("cronhub.execution_attempts", "cronhub.execution_targets", "cronhub.execution_events", "cronhub.attempt_results", "cronhub.job_executions"):
    ser = sorted([r for r in bl if r["name"] == name], key=lambda r: int(r["t"]))
    print(f"| {name} | " + " | ".join(f"{float(ser[min(h, len(ser) - 1)]['free_percent']):.0f} / {float(ser[min(h, len(ser) - 1)]['dead_tuple_percent']):.0f}" for h in range(0, NH + 1, 2)) + " |")
print("(free percent / dead tuple percent from pgstattuple_approx)")
