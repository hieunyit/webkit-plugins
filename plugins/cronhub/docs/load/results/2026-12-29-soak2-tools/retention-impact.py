#!/usr/bin/env python3
"""retention-impact.py RESULTDIR [REFDIR]: what the 30 day deletion (and the harness counters) cost, from data a finished soak2 run already holds. Prints Markdown.
 1. DB container CPU (docker stats, 5 s) by phase of the 5 minute cycle, hourly, against a reference run (REFDIR, default none, e.g. the 2026-12-28 soak
    that had no deletion). archive_reconcile starts at :00 of every 5th minute, together with the 5 minute burst tick of the job mix: the two cannot be
    separated inside one run, only against a run without deletion (different claim statement and plan behaviour: read the caveat in the report).
 2. Client latency by minute of the 5 minute cycle (latency-by-minute.csv): minutes 0 = deletion plus burst.
 3. R5 recomputed: top 8 toplevel statements by total time, with and without the harness' own statements (patterns below).
 4. pg_stat_statements time of retention and of harness statements as cores (statement time, not CPU: it includes waits and, for parallel scans, counts the leader only)."""
import csv, gzip, json, os, re, sys, datetime, collections, statistics as st
d = sys.argv[1].rstrip("/"); ref = sys.argv[2].rstrip("/") if len(sys.argv) > 2 else None
iso = lambda s: datetime.datetime.fromisoformat(s.replace("Z", "+00:00")).timestamp()
def op(p):
    for f, o in ((p, open), (p + ".gz", gzip.open)):
        if os.path.exists(f): return o(f, "rt")
def win(dd):
    S = json.load(open(f"{dd}/summary.json")); return iso(S["measure_from"]), iso(S["measure_to"])
def dbcpu(dd):
    t0, t1 = win(dd); out = []
    for r in csv.DictReader(op(f"{dd}/resources.csv")):
        if r["container"].endswith("-db-1"):
            t = datetime.datetime.strptime(r["time"], "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=datetime.timezone.utc).timestamp()
            if t0 <= t < t1: out.append((t, float(r["cpu_pct"])))
    return out
def pr(*a): print(*a)
a = dbcpu(d); b = dbcpu(ref) if ref else None
t0 = win(d)[0]; u0 = win(ref)[0] if ref else None
pr("### 1. DB container CPU % (docker stats 5 s samples)\n")
s = sorted(x[1] for x in a)
pr(f"this run: n {len(a)}, mean {st.mean(s):.1f}, p50 {s[len(s)//2]:.0f}, p95 {s[int(.95*len(s))]:.0f}, p99 {s[int(.99*len(s))]:.0f}, max {s[-1]:.0f}; samples above 400 %: {sum(1 for x in s if x > 400)}")
if b:
    s2 = sorted(x[1] for x in b)
    pr(f"reference: n {len(b)}, mean {st.mean(s2):.1f}, p50 {s2[len(s2)//2]:.0f}, p95 {s2[int(.95*len(s2))]:.0f}, p99 {s2[int(.99*len(s2))]:.0f}, max {s2[-1]:.0f}; samples above 400 %: {sum(1 for x in s2 if x > 400)}")
def hr(dd, T0):
    h = collections.defaultdict(lambda: collections.defaultdict(list))
    for t, c in dd:
        k = int((t - T0) // 3600)
        if not 0 <= k < 14: continue
        ph = int(t % 300); m = ph % 60
        cls = "b0" if ph < 10 else ("mk" if (m < 10 or m >= 55) else "rest")
        h[k][cls].append(c); h[k]["all"].append(c)
    return h
ha = hr(a, t0); hb = hr(b, u0) if b else None
pr("\nMean CPU % by hour. b0 = first 10 s of the 5 minute mark (deletion starts and the burst tick; in the reference run only the burst), mk = the other minute marks (+/- 5 s), rest = the remaining time.\n")
pr("| hour | this: all | b0 | mk | rest |" + (" ref: all | b0 | mk | rest |" if b else "") + "\n|---|---|---|---|---|" + ("---|---|---|---|" if b else ""))
for k in range(14):
    f = lambda h: " | ".join(f"{st.mean(h[k][c]):.0f}" for c in ("all", "b0", "mk", "rest"))
    pr(f"| {k} | {f(ha)} |" + (f" {f(hb)} |" if b else ""))
pr("\n### 2. Client latency by minute of the 5 minute cycle (request-weighted mean of the per-minute percentiles, ms)\n")
def lat(dd, hours=range(14)):
    t0_, t1_ = win(dd); acc = collections.defaultdict(list)
    for r in csv.DictReader(op(f"{dd}/latency-by-minute.csv")):
        if r["op"] not in ("claim", "heartbeat", "result", "start", "renew", "check"): continue
        t = datetime.datetime.strptime(r["minute_utc"], "%Y-%m-%dT%H:%M").replace(tzinfo=datetime.timezone.utc).timestamp()
        if not t0_ <= t < t1_ or int((t - t0_) // 3600) not in hours: continue
        acc[(r["op"], int(t // 60) % 5)].append((int(r["n"]), float(r["p95_ms"]), float(r["p99_ms"]), float(r["max_ms"])))
    return acc
def tab(acc, label):
    pr(f"{label}\n\n| op | minute%5 | p95 | p99 | mean of per-minute max | worst max | minutes with max >= 300 ms |\n|---|---|---|---|---|---|---|")
    for o in ("claim", "heartbeat", "result", "start"):
        for m in range(5):
            v = acc[(o, m)]; n = sum(x[0] for x in v)
            pr(f"| {o} | {m} | {sum(x[0]*x[1] for x in v)/n:.0f} | {sum(x[0]*x[2] for x in v)/n:.0f} | {st.mean(x[3] for x in v):.0f} | {max(x[3] for x in v):.0f} | {sum(1 for x in v if x[3] >= 300)} of {len(v)} |")
tab(lat(d), "this run (minute%5 = 0 holds the deletion and the burst tick)")
if ref: pr(""); tab(lat(ref), "reference run, all hours (no deletion)")
pr("\n### 3. R5 and statement time, from the last pg_stat_statements snapshot inside the window (toplevel; the gate in summary.md reads the end of the run, 720.3 ms for the harness counter instead of the 723.6 ms of this snapshot)\n")
HARN = re.compile(r"^SELECT \(SELECT count\(\*\) FROM cronhub\.job_executions WHERE created_at < now\(\) - interval|^SELECT count\(\*\), (\$1|coalesce\(extract\(\$1 FROM now\(\)-min)|pgstatindex|pgstattuple|pg_total_relation_size\(s\.relid\)|pg_database_size|json_build_object|pg_stat_bgwriter|pg_stat_io|pg_stat_wal|pg_stat_statements", re.S)
COLL = re.compile(r"^SELECT \(SELECT count\(\*\) FROM cronhub\.job_executions WHERE created_at < now\(\) - interval")
RET = re.compile(r"DELETE FROM cronhub\.(execution_attempts|execution_targets|job_executions|execution_events|attempt_results|online_claims|attempt_log_chunks|attempt_lease_renewals) WHERE|SELECT c\.id, c\.created_at, \(SELECT count\(\*\) FROM cronhub\.execution_targets|SELECT id FROM cronhub\.execution_(attempts WHERE target_id|targets WHERE execution_id) = ANY")
t0_, t1_ = win(d); last = {}; tend = None
for l in op(f"{d}/samples.jsonl"):
    if '"k":"pgss"' not in l: continue
    o = json.loads(l)
    if o["t"] > t1_ or not o["r"]["top"]: continue
    if o["t"] != tend: tend = o["t"]; last = {}
    last[(o["r"]["q"], o["r"]["u"])] = o["r"]
W = tend - t0_
rs = sorted(last.values(), key=lambda r: -(r["tp"] + r["te"]))
def top8(rows):
    t = rows[:8]; return t, max(t, key=lambda r: r["te"] / max(r["calls"], 1))
for lab, rows in (("all statements", rs), ("without the harness' own statements", [r for r in rs if not HARN.search(r["qt"].strip())])):
    t, w = top8(rows)
    pr(f"- top 8 by total time, {lab}: worst mean {w['te']/max(w['calls'],1):.1f} ms execution ({w['qt'][:70].replace(chr(10), ' ')}...); the 8: " + "; ".join(f"{r['te']/max(r['calls'],1):.2f} ms x {r['calls']}" for r in t))
tot = sum(r["tp"] + r["te"] for r in rs) / 1000
cores = lambda f: sum(r["tp"] + r["te"] for r in rs if f(r["qt"].strip())) / 1000 / W
pr(f"\nstatement time over {W:.0f} s: all toplevel {tot:.0f} s = {tot/W:.3f} cores (the container used about 0.59-0.60); retention (candidate select, DELETEs, child id reads) {cores(lambda q: bool(RET.search(q))):.3f} cores; harness counter {cores(lambda q: bool(COLL.search(q))):.3f}; all harness statements {cores(lambda q: bool(HARN.search(q))):.3f}.")
pr("Statement time is wall time inside the executor: it contains I/O waits and lock waits, and it leaves out parallel workers, so it is neither a lower nor an upper bound of CPU time.")
