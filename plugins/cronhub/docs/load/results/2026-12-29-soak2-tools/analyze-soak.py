#!/usr/bin/env python3
"""analyze-soak.py RESULTDIR: per-hour table and trend slopes of a soak run (writes RESULTDIR/soak-analysis.md and soak-hourly.csv).
Hours are measured hours: hour k is [measure_from + k h, measure_from + (k+1) h) of summary.json (env HOURLEN seconds overrides 3600, for the dry run).
Inputs (all written by run.sh): latency-by-minute.csv, ledger-by-minute.csv, soak-metrics.jsonl, soak-activity.jsonl, soak-relations.csv,
soak-rowcounts.csv, soak-corejobs.csv, soak-containers.csv, samples.jsonl(.gz) (cgroup CPU of the DB), resources.csv, renewals.csv, hostload.log.
Method notes (also in the report): hourly latency percentiles are the request-weighted mean of the per-minute percentiles of each operation
(an approximation; the per-minute values are in latency-by-minute.csv), classes are the loadgen's (burst = the minute of a 5-minute tick and the next).
Trend = least squares over the per-minute series of the measured window; verdict thresholds are in verdict()."""
import csv, gzip, json, math, os, sys, datetime, collections, statistics
d = sys.argv[1].rstrip("/")
HL = int(os.environ.get("HOURLEN", "3600"))
S = json.load(open(f"{d}/summary.json"))
iso = lambda s: datetime.datetime.fromisoformat(s.replace("Z", "+00:00")).timestamp()
T0, T1 = iso(S["measure_from"]), iso(S["measure_to"])
NH = int(math.ceil((T1 - T0) / HL))
def hr(t): return int((t - T0) // HL) if T0 <= t < T1 else None
def opn(name):
    p = f"{d}/{name}"
    if os.path.exists(p): return open(p)
    if os.path.exists(p + ".gz"): return gzip.open(p + ".gz", "rt")
    return None
def rows(name):
    f = opn(name)
    return list(csv.DictReader(f)) if f else []
def parse_min(s): return datetime.datetime.strptime(s, "%Y-%m-%dT%H:%M").replace(tzinfo=datetime.timezone.utc).timestamp()
MACH = ("claim", "heartbeat", "start", "renew", "check", "result")
out = []
def P(*a): out.append(" ".join(str(x) for x in a))
H = [dict(h=h) for h in range(NH)]
def fmt(v, nd=0):
    return "-" if v is None else (f"{v:.{nd}f}" if isinstance(v, float) else str(v))

# ---- client latency / errors per hour
lat = collections.defaultdict(lambda: collections.defaultdict(lambda: [0.0, 0.0, 0.0]))  # (h,class) -> sums: n, n*p95, n*p99
worst99 = collections.defaultdict(float); tot = collections.defaultdict(lambda: collections.Counter())
for r in rows("latency-by-minute.csv"):
    t = parse_min(r["minute_utc"]); h = hr(t)
    if h is None: continue
    op = r["op"]
    if op.startswith("ui_"):
        tot[h]["ui_n"] += int(r["n"]); tot[h]["ui_err"] += int(r["transport_errors"]) + int(r["s4xx"]) + int(r["s5xx"])
        continue
    if op not in MACH: continue
    cls = "burst" if (int(t) // 60) % 5 in (0, 1) else "normal"
    n = int(r["n"]); ok = n - int(r["transport_errors"])
    a = lat[(h, cls)][op]
    a[0] += ok; a[1] += ok * float(r["p95_ms"]); a[2] += ok * float(r["p99_ms"])
    worst99[h] = max(worst99[h], float(r["p99_ms"]))
    c = tot[h]; c["n"] += n; c["transport"] += int(r["transport_errors"]); c["s5xx"] += int(r["s5xx"]); c["c401_403"] += int(r["c401"]) + int(r["c403"]); c["c429"] += int(r["c429"]); c["c503"] += int(r["c503"]); c["s4xx"] += int(r["s4xx"])
    if cls != "normal" or True: c["n_" + cls] += n
def wmean(h, cls, k):
    num = sum(v[k] for v in lat[(h, cls)].values()); den = sum(v[0] for v in lat[(h, cls)].values())
    return num / den if den else None
for x in H:
    h = x["h"]; c = tot[h]
    x.update(req=c["n"], rps=c["n"] / HL, p95n=wmean(h, "normal", 1), p99n=wmean(h, "normal", 2), p95b=wmean(h, "burst", 1), p99b=wmean(h, "burst", 2), worst99=worst99[h] or None,
             s5xx=c["s5xx"], transport=c["transport"], c401_403=c["c401_403"], c429=c["c429"], c503=c["c503"], s4xx=c["s4xx"], ui_err=c["ui_err"], ui_n=c["ui_n"])

# ---- D2 / D1 per hour (fast hosts, scheduled minute)
led = collections.defaultdict(lambda: collections.Counter()); delays = collections.defaultdict(list)
for r in rows("ledger-by-minute.csv"):
    t = parse_min(r["minute_utc"]); h = hr(t)
    if h is None: continue
    led[h]["exp"] += int(r["fast_attempts"]); led[h]["ok"] += int(r["claimed_or_run"]); led[h]["missed"] += int(r["missed"]); led[h]["skip"] += int(r["skipped_overlap"])
    if (int(t) // 60) % 5 == 0 and float(r["max_claim_delay_s"]) > 0: delays[h].append(float(r["max_claim_delay_s"]))
for x in H:
    h = x["h"]; l = led[h]
    x.update(d2=(100.0 * l["ok"] / l["exp"]) if l["exp"] else None, d2_exp=l["exp"], d2_missed=l["missed"], d2_skip=l["skip"],
             d1_max=max(delays[h]) if delays[h] else None, d1_p50=statistics.median(delays[h]) if delays[h] else None)

# ---- DB CPU (cgroup) per hour -> R3 and DB ms per request
cpu = []
f = opn("samples.jsonl")
if f:
    for l in f:
        if '"k":"cpu"' in l:
            o = json.loads(l); cpu.append((o["t"], o["cg_usage_s"], o["throttled_s"]))
def cg_at(t):
    best = None
    for a in cpu:
        if a[0] <= t: best = a
        else: break
    return best
for x in H:
    a, b = cg_at(T0 + x["h"] * HL), cg_at(T0 + (x["h"] + 1) * HL)
    if a and b and b[0] > a[0]:
        cores = (b[1] - a[1]) / (b[0] - a[0]); x["db_cores"] = cores; x["db_ms_per_req"] = cores * 1000 / x["rps"] if x["rps"] else None; x["db_throttled_s"] = b[2] - a[2]
    else: x["db_cores"] = x["db_ms_per_req"] = x["db_throttled_s"] = None

# ---- replica series from soak-metrics (per minute, per replica)
series = collections.defaultdict(list)
restarts = []
f = opn("soak-metrics.jsonl")
errs = 0
if f:
    for l in f:
        o = json.loads(l)
        if "s" not in o: errs += 1; continue
        for k, v in o["s"].items(): series[(o["svc"], k)].append((o["t"], v, o["mx"].get(k, v)))
KEYS = {"rss": "process_resident_memory_bytes", "gor": "go_goroutines", "fds": "process_open_fds", "heap": "go_memstats_heap_inuse_bytes", "objs": "go_memstats_heap_objects",
        "thr": "go_threads", "sys": "go_memstats_sys_bytes"}
def agg(svc, key, h, fn, idx=1):
    v = [a[idx] for a in series.get((svc, key), []) if hr(a[0]) == h]
    return fn(v) if v else None
for x in H:
    for svc in ("webkit", "webkit2"):
        for nm, k in KEYS.items():
            x[f"{nm}_{svc}_mean"] = agg(svc, k, x["h"], statistics.fmean); x[f"{nm}_{svc}_max"] = agg(svc, k, x["h"], max, 2)
    # plugin pool: acquired (max, sum of replicas), pool waits (delta of the counter, both replicas)
    for nm, k in (("acq", 'webkit_db_pool_acquired_conns{plugin="cronhub"}'), ("inflight", 'webkit_plugin_inflight{plugin="cronhub"}')):
        mx = {}
        for svc in ("webkit", "webkit2"):
            for a in series.get((svc, k), []):
                if hr(a[0]) == x["h"]: mx[a[0]] = mx.get(a[0], 0) + a[2]
        x[f"{nm}_max"] = max(mx.values()) if mx else None
    for nm, k in (("poolwaits", 'webkit_db_pool_wait_count_total{plugin="cronhub"}'), ("poolwait_s", 'webkit_db_pool_wait_duration_seconds_total{plugin="cronhub"}'),
                  ("rejected", 'webkit_plugin_rejected_total{plugin="cronhub",reason="concurrency"}')):
        tot_d = 0.0; seen = False
        for svc in ("webkit", "webkit2"):
            pts = [a for a in series.get((svc, k), []) if T0 + x["h"] * HL - 60 <= a[0] < T0 + (x["h"] + 1) * HL]
            for p, q in zip(pts, pts[1:]):
                tot_d += q[1] - p[1] if q[1] >= p[1] else q[1]; seen = True
        x[nm] = tot_d if seen else None
    ap = [a[2] for svc in ("webkit", "webkit2") for a in series.get((svc, "webkit_audit_plugin_pending"), []) if hr(a[0]) == x["h"]]
    x["audit_pending_max"] = max(ap) if ap else None

# ---- PG activity per hour
act = collections.defaultdict(lambda: collections.defaultdict(list))
dbsize = {}
for l in (opn("soak-activity.jsonl") or []):
    o = json.loads(l); h = hr(o["t"])
    if h is None: continue
    tc, byu = 0, collections.Counter()
    for r in o["rows"]:
        if r["k"] == "conn": tc += r["n"]; byu[r["u"]] += r["n"]
        elif r["k"] == "xact": act[h]["idle_xact"].append(r["idle_in_xact"]); act[h]["oldest_xact"].append(r["oldest_xact_s"]); act[h]["lockw"].append(r["lock_waiters"])
        elif r["k"] == "db": dbsize[(o["t"])] = r["size"]; act[h]["deadlocks"].append(r["deadlocks"]); act[h]["tempb"].append(r["temp_bytes"])
        elif r["k"] == "audit_pending": act[h]["auditp"].append(r["n"])
        elif r["k"] == "proofs": act[h]["proofs"].append(r["n"]); act[h]["proofs_old"].append(r["oldest_expired_s"])
    act[h]["conns"].append(tc); act[h]["cron_conns"].append(byu.get("webkit_plugin_cronhub", 0))
for x in H:
    a = act[x["h"]]
    x.update(conns_max=max(a["conns"]) if a["conns"] else None, conns_mean=statistics.fmean(a["conns"]) if a["conns"] else None, cron_conns_max=max(a["cron_conns"]) if a["cron_conns"] else None,
             idle_xact_max=max(a["idle_xact"]) if a["idle_xact"] else None, oldest_xact_max=max(a["oldest_xact"]) if a["oldest_xact"] else None, lockw_max=max(a["lockw"]) if a["lockw"] else None,
             deadlocks=a["deadlocks"][-1] if a["deadlocks"] else None, proofs_max=max(a["proofs"]) if a["proofs"] else None, proofs_old_max=max(a["proofs_old"]) if a["proofs_old"] else None)
    ts = [t for t in dbsize if hr(t) == x["h"]]
    x["db_size_mb"] = dbsize[max(ts)] / 1048576 if ts else None

# ---- core jobs (dispatch / incidents / archive_reconcile)
cj = collections.defaultdict(lambda: collections.defaultdict(list)); cjn = collections.Counter()
for r in rows("soak-corejobs.csv"):
    try: t = datetime.datetime.fromisoformat(r["finished_at"].replace("+00", "+00:00")).timestamp()
    except Exception: continue
    h = hr(t)
    if h is None: continue
    cj[(h, r["name"])]["dur"].append(float(r["duration_ms"] or 0)); cj[(h, r["name"])]["q"].append(float(r["queue_delay_ms"] or 0)); cjn[(h, r["name"], r["status"])] += 1
def q(v, p):
    if not v: return None
    v = sorted(v); return v[min(len(v) - 1, int(p * len(v)))]
for x in H:
    for nm in ("dispatch", "incidents", "archive_reconcile"):
        c = cj.get((x["h"], "cronhub." + nm))
        x[f"{nm}_n"] = len(c["dur"]) if c else 0
        x[f"{nm}_p50"] = q(c["dur"], .5) if c else None; x[f"{nm}_p95"] = q(c["dur"], .95) if c else None; x[f"{nm}_max"] = max(c["dur"]) if c else None
        x[f"{nm}_qp95"] = q(c["q"], .95) if c else None
        x[f"{nm}_notok"] = sum(v for (h, n, st), v in cjn.items() if h == x["h"] and n == "cronhub." + nm and st != "succeeded")

# ---- relation sizes / dead tuples per hour (end of hour) and per table series
rel = collections.defaultdict(list)   # table -> [(t, total, live, dead, av, aa)]
for r in rows("soak-relations.csv"):
    rel[r["schema"] + "." + r["rel"]].append((int(r["t"]), int(r["total_bytes"]), int(r["live"]), int(r["dead"]), int(r["autovacuum"]), int(r["autoanalyze"]), int(r["heap_bytes"]), int(r["index_bytes"])))

# ---- host load
hl = []
for l in (opn("hostload.log") or []):
    try:
        t = int(l.split()[0]); ld = float(l.split("load=")[1].split()[0]); hl.append((t, ld))
    except Exception: pass
for x in H:
    v = [ld for t, ld in hl if hr(t) == x["h"]]
    x["load1_mean"] = statistics.fmean(v) if v else None; x["load1_max"] = max(v) if v else None

# ---- per-hour markdown tables
def tbl(title, cols):
    P(f"\n### {title}\n")
    P("| hour | " + " | ".join(c[0] for c in cols) + " |"); P("|---|" + "---|" * len(cols))
    for x in H: P(f"| {x['h']} | " + " | ".join(fmt(x.get(k), nd) if not callable(k) else fmt(k(x), nd) for _, k, nd in cols) + " |")
P(f"# Soak analysis: {S['label']} ({S['hosts']} hosts, window {S['measure_from']} .. {S['measure_to']}, {NH} measured hour(s) of {HL} s)")
tbl("Load, latency and gates per hour", [("requests", "req", 0), ("req/s", "rps", 1), ("p95 normal ms", "p95n", 1), ("p99 normal ms", "p99n", 1), ("p95 burst ms", "p95b", 1), ("p99 burst ms", "p99b", 1), ("worst-minute p99 ms", "worst99", 0),
    ("D5 5xx", "s5xx", 0), ("transport/timeouts", "transport", 0), ("D6 401/403", "c401_403", 0), ("429", "c429", 0), ("UI errors", "ui_err", 0), ("D2 % (fast)", "d2", 2), ("D1 burst last claim p50 s", "d1_p50", 1), ("D1 max s", "d1_max", 1)])
tbl("PostgreSQL per hour", [("DB cores (R3 = x100 %)", "db_cores", 2), ("DB ms/request", "db_ms_per_req", 2), ("throttled s", "db_throttled_s", 1), ("conns mean", "conns_mean", 1), ("conns max", "conns_max", 0), ("plugin conns max", "cron_conns_max", 0), ("idle in xact max", "idle_xact_max", 0), ("oldest xact s max", "oldest_xact_max", 1), ("lock waiters max", "lockw_max", 0), ("DB size MB (end)", "db_size_mb", 0), ("machine_tx_proofs max", "proofs_max", 0), ("deadlocks (cum.)", "deadlocks", 0)])
tbl("Replica webkit (RSS MiB, goroutines, FDs, heap in use MiB), hourly mean and max", [("RSS mean", lambda x: (x.get("rss_webkit_mean") or 0) / 1048576 or None, 1), ("RSS max", lambda x: (x.get("rss_webkit_max") or 0) / 1048576 or None, 1), ("goroutines mean", "gor_webkit_mean", 0), ("goroutines max", "gor_webkit_max", 0), ("FDs mean", "fds_webkit_mean", 0), ("FDs max", "fds_webkit_max", 0), ("heap MB mean", lambda x: (x.get("heap_webkit_mean") or 0) / 1048576 or None, 1), ("heap objects mean", "objs_webkit_mean", 0), ("threads", "thr_webkit_max", 0)])
tbl("Replica webkit2", [("RSS mean", lambda x: (x.get("rss_webkit2_mean") or 0) / 1048576 or None, 1), ("RSS max", lambda x: (x.get("rss_webkit2_max") or 0) / 1048576 or None, 1), ("goroutines mean", "gor_webkit2_mean", 0), ("goroutines max", "gor_webkit2_max", 0), ("FDs mean", "fds_webkit2_mean", 0), ("FDs max", "fds_webkit2_max", 0), ("heap MB mean", lambda x: (x.get("heap_webkit2_mean") or 0) / 1048576 or None, 1), ("heap objects mean", "objs_webkit2_mean", 0), ("threads", "thr_webkit2_max", 0)])
tbl("Plugin pool and queues per hour (both replicas)", [("acquired max (of 16)", "acq_max", 0), ("in-flight max", "inflight_max", 0), ("pool waits", "poolwaits", 0), ("pool wait s", "poolwait_s", 2), ("concurrency rejections", "rejected", 0), ("audit pending max", "audit_pending_max", 0)])
tbl("Scheduled core jobs per hour (duration ms of the job run; queue delay = started - run_at)", [("dispatch n", "dispatch_n", 0), ("dispatch p50", "dispatch_p50", 0), ("dispatch p95", "dispatch_p95", 0), ("dispatch max", "dispatch_max", 0), ("dispatch queue p95", "dispatch_qp95", 0), ("dispatch not ok", "dispatch_notok", 0),
    ("incidents n", "incidents_n", 0), ("incidents p50", "incidents_p50", 0), ("incidents p95", "incidents_p95", 0), ("incidents max", "incidents_max", 0), ("incidents queue p95", "incidents_qp95", 0), ("incidents not ok", "incidents_notok", 0)])
tbl("Host", [("load1 mean", "load1_mean", 1), ("load1 max", "load1_max", 1)])

# ---- trends
def ols(pts):
    n = len(pts)
    if n < 3: return None
    mx = sum(p[0] for p in pts) / n; my = sum(p[1] for p in pts) / n
    sxx = sum((p[0] - mx) ** 2 for p in pts); sxy = sum((p[0] - mx) * (p[1] - my) for p in pts); syy = sum((p[1] - my) ** 2 for p in pts)
    if sxx == 0: return None
    b = sxy / sxx; r2 = (sxy * sxy / (sxx * syy)) if syy else 0.0
    return b, my - b * mx, r2, my
def trend(label, pts, unit, scale=1.0, skip_min=30):
    """pts: [(t, v)] -> row: first-hour mean, last-hour mean, slope per hour, R2, change over 7 d, verdict"""
    pts = [((t - T0) / 3600.0, v * scale) for t, v in pts if T0 + skip_min * 60 <= t < T1]
    f = ols(pts)
    if not f: return None
    b, a, r2, m = f
    first = statistics.fmean([v for t, v in pts if t < 1.5] or [m]); last = statistics.fmean([v for t, v in pts if t >= (pts[-1][0] - 1.5)] or [m])
    span = pts[-1][0] - pts[0][0]
    d7 = b * 168
    # growing: the fitted rise over the measured span exceeds 10 % of the mean AND R2 >= 0.5 (a drifting, not noisy, series); the 7 d value is the straight-line extrapolation only
    rel_span = abs(b * span) / abs(m) if m else (0 if b == 0 else 1)
    verdict = "growing" if (rel_span > 0.10 and r2 >= 0.5 and b > 0) else ("shrinking" if (rel_span > 0.10 and r2 >= 0.5 and b < 0) else "flat/bounded")
    return (label, unit, first, last, b, r2, d7, verdict)
TR = []
for svc in ("webkit", "webkit2"):
    for nm, k, sc, u in (("RSS", "process_resident_memory_bytes", 1 / 1048576, "MiB"), ("heap in use", "go_memstats_heap_inuse_bytes", 1 / 1048576, "MiB"), ("goroutines", "go_goroutines", 1, ""), ("open FDs", "process_open_fds", 1, ""), ("threads", "go_threads", 1, ""), ("heap objects", "go_memstats_heap_objects", 1e-3, "k")):
        r = trend(f"{svc} {nm}", [(a[0], a[1]) for a in series.get((svc, k), [])], u, sc)
        if r: TR.append(r)
# per-minute DB connections, db size, host-visible plugin conns
conn_pts = []; size_pts = []
for l in (opn("soak-activity.jsonl") or []):
    o = json.loads(l)
    tc = sum(r["n"] for r in o["rows"] if r["k"] == "conn"); conn_pts.append((o["t"], tc))
    for r in o["rows"]:
        if r["k"] == "db": size_pts.append((o["t"], r["size"]))
for label, pts, u, sc in (("PostgreSQL client connections", conn_pts, "", 1), ("database size", size_pts, "MiB", 1 / 1048576)):
    r = trend(label, pts, u, sc)
    if r: TR.append(r)
# hourly series
def hs(label, key, unit, sc=1.0):
    pts = [(T0 + (x["h"] + 0.5) * HL, x[key]) for x in H if x.get(key) is not None]
    r = trend(label, pts, unit, sc, skip_min=0)
    if r: TR.append(r)
hs("machine p95 normal (hourly)", "p95n", "ms"); hs("machine p99 normal (hourly)", "p99n", "ms"); hs("machine p95 burst (hourly)", "p95b", "ms"); hs("machine p99 burst (hourly)", "p99b", "ms")
hs("DB cores", "db_cores", "cores"); hs("DB ms per request", "db_ms_per_req", "ms"); hs("D1 last claim p50", "d1_p50", "s")
for nm in ("dispatch", "incidents"): hs(f"{nm} job duration p95", f"{nm}_p95", "ms"); hs(f"{nm} job duration p50", f"{nm}_p50", "ms")
P("\n### Resource and latency trends (least squares over the measured window, first 30 minutes excluded for per-minute series)\n")
P("| series | unit | first-hours mean | last-hour mean | slope per hour | R2 | change over 7 d (straight line) | verdict |\n|---|---|---|---|---|---|---|---|")
for (label, u, first, last, b, r2, d7, v) in TR: P(f"| {label} | {u} | {first:.2f} | {last:.2f} | {b:+.4f} | {r2:.2f} | {d7:+.1f} | {v} |")
# ---- table growth
P("\n### Relation growth (pg_total_relation_size from soak-relations.csv, per minute)\n")
P("| relation | MB at start | MB at end | growth MB/h (OLS) | 7 d at this rate MB | live tuples end | dead tuples max | dead % of (live+dead) max | autovacuum runs | autoanalyze runs |\n|---|---|---|---|---|---|---|---|---|---|")
for name, pts in sorted(rel.items(), key=lambda kv: -kv[1][-1][1]):
    pp = [(p[0], p[1] / 1048576) for p in pts if T0 <= p[0] < T1] or [(p[0], p[1] / 1048576) for p in pts]
    f = ols([((t - T0) / 3600, v) for t, v in pp]) if len(pp) > 2 else None
    if pts[-1][1] < 1 << 20 and not (f and f[0] > 0.05): continue
    dead = max(p[3] for p in pts); live = pts[-1][2]
    P(f"| {name} | {pp[0][1]:.1f} | {pp[-1][1]:.1f} | {(f[0] if f else 0):+.2f} | {(f[0] * 168 if f else 0):+.0f} | {live} | {dead} | {100 * max((p[3] / (p[2] + p[3]) if (p[2] + p[3]) else 0) for p in pts):.1f} | {pts[-1][4] - pts[0][4]} | {pts[-1][5] - pts[0][5]} |")
# ---- row counts
rc = collections.defaultdict(list)
for r in rows("soak-rowcounts.csv"): rc[r["what"]].append((int(r["t"]), int(r["n"]), float(r["oldest_age_s"])))
P("\n### Row counts (every 10 minutes) and age of the oldest row where measured\n")
P("| table | first n | last n | rows per hour (OLS) | oldest row age at end (h) |\n|---|---|---|---|---|")
for name, pts in rc.items():
    pp = [(t, n) for t, n, a in pts if t >= T0 - 600 and t < T1 + 600]
    f = ols([((t - T0) / 3600, n) for t, n in pp]) if len(pp) > 2 else None
    P(f"| {name} | {pts[0][1]} | {pts[-1][1]} | {(f[0] if f else 0):+.0f} | {pts[-1][2] / 3600:.2f} |")
# ---- renewals
ren = rows("renewals.csv")
P(f"\n### Credential renewals: {sum(1 for r in ren if r['success'] == 'true')} succeeded, {sum(1 for r in ren if r['success'] != 'true')} failed")
if ren:
    ok = [r for r in ren if r["success"] == "true"]
    P(f"- first {ren[0]['at_utc']}, last {ren[-1]['at_utc']}; success ms p50 {q([float(r['ms']) for r in ok], .5)}, p95 {q([float(r['ms']) for r in ok], .95)}, max {max([float(r['ms']) for r in ok] or [0])}")
    c = collections.Counter((r["status"], r["code"]) for r in ren if r["success"] != "true")
    P(f"- failures by (status, code): {dict(c)}")
open(f"{d}/soak-analysis.md", "w").write("\n".join(out) + "\n")
keys = sorted({k for x in H for k in x})
with open(f"{d}/soak-hourly.csv", "w", newline="") as f:
    w = csv.DictWriter(f, fieldnames=keys); w.writeheader()
    for x in H: w.writerow({k: ("" if x.get(k) is None else (round(x[k], 3) if isinstance(x[k], float) else x[k])) for k in keys})
print(f"wrote {d}/soak-analysis.md ({len(out)} lines)")
