#!/usr/bin/env python3
"""analyze.py RESULTDIR -> writes RESULTDIR/analysis.txt (derived numbers for the measured window of summary.json)."""
import gzip, os
import json, sys, collections, datetime
def _open(p):
    return gzip.open(p + ".gz", "rt") if not os.path.exists(p) else open(p)
d = sys.argv[1]
S = json.load(open(f"{d}/summary.json"))
def ts(s): return datetime.datetime.fromisoformat(s).timestamp()
t_from, t_to = ts(S["measure_from"]), ts(S["measure_to"])
W = t_to - t_from
rows = [json.loads(l) for l in _open(f"{d}/samples.jsonl")]
out = []
def P(*a): out.append(" ".join(str(x) for x in a))

P(f"# {S['label']}: {S['hosts']} hosts, poll {S['poll_seconds']}, window {S['measure_from']} .. {S['measure_to']} ({W:.0f} s)")
# requests in the window
ops = collections.Counter()
for op, classes in S["latency_by_op_and_class"].items():
    if op.startswith("ui_"): continue
    ops[op] += sum(c.get("n", 0) for c in classes.values())
total_req = sum(ops.values())
P("requests in window by op:", dict(ops), "total", total_req, f"= {total_req / W:.1f} req/s")

BY = collections.defaultdict(lambda: collections.defaultdict(list))
for r in rows: BY[r["k"]][r["t"]].append(r)
def at(kind, t, before):
    ts_ = sorted(x for x in BY[kind] if (x <= t if before else x >= t))
    if not ts_: return []
    return BY[kind][ts_[-1] if before else ts_[0]]
def snaps(kind):
    return [r for r in rows if r["k"] == kind]
def nearest(kind, t, before=True):
    c = at(kind, t, before)
    return c[0] if c else None
def span(kind):
    a, b = nearest(kind, t_from, True), nearest(kind, t_to, False)
    return a, b

# ---- CPU
cpu = [r for r in rows if r["k"] == "cpu" and t_from <= r["t"] <= t_to]
if len(cpu) > 1:
    a, b = cpu[0], cpu[-1]
    dt = b["t"] - a["t"]
    cg = (b["cg_usage_s"] - a["cg_usage_s"]) / dt
    P(f"\n## CPU of the DB container (cgroup cpu.stat, {len(cpu)} samples, {dt:.0f} s): {cg:.2f} cores (user {(b['cg_user_s']-a['cg_user_s'])/dt:.2f}, sys {(b['cg_sys_s']-a['cg_sys_s'])/dt:.2f}), throttled {(b['throttled_s']-a['throttled_s']):.1f} s")
    cats = collections.Counter(); sub = collections.Counter()
    for r in cpu[1:]:
        for k, v in r["cats"].items():
            (sub if k.startswith("cb:") else cats)[k] += v
    tracked = sum(cats.values()) / dt
    for k, v in cats.most_common(): P(f"  {k:22s} {v/dt:6.2f} cores")
    for k, v in sub.most_common(): P(f"    client backend while {k[3:]:10s} {v/dt:6.2f}")
    P(f"  tracked (live processes at sample) {tracked:.2f}; untracked = exited processes (short-lived backends/execs) {cg - tracked:.2f} cores")
    P(f"  avg processes {sum(r['nproc'] for r in cpu)/len(cpu):.1f}, new client backends seen per 5 s sample {sum(r['new_cb'] for r in cpu)/len(cpu):.2f}; host load1 start/end {a['load'][0]} {b['load'][0]}")

# ---- cumulative stats deltas
def delta_obj(kind, keys):
    a, b = span(kind)
    if not a or not b: return None
    return {k: (b["r"].get(k) or 0) - (a["r"].get(k) or 0) for k in keys}, b["t"] - a["t"]
a, b = span("db")
if a and b:
    dt = b["t"] - a["t"]
    ks = ["xact_commit", "xact_rollback", "blks_read", "blks_hit", "tup_returned", "tup_fetched", "tup_inserted", "tup_updated", "tup_deleted", "temp_files", "temp_bytes", "deadlocks", "sessions", "sessions_abandoned", "sessions_fatal", "sessions_killed"]
    P(f"\n## pg_stat_database (webkit) over {dt:.0f} s")
    for k in ks: P(f"  {k:20s} {b['r'][k]-a['r'][k]:>12}  ({(b['r'][k]-a['r'][k])/dt:.1f}/s)")
    for k in ["session_time", "active_time", "idle_in_transaction_time"]:
        P(f"  {k:26s} {(b['r'][k]-a['r'][k])/1000:.1f} s = {(b['r'][k]-a['r'][k])/1000/dt:.2f} sessions-equivalent")
    xc = b["r"]["xact_commit"] - a["r"]["xact_commit"]
    if total_req: P(f"  commits per HTTP request: {xc/total_req:.2f}; sessions per request {(b['r']['sessions']-a['r']['sessions'])/total_req:.4f}")
a, b = span("wal")
if a and b:
    dt = b["t"] - a["t"]
    P(f"\n## pg_stat_wal over {dt:.0f} s")
    for k in ["wal_records", "wal_fpi", "wal_bytes", "wal_buffers_full", "wal_write", "wal_sync", "wal_write_time", "wal_sync_time"]:
        v = b["r"][k] - a["r"][k]; P(f"  {k:18s} {v:>14.0f} ({v/dt:.1f}/s)")
    if total_req: P(f"  WAL bytes per request {(b['r']['wal_bytes']-a['r']['wal_bytes'])/total_req:.0f}; records per request {(b['r']['wal_records']-a['r']['wal_records'])/total_req:.1f}; fsyncs per request {(b['r']['wal_sync']-a['r']['wal_sync'])/total_req:.2f}")
a, b = span("bgw")
if a and b:
    P("\n## bgwriter/checkpointer deltas")
    for k in b["r"]:
        if isinstance(b["r"][k], (int, float)) and k != "stats_reset": P(f"  {k:24s} {b['r'][k]-a['r'][k]:.0f}")
# io
ioa = {(r["r"]["backend_type"], r["r"]["object"], r["r"]["context"]): r for r in at("io", t_from, True)}
iob = {(r["r"]["backend_type"], r["r"]["object"], r["r"]["context"]): r for r in at("io", t_to, False)}
P("\n## pg_stat_io deltas (backend_type/object/context: writes, write_time ms, extends, fsyncs, fsync_time ms, reads, read_time ms), nonzero only")
for k in sorted(iob):
    x = iob[k]["r"]; y = ioa.get(k, {"r": {}})["r"]
    def dl(n): return (x.get(n) or 0) - (y.get(n) or 0)
    v = [dl(n) for n in ("writes", "write_time", "extends", "fsyncs", "fsync_time", "reads", "read_time")]
    if any(v): P(f"  {k[0]:18s} {k[1]:9s} {k[2]:9s}", " ".join(f"{n}={x_:.0f}" for n, x_ in zip(("w", "wt", "ext", "fs", "fst", "r", "rt"), v)))
# tables
ta = {(r["r"]["s"], r["r"]["t"]): r["r"] for r in at("tbl", t_from, True)}
tb = {(r["r"]["s"], r["r"]["t"]): r["r"] for r in at("tbl", t_to, False)}
P("\n## user tables, deltas over the window (ins/upd/del/hot, autovacuum/autoanalyze runs, live/dead at end), sorted by writes")
tw = []
for k, x in tb.items():
    y = ta.get(k, {})
    g = lambda n: (x.get(n) or 0) - (y.get(n) or 0)
    tw.append((g("ins") + g("upd") + g("del"), k, g("ins"), g("upd"), g("del"), g("hot"), g("av"), g("aa"), x["live"], x["dead"]))
tw.sort(reverse=True)
for w, k, i, u, de, h, av, aa, lv, dd in tw[:25]:
    per = f"  per req {w/total_req:.3f}" if total_req else ""
    P(f"  {k[0]+'.'+k[1]:42s} ins={i:7d} upd={u:7d} del={de:7d} hot={h:7d} av={av:3d} aa={aa:3d} live={lv} dead={dd}{per}")
P(f"  total autovacuum runs {sum(t[6] for t in tw)}, autoanalyze {sum(t[7] for t in tw)}")
# pgss
pa = {}  # the loadgen resets pg_stat_statements at the start of the measured window: counters of the last snapshot inside the window are the window
pb = {(r["r"]["q"], r["r"]["top"], r["r"]["u"]): r["r"] for r in at("pgss", t_to, True)}
tp_end = (at("pgss", t_to, True) or [{"t": t_to}])[0]["t"]
Wp = tp_end - t_from
P(f"\n(pg_stat_statements: last snapshot inside the window at +{Wp:.0f} s; its counters cover the window up to then; request counts scaled to the same span: {total_req*Wp/W:.0f})")
total_req_all = total_req
total_req = total_req * Wp / W
items = []
for k, x in pb.items():
    y = pa.get(k, {})
    g = lambda n: (x.get(n) or 0) - (y.get(n) or 0)
    items.append(dict(top=x["top"], calls=g("calls"), tp=g("tp") / 1000, te=g("te") / 1000, rows=g("rows"), wr=g("wr"), wb=g("wb"), fpi=g("fpi"), sh=g("sh"), sr=g("sr"), sd=g("sd"), q=x["qt"]))
for toplevel in (True, False):
    sel = [i for i in items if i["top"] == toplevel and i["calls"] > 0]
    tp, te = sum(i["tp"] for i in sel), sum(i["te"] for i in sel)
    P(f"\n## pg_stat_statements, toplevel={toplevel}: planning {tp:.1f} s + execution {te:.1f} s = {tp+te:.1f} s = {(tp+te)/Wp:.2f} cores averaged; calls {sum(i['calls'] for i in sel)}; WAL {sum(i['wb'] for i in sel)/1e6:.1f} MB, records {sum(i['wr'] for i in sel)}")
    sel.sort(key=lambda i: -(i["tp"] + i["te"]))
    P("  calls | plan s | exec s | rows | wal_rec | wal KB | calls/req | query")
    for i in sel[:22 if toplevel else 12]:
        cr = f"{i['calls']/total_req:.2f}" if total_req else "-"
        P(f"  {i['calls']:7d} | {i['tp']:6.1f} | {i['te']:6.1f} | {i['rows']:7d} | {i['wr']:7d} | {i['wb']/1024:7.0f} | {cr:>5} | {i['q'][:110]}")
    if toplevel:
        P("  --- write statements (wal_records>0), by WAL bytes")
        for i in sorted([i for i in sel if i["wr"] > 0], key=lambda i: -i["wb"])[:15]:
            cr = f"{i['calls']/total_req:.3f}" if total_req else "-"
            P(f"  {i['calls']:7d} calls ({cr}/req) wal {i['wb']/1024:7.0f} KB ({i['wb']/max(1,i['calls']):.0f} B/call, {i['wr']/max(1,i['calls']):.1f} rec/call) exec {i['te']:.1f}s | {i['q'][:100]}")
# activity
act = [r for r in rows if r["k"] == "act" and t_from <= r["t"] <= t_to]
times = sorted({r["t"] for r in act})
n = max(1, len(times))
agg = collections.Counter()
for r in act: agg[(r["r"]["bt"], r["r"]["st"], r["r"]["wt"], r["r"]["we"])] += r["r"]["n"]
P(f"\n## pg_stat_activity, mean number of backends per 5 s sample ({n} samples), >=0.05")
for k, v in agg.most_common():
    if v / n >= 0.05: P(f"  {v/n:6.2f}  {k[0]:20s} state={k[1]} wait={k[2]}/{k[3]}")
conn = collections.defaultdict(list)
for t in times:
    tot = collections.Counter()
    for r in act:
        pass
cc = collections.defaultdict(lambda: collections.defaultdict(int))
for r in rows:
    if r["k"] == "conn" and t_from <= r["t"] <= t_to: cc[r["t"]][(r["r"]["user"], r["r"]["app"])] += r["r"]["n"]
if cc:
    keys = {k for v in cc.values() for k in v}
    P("\n## client connections by role/application (mean, max over samples)")
    for k in sorted(keys, key=str):
        vals = [v.get(k, 0) for v in cc.values()]
        P(f"  {str(k):60s} mean {sum(vals)/len(vals):5.1f} max {max(vals)}")
    tot = [sum(v.values()) for v in cc.values()]
    P(f"  total client backends mean {sum(tot)/len(tot):.1f} max {max(tot)}")
open(f"{d}/analysis.txt", "w").write("\n".join(out) + "\n")
print("\n".join(out))
