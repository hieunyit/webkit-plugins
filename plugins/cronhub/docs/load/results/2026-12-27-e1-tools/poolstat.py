#!/usr/bin/env python3
"""poolstat.py RUNDIR: from plugin-metrics.jsonl (5 s scrape of both replicas) print, per UTC minute and in total for the
window given by summary.json: concurrency rejections, max in-flight, max acquired plugin connections (sum of the two
replicas), pool waits (webkit_db_pool_wait_count_total{plugin=cronhub}) and their summed duration. Read-only."""
import json, sys, datetime, collections
d = sys.argv[1]
S = json.load(open(d + "/summary.json"))
t0 = datetime.datetime.fromisoformat(S["measure_from"].replace("Z", "+00:00")).timestamp()
t1 = datetime.datetime.fromisoformat(S["measure_to"].replace("Z", "+00:00")).timestamp()
K = {"rej": 'webkit_plugin_rejected_total{plugin="cronhub",reason="concurrency"}', "inf": 'webkit_plugin_inflight{plugin="cronhub"}',
     "acq": 'webkit_db_pool_acquired_conns{plugin="cronhub"}', "wc": 'webkit_db_pool_wait_count_total{plugin="cronhub"}',
     "wd": 'webkit_db_pool_wait_duration_seconds_total{plugin="cronhub"}', "mx": 'webkit_db_pool_max_conns{plugin="cronhub"}',
     "tot": 'webkit_db_pool_total_conns{plugin="cronhub"}'}
by = collections.defaultdict(dict)  # t -> svc -> series
for l in open(d + "/plugin-metrics.jsonl"):
    r = json.loads(l)
    if "s" in r: by[round(r["t"] / 5) * 5][r["svc"]] = r["s"]
first = {}; last = {}
rows = []
for t in sorted(by):
    s = by[t]
    g = lambda k: sum(v.get(K[k], 0) for v in s.values())
    rows.append((t, g("rej"), g("inf"), g("acq"), g("wc"), g("wd"), g("tot"), max([v.get(K["mx"], 0) for v in s.values()] or [0])))
def window(a, b):
    w = [r for r in rows if a <= r[0] <= b]
    if not w: return None
    # counters reset on a replica restart: use per-replica positive deltas
    def delta(key):
        tot = 0.0
        for svc in ("webkit", "webkit2"):
            prev = None
            for t in sorted(by):
                if not (a <= t <= b) or svc not in by[t]: continue
                v = by[t][svc].get(K[key], 0)
                if prev is not None: tot += v - prev if v >= prev else v
                prev = v
        return tot
    return dict(rej=delta("rej"), wait_count=delta("wc"), wait_s=round(delta("wd"), 2), max_inflight=max(r[2] for r in w), max_acquired=max(r[3] for r in w),
                max_total_conns=max(r[6] for r in w), pool_max_each=max(r[7] for r in w))
print("window", S["measure_from"], S["measure_to"], window(t0, t1))
import os
allmin = os.environ.get("ALL") == "1"
m = int((rows[0][0] if allmin else t0) // 60 * 60)
while m < (rows[-1][0] if allmin else t1):
    w = window(m, m + 59)
    if w and (w["rej"] or w["wait_count"] or w["max_acquired"] >= 12): print(datetime.datetime.fromtimestamp(m, datetime.timezone.utc).strftime("%H:%M"), w)
    m += 60
