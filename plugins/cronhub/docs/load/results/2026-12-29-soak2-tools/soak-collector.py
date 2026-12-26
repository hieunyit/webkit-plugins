#!/usr/bin/env python3
"""soak-collector.py PROJECT OUTDIR: once per minute (aligned to the UTC minute) query the stack's PostgreSQL through the sampler's
sidecar container (own cgroup) and the Docker daemon, read-only apart from CREATE EXTENSION pgstattuple (own throwaway database):
  soak-relations.csv      per table of schemas cronhub and core (> 64 kB): total/heap/index bytes, live/dead tuples, autovacuum/autoanalyze
                          counts, tuple counters
  soak-activity.jsonl     pg_stat_activity: connections by (user, application, state), oldest transaction age, idle-in-transaction count,
                          pg_database_size, pg_stat_database counters, WAL bytes, core.audit_plugin_pending, core.machine_tx_proofs
  soak-rowcounts.csv      every 10 minutes: exact row counts of the ledger tables, oldest row age where there is a retention rule
  soak-bloat.csv          every 60 minutes: pgstattuple_approx per table > 1 MB and pgstatindex per btree index > 1 MB
  soak-corejobs.csv       finished core.jobs rows of cronhub.* jobs (duration = finished_at - started_at), incremental
  soak-retention.csv      every minute: executions created and attempts finished more than 30 days ago (what the ledger retention still has to delete),
                          totals of both, and the oldest created_at (soak2: the 30 day deletion measurement)
  soak-containers.csv     per replica container: StartedAt, RestartCount, OOMKilled, host-side /proc view (VmRSS kB, Threads, FD count when readable)
"""
import csv, json, os, signal, subprocess, sys, time
project, outdir = sys.argv[1], sys.argv[2]
os.makedirs(outdir, exist_ok=True)
sidecar = f"{project}-sidecar"
dbport = os.environ["DBPROF_DB_PORT"]
stop = False
def term(*_):
    global stop; stop = True
signal.signal(signal.SIGTERM, term); signal.signal(signal.SIGINT, term)
def sh(cmd, inp=None):
    return subprocess.run(cmd, capture_output=True, text=True, input=inp)
def psql(sql):
    return sh(["docker", "exec", "-i", sidecar, "psql", "-h", "127.0.0.1", "-p", dbport, "-U", "webkit", "-d", "webkit", "-X", "-q", "-At", "-v", "ON_ERROR_STOP=0"], sql)
while not stop and psql("select 1").returncode != 0: time.sleep(3)
if stop: sys.exit(0)
ext = psql("CREATE EXTENSION IF NOT EXISTS pgstattuple;")
have_ext = ext.returncode == 0 and "ERROR" not in ext.stderr
def hdr(f): return f.tell() == 0
rel_f = open(f"{outdir}/soak-relations.csv", "a", buffering=1); rel = csv.writer(rel_f)
hdr(rel_f) and rel.writerow(["t", "schema", "rel", "total_bytes", "heap_bytes", "index_bytes", "live", "dead", "autovacuum", "autoanalyze", "ins", "upd", "del", "hot_upd"])
rt_f = open(f"{outdir}/soak-retention.csv", "a", buffering=1); rt = csv.writer(rt_f); hdr(rt_f) and rt.writerow(["t", "exec_old", "exec_total", "attempts_old", "attempts_total", "oldest_exec_age_s", "query_ms"])
act_f = open(f"{outdir}/soak-activity.jsonl", "a", buffering=1)
rc_f = open(f"{outdir}/soak-rowcounts.csv", "a", buffering=1); rc = csv.writer(rc_f); hdr(rc_f) and rc.writerow(["t", "what", "n", "oldest_age_s"])
bl_f = open(f"{outdir}/soak-bloat.csv", "a", buffering=1); bl = csv.writer(bl_f); hdr(bl_f) and bl.writerow(["t", "kind", "name", "size_bytes", "tuple_percent", "dead_tuple_percent", "free_percent", "leaf_density", "leaf_fragmentation"])
cj_f = open(f"{outdir}/soak-corejobs.csv", "a", buffering=1); cj = csv.writer(cj_f); hdr(cj_f) and cj.writerow(["id", "name", "status", "created_at", "run_at", "started_at", "finished_at", "attempt", "duration_ms", "queue_delay_ms"])
ct_f = open(f"{outdir}/soak-containers.csv", "a", buffering=1); ct = csv.writer(ct_f); hdr(ct_f) and ct.writerow(["t", "container", "started_at", "restart_count", "oom_killed", "pid", "vmrss_kb", "threads", "fds"])
REL = """SELECT row_to_json(x) FROM (SELECT s.schemaname sch, s.relname rel, pg_total_relation_size(s.relid) total, pg_relation_size(s.relid) heap, pg_indexes_size(s.relid) idx,
 s.n_live_tup live, s.n_dead_tup dead, s.autovacuum_count av, s.autoanalyze_count aa, s.n_tup_ins ins, s.n_tup_upd upd, s.n_tup_del del, s.n_tup_hot_upd hot
 FROM pg_stat_user_tables s WHERE s.schemaname IN ('cronhub','core') AND pg_total_relation_size(s.relid) > 65536 ORDER BY 1,2) x;"""
ACT = """SELECT row_to_json(x) FROM (SELECT 'conn' k, coalesce(usename,'') u, coalesce(application_name,'') app, coalesce(state,'') st, count(*) n FROM pg_stat_activity
 WHERE backend_type='client backend' AND pid<>pg_backend_pid() GROUP BY 2,3,4) x;
SELECT row_to_json(x) FROM (SELECT 'xact' k, coalesce(max(extract(epoch FROM now()-xact_start)),0) oldest_xact_s, count(*) FILTER (WHERE state='idle in transaction') idle_in_xact,
 count(*) FILTER (WHERE wait_event_type='Lock') lock_waiters, count(*) total FROM pg_stat_activity WHERE backend_type='client backend' AND pid<>pg_backend_pid()) x;
SELECT row_to_json(x) FROM (SELECT 'db' k, pg_database_size(current_database()) size, xact_commit, xact_rollback, deadlocks, temp_files, temp_bytes, conflicts, blks_hit, blks_read, numbackends
 FROM pg_stat_database WHERE datname=current_database()) x;
SELECT row_to_json(x) FROM (SELECT 'wal' k, wal_records, wal_fpi, wal_bytes FROM pg_stat_wal) x;
SELECT row_to_json(x) FROM (SELECT 'ckpt' k, to_jsonb(c) r FROM pg_stat_bgwriter c) x;
SELECT row_to_json(x) FROM (SELECT 'audit_pending' k, count(*) n, coalesce(max(extract(epoch FROM now()-queued_at)),0) oldest_s FROM core.audit_plugin_pending) x;
SELECT row_to_json(x) FROM (SELECT 'proofs' k, count(*) n, coalesce(max(extract(epoch FROM now()-expires_at)),0) oldest_expired_s FROM core.machine_tx_proofs) x;
"""
ROWS = [("cronhub.job_executions", "created_at"), ("cronhub.execution_targets", None), ("cronhub.execution_attempts", None), ("cronhub.execution_events", "occurred_at"),
        ("cronhub.attempt_results", None), ("cronhub.attempt_log_chunks", None), ("cronhub.attempt_lease_renewals", None), ("cronhub.incident_events", "finished_at"),
        ("cronhub.incident_pair_state", None), ("cronhub.incidents", None), ("cronhub.runners", None), ("core.audit_events", "occurred_at"), ("core.jobs", "created_at"),
        ("core.machine_tx_proofs", "expires_at"), ("core.sessions", None), ("core.idempotency_keys", None)]
last_job_fin = "1970-01-01"
if os.environ.get("ONCE"):
    try: last_job_fin = list(csv.reader(open(f"{outdir}/soak-corejobs.csv")))[-1][6]
    except Exception: pass
it = 0
def containers(t):
    for svc in ("webkit", "webkit2"):
        c = f"{project}-{svc}-1"
        r = sh(["docker", "inspect", "-f", "{{.State.StartedAt}}|{{.RestartCount}}|{{.State.OOMKilled}}|{{.State.Pid}}", c])
        if r.returncode: continue
        sa, rcnt, oom, pid = r.stdout.strip().split("|")
        rss = thr = fds = -1
        try:
            for l in open(f"/proc/{pid}/status"):
                if l.startswith("VmRSS:"): rss = int(l.split()[1])
                if l.startswith("Threads:"): thr = int(l.split()[1])
        except Exception: pass
        try: fds = len(os.listdir(f"/proc/{pid}/fd"))
        except Exception: pass
        ct.writerow([t, c, sa, rcnt, oom, pid, rss, thr, fds])
dead = 0
while not stop:
    # soak2: leave when the database is gone (this collector may be started by hand, outside run.sh's helper list)
    dead = 0 if psql("select 1").returncode == 0 else dead + 1
    if dead >= 3: break
    t0 = time.time(); t = int(t0 // 60) * 60
    r = psql(REL)
    for l in r.stdout.splitlines():
        try: o = json.loads(l)
        except Exception: continue
        rel.writerow([t, o["sch"], o["rel"], o["total"], o["heap"], o["idx"], o["live"], o["dead"], o["av"], o["aa"], o["ins"], o["upd"], o["del"], o["hot"]])
    r = psql(ACT)
    rows = []
    for l in r.stdout.splitlines():
        try: rows.append(json.loads(l))
        except Exception: pass
    act_f.write(json.dumps({"t": t, "rows": rows}, separators=(",", ":")) + "\n")
    r = psql(f"""SELECT id, name, status, created_at, run_at, started_at, finished_at, attempt,
 round(extract(epoch FROM finished_at-started_at)*1000), round(extract(epoch FROM started_at-run_at)*1000)
 FROM core.jobs WHERE name LIKE 'cronhub.%' AND finished_at > '{last_job_fin}' ORDER BY finished_at;""".replace("round(", "round(").replace("\n", " "))
    for l in r.stdout.splitlines():
        p = l.split("|")
        if len(p) >= 10:
            cj.writerow(p); last_job_fin = p[6]
    containers(t)
    q0 = time.time()
    r = psql("""SELECT (SELECT count(*) FROM cronhub.job_executions WHERE created_at < now() - interval '30 days'),
 (SELECT count(*) FROM cronhub.job_executions),
 (SELECT count(*) FROM cronhub.execution_attempts WHERE finished_at < now() - interval '30 days'),
 (SELECT count(*) FROM cronhub.execution_attempts),
 (SELECT coalesce(round(extract(epoch FROM now() - min(created_at))), 0) FROM cronhub.job_executions);""")
    p = r.stdout.strip().split("|")
    if len(p) == 5: rt.writerow([t] + p + [round((time.time() - q0) * 1000)])
    if it % 10 == 0:
        for tbl, col in ROWS:
            age = f"coalesce(extract(epoch FROM now()-min({col})),0)" if col else "0"
            r = psql(f"SELECT count(*), {age} FROM {tbl};")
            if r.returncode == 0 and r.stdout.strip() and "ERROR" not in r.stderr:
                n, a = r.stdout.strip().split("|"); rc.writerow([t, tbl, n, round(float(a), 1)])
    if have_ext and it % 60 == 0:
        r = psql("""SELECT 'T|'||n.nspname||'.'||c.relname||'|'||pg_total_relation_size(c.oid)||'|'||(a).approx_tuple_percent||'|'||(a).dead_tuple_percent||'|'||(a).approx_free_percent
 FROM (SELECT c.oid, (pgstattuple_approx(c.oid)) a FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname IN ('cronhub','core') AND c.relkind='r' AND pg_relation_size(c.oid) > 1048576) s
 JOIN pg_class c ON c.oid=s.oid JOIN pg_namespace n ON n.oid=c.relnamespace;
SELECT 'I|'||n.nspname||'.'||c.relname||'|'||pg_relation_size(c.oid)||'|'||(pgstatindex(c.oid::regclass)).avg_leaf_density||'|'||(pgstatindex(c.oid::regclass)).leaf_fragmentation
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN pg_index i ON i.indexrelid=c.oid JOIN pg_am am ON am.oid=c.relam
 WHERE n.nspname IN ('cronhub','core') AND c.relkind='i' AND am.amname='btree' AND pg_relation_size(c.oid) > 1048576 AND i.indisvalid;""")
        for l in r.stdout.splitlines():
            p = l.split("|")
            if p[0] == "T" and len(p) >= 6: bl.writerow([t, "table", p[1], p[2], p[3], p[4], p[5], "", ""])
            if p[0] == "I" and len(p) >= 5: bl.writerow([t, "index", p[1], p[2], "", "", "", p[3], p[4]])
    it += 1
    if os.environ.get("ONCE"): break
    # next UTC minute boundary
    time.sleep(max(1, 60 - (time.time() % 60)))
