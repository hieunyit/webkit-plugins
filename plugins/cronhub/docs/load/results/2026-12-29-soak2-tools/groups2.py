#!/usr/bin/env python3
"""groups.py RESULTDIR: groups toplevel pg_stat_statements (counters since the window-start reset, last snapshot in window) into functional groups."""
import gzip, os
import json, sys, re, collections, datetime
def _open(p):
    return gzip.open(p + ".gz", "rt") if not os.path.exists(p) else open(p)
d = sys.argv[1]
S = json.load(open(f"{d}/summary.json"))
ts = lambda s: datetime.datetime.fromisoformat(s).timestamp()
t_from, t_to = ts(S["measure_from"]), ts(S["measure_to"])
last = {}; tend = None
for l in _open(f"{d}/samples.jsonl"):
    r = json.loads(l)
    if r["k"] == "pgss" and r["t"] <= t_to and r["r"]["top"]:
        if tend != r["t"]:
            if tend is None or r["t"] > tend: last = {} if tend != r["t"] else last; tend = r["t"]
        last[(r["r"]["q"], r["r"]["u"])] = r["r"]
Wp = tend - t_from
G = [("ledger retention (archive_reconcile: candidate select, child and parent DELETEs)", r"DELETE FROM cronhub\.(execution_attempts|execution_targets|job_executions|execution_events|attempt_results|online_claims|attempt_log_chunks|attempt_lease_renewals) WHERE|SELECT c\.id, c\.created_at, \(SELECT count\(\*\) FROM cronhub\.execution_targets|SELECT id FROM cronhub\.execution_(attempts WHERE target_id|targets WHERE execution_id) = ANY"),
     ("HARNESS retention counter (collector, once a minute)", r"SELECT \(SELECT count\(\*\) FROM cronhub\.job_executions WHERE created_at < now\(\) - interval"),
     ("HARNESS other collectors/samplers (row counts, sizes, bloat, db stats)", r"^SELECT count\(\*\), (\$1|coalesce\(extract\(\$1 FROM now\(\)-min)|pgstatindex|pgstattuple|pg_total_relation_size\(s\.relid\)|pg_database_size|json_build_object|pg_stat_bgwriter|pg_stat_io|pg_stat_wal|pg_stat_statements"),
     ("claim query (CronHub, read-only claim since #85)", r"^WITH mine AS MATERIALIZED|WITH cand AS MATERIALIZED|UPDATE cronhub\.execution_attempts a SET status='claimed'|FROM cronhub\.execution_attempts a JOIN cronhub\.execution_targets t ON t\.id=a\.target_id\s+JOIN cronhub\.job_executions e|^SELECT e\.id,t\.id,a\.id,r\.id"),
     ("machine_require (Webkit, incl. its nested statements)", r"machine_require"),
     ("machine proof insert (Webkit, own commit)", r"INSERT INTO core\.machine_tx_proofs"),
     ("scope provider lookup (groups_public/runners)", r"groups_public"),
     ("machine credential lookup (core)", r"FROM core\.machine_credentials c|c\.service_account_id,c\.scope_kind"),
     ("scope permission check (SubjectHasPermInScopes)", r"SubjectHasPermInScopes"),
     ("runner/binding FOR UPDATE + heartbeat updates", r"FROM cronhub\.runners r JOIN cronhub\.runner_bindings|UPDATE cronhub\.runners SET|UPDATE cronhub\.runner_bindings"),
     ("audit queue drain poll + chain append", r"audit_plugin_pending|core_api\.audit_append|core\.audit_events|core\.audit_pii|InsertPII|InsertPlainEvent|audit_events e JOIN unnest|SELECT id, plugin_id, occurred_at, actor_type"),
     ("ledger (start/result/renew/check statements)", r"cronhub\.execution_events|cronhub\.execution_attempts|cronhub\.attempt_results|cronhub\.online_claims|attempt_lease_renewals|SELECT a\.status,coalesce\(a\.lease_until|SELECT e\.job_id,a\.id,a\.attempt_no"),
     ("incident mirror + incident job", r"incident"),
     ("transaction control (BEGIN/COMMIT/SET)", r"^(begin|commit|rollback|set |reset |savepoint|release)"),
    ]
tot = collections.OrderedDict((g[0], [0, 0, 0, 0]) for g in G); tot["other"] = [0, 0, 0, 0]
for r in last.values():
    q = r["qt"].strip()
    for name, pat in G:
        if re.search(pat, q, re.I | re.S): tot[name][0] += r["calls"]; tot[name][1] += r["tp"] / 1000; tot[name][2] += r["te"] / 1000; tot[name][3] += r["wb"]; break
    else:
        t = tot["other"]; t[0] += r["calls"]; t[1] += r["tp"] / 1000; t[2] += r["te"] / 1000; t[3] += r["wb"]
al = sum(v[1] + v[2] for v in tot.values())
print(f"{d.rstrip('/').split('/')[-1]}: toplevel statement time over {Wp:.0f} s (counters since the window-start reset): {al:.0f} s = {al/Wp:.2f} core-equivalents")
print("| group | calls | planning s | execution s | total s | share | core-eq | WAL MB |\n|---|---|---|---|---|---|---|---|")
for k, v in sorted(tot.items(), key=lambda kv: -(kv[1][1] + kv[1][2])):
    print(f"| {k} | {v[0]} | {v[1]:.0f} | {v[2]:.0f} | {v[1]+v[2]:.0f} | {100*(v[1]+v[2])/al:.0f} % | {(v[1]+v[2])/Wp:.2f} | {v[3]/1e6:.1f} |")

print("\n### top 10 statements (toplevel) by total time\n\n| calls | plan mean ms | exec mean ms | total s | core-eq | statement |\n|---|---|---|---|---|---|")
for r in sorted(last.values(), key=lambda r: -(r["tp"]+r["te"]))[:10]:
    c=max(r["calls"],1); print(f"| {r['calls']} | {r['tp']/c:.2f} | {r['te']/c:.2f} | {(r['tp']+r['te'])/1000:.0f} | {(r['tp']+r['te'])/1000/Wp:.3f} | `{r['qt'][:110].replace('|','/')}` |")
