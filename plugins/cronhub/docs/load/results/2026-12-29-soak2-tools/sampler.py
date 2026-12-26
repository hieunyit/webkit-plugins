#!/usr/bin/env python3
"""DB profile sampler for the CronHub load harness (diagnostic, read-only apart from optional GUC changes).

usage: sampler.py PROJECT OUTDIR [--set guc=value ...] [--interval 5] [--stat-every 3]
Waits for <PROJECT>-db-1, starts a sidecar container (own cgroup, so psql execs do not pollute the DB cgroup), applies
GUCs (ALTER SYSTEM + reload), then every interval writes JSONL: activity sample, per-process CPU of the DB container
(read from the host /proc), cgroup cpu.stat; every stat-every-th iteration also the cumulative statistics views.
Stops on SIGTERM or when the db container disappears.
"""
import json, os, re, signal, subprocess, sys, time

project, outdir = sys.argv[1], sys.argv[2]
sets, dbsets, interval, stat_every = [], [], 5.0, 3
a = sys.argv[3:]
while a:
    if a[0] == "--set": sets.append(a[1]); a = a[2:]
    elif a[0] == "--dbset": dbsets.append(a[1]); a = a[2:]
    elif a[0] == "--interval": interval = float(a[1]); a = a[2:]
    elif a[0] == "--stat-every": stat_every = int(a[1]); a = a[2:]
    else: sys.exit("bad arg " + a[0])
os.makedirs(outdir, exist_ok=True)
db = f"{project}-db-1"
sidecar = f"{project}-sidecar"
stop = False
def on_term(*_):
    global stop; stop = True
signal.signal(signal.SIGTERM, on_term); signal.signal(signal.SIGINT, on_term)

def sh(cmd, **kw):
    return subprocess.run(cmd, capture_output=True, text=True, **kw)

# wait for the db container to be running and healthy
while not stop:
    r = sh(["docker", "inspect", "-f", "{{.State.Health.Status}} {{.State.Pid}}", db])
    if r.returncode == 0 and r.stdout.split()[0] == "healthy": break
    time.sleep(2)
if stop: sys.exit(0)
dbpid = int(r.stdout.split()[1])
dbport = os.environ["DBPROF_DB_PORT"]
sh(["docker", "rm", "-f", sidecar])
r = sh(["docker", "run", "-d", "--name", sidecar, "--network", "host", "-e", "PGPASSWORD=webkit", "postgres:16", "sleep", "infinity"])
if r.returncode: sys.exit("sidecar: " + r.stderr)

def psql(sql, tuples=True):
    args = ["docker", "exec", "-i", sidecar, "psql", "-h", "127.0.0.1", "-p", dbport, "-U", "webkit", "-d", "webkit", "-X", "-q", "-At", "-v", "ON_ERROR_STOP=1"]
    return sh(args, input=sql)

# wait until postgres accepts connections from the sidecar (and the webkit schema exists)
for _ in range(120):
    if psql("select 1").returncode == 0: break
    time.sleep(2)
base = ["ALTER SYSTEM SET pg_stat_statements.track_planning = on", "ALTER SYSTEM SET log_checkpoints = on",
        "ALTER SYSTEM SET log_autovacuum_min_duration = 0"]
for s in sets:
    k, v = s.split("=", 1)
    base.append(f"ALTER SYSTEM SET {k} = '{v}'")
for s_ in dbsets:
    k, v = s_.split("=", 1)
    base.append(f"ALTER DATABASE webkit SET {k} = '{v}'")
r = psql(";\n".join(base) + ";\nSELECT pg_reload_conf();")
open(f"{outdir}/gucs-applied.txt", "w").write("\n".join(base) + "\n" + r.stdout + r.stderr)
time.sleep(1)
r = psql("""SELECT name||'='||setting||coalesce(unit,'') FROM pg_settings WHERE name IN (
'synchronous_commit','fsync','full_page_writes','wal_level','wal_sync_method','wal_buffers','wal_writer_delay','wal_writer_flush_after','commit_delay','commit_siblings',
'checkpoint_timeout','max_wal_size','min_wal_size','checkpoint_completion_target','autovacuum','autovacuum_naptime','autovacuum_vacuum_scale_factor','autovacuum_vacuum_insert_scale_factor',
'autovacuum_vacuum_threshold','autovacuum_analyze_scale_factor','autovacuum_max_workers','autovacuum_vacuum_cost_delay','autovacuum_vacuum_cost_limit','max_connections','shared_buffers',
'track_io_timing','track_wal_io_timing','pg_stat_statements.track','pg_stat_statements.track_planning','max_worker_processes','bgwriter_delay','random_page_cost','plan_cache_mode','jit','log_checkpoints','data_checksums') ORDER BY 1;
SELECT version();""")
open(f"{outdir}/settings.txt", "w").write(r.stdout)

STAT_SQL = r"""
SELECT json_build_object('k','db','r',to_jsonb(d)) FROM pg_stat_database d WHERE datname='webkit';
SELECT json_build_object('k','wal','r',to_jsonb(w)) FROM pg_stat_wal w;
SELECT json_build_object('k','bgw','r',to_jsonb(b)) FROM pg_stat_bgwriter b;
SELECT json_build_object('k','io','r',to_jsonb(i)) FROM pg_stat_io i WHERE coalesce(reads,0)+coalesce(writes,0)+coalesce(extends,0)+coalesce(fsyncs,0)+coalesce(hits,0)>0;
SELECT json_build_object('k','tbl','r',json_build_object('s',schemaname,'t',relname,'ins',n_tup_ins,'upd',n_tup_upd,'del',n_tup_del,'hot',n_tup_hot_upd,'live',n_live_tup,'dead',n_dead_tup,
 'av',autovacuum_count,'aa',autoanalyze_count,'v',vacuum_count,'a',analyze_count,'seq',seq_scan,'idx',idx_scan)) FROM pg_stat_user_tables WHERE n_tup_ins+n_tup_upd+n_tup_del>0 OR autovacuum_count>0 OR autoanalyze_count>0;
SELECT json_build_object('k','pgss','r',json_build_object('q',queryid,'top',toplevel,'u',userid,'calls',calls,'plans',plans,'tp',total_plan_time,'te',total_exec_time,'rows',rows,
 'wr',wal_records,'wb',wal_bytes,'fpi',wal_fpi,'sh',shared_blks_hit,'sr',shared_blks_read,'sd',shared_blks_dirtied,'sw',shared_blks_written,'qt',left(regexp_replace(query,'\s+',' ','g'),160)))
 FROM pg_stat_statements WHERE dbid=(SELECT oid FROM pg_database WHERE datname='webkit') AND calls>0;
"""
ACT_SQL = r"""
SELECT json_build_object('k','act','r',json_build_object('bt',backend_type,'st',state,'wt',wait_event_type,'we',wait_event,'n',n))
 FROM (SELECT backend_type,state,wait_event_type,wait_event,count(*) n FROM pg_stat_activity WHERE pid<>pg_backend_pid() GROUP BY 1,2,3,4) x;
SELECT json_build_object('k','conn','r',json_build_object('user',usename,'app',application_name,'n',n))
 FROM (SELECT usename,application_name,count(*) n FROM pg_stat_activity WHERE backend_type='client backend' AND pid<>pg_backend_pid() GROUP BY 1,2) x;
"""

# cgroup of the db container
cg = open(f"/proc/{dbpid}/cgroup").read().strip().split("::")[-1]
cgdir = "/sys/fs/cgroup" + cg
CLK = os.sysconf("SC_CLK_TCK")

def category(cmd):
    c = cmd.replace("\0", " ").strip()
    if not c.startswith("postgres:"):
        return "postmaster" if c.startswith("postgres") else "other:" + c[:30]
    t = c[len("postgres:"):].strip()
    for key, name in (("autovacuum worker", "autovacuum worker"), ("autovacuum launcher", "autovacuum launcher"), ("walwriter", "walwriter"),
                      ("checkpointer", "checkpointer"), ("background writer", "bgwriter"), ("logical replication launcher", "logical launcher"),
                      ("walsender", "walsender"), ("startup", "startup"), ("archiver", "archiver")):
        if t.startswith(key): return name
    return "client backend"

def pstat(pid):
    try:
        s = open(f"/proc/{pid}/stat").read()
        rest = s[s.rindex(")") + 2:].split()
        return int(rest[11]) + int(rest[12]), rest[19]   # utime+stime ticks, starttime
    except Exception:
        return None

last = {}      # (pid,start) -> ticks
seen_cb = set()
last_cg = None
out = open(f"{outdir}/samples.jsonl", "a", buffering=1)
it = 0
t_prev = None
def emit(o): out.write(json.dumps(o, separators=(",", ":")) + "\n")
while not stop:
    t0 = time.time()
    if sh(["docker", "inspect", "-f", "{{.State.Running}}", db]).stdout.strip() != "true": break
    ts = round(t0, 2)
    # per-process CPU
    cats, new_cb, nproc = {}, 0, 0
    try:
        pids = [int(x) for x in open(cgdir + "/cgroup.procs").read().split()]
    except Exception:
        pids = []
    for pid in pids:
        ps = pstat(pid)
        if ps is None: continue
        ticks, st = ps
        try: cmd = open(f"/proc/{pid}/cmdline").read()
        except Exception: continue
        cat = category(cmd); nproc += 1
        key = (pid, st)
        d = ticks - last.get(key, 0)
        if key not in last and cat == "client backend": new_cb += 1
        last[key] = ticks
        cats[cat] = cats.get(cat, 0) + d
        if cat == "client backend":
            m = re.match(r"postgres: \S+ \S+ \S+ (.*)", cmd.replace("\0", " ").strip())
            sk = "cb:" + (m.group(1).split(" ")[0] if m else "?")
            cats[sk] = cats.get(sk, 0) + d
    cs = {}
    try:
        for line in open(cgdir + "/cpu.stat"):
            k, v = line.split(); cs[k] = int(v)
    except Exception: pass
    emit({"t": ts, "k": "cpu", "cats": {k: v / CLK for k, v in cats.items()}, "cg_usage_s": cs.get("usage_usec", 0) / 1e6, "cg_user_s": cs.get("user_usec", 0) / 1e6,
          "cg_sys_s": cs.get("system_usec", 0) / 1e6, "throttled_s": cs.get("throttled_usec", 0) / 1e6, "nproc": nproc, "new_cb": new_cb,
          "load": open("/proc/loadavg").read().split()[:3]})
    sql = ACT_SQL + (STAT_SQL if it % stat_every == 0 else "")
    r = psql(sql)
    for line in r.stdout.splitlines():
        try: o = json.loads(line)
        except Exception: continue
        o["t"] = ts; emit(o)
    it += 1
    # drop pids long gone to bound memory
    if it % 60 == 0:
        alive = {(p, pstat(p)[1]) for p in pids if pstat(p)}
        last = {k: v for k, v in last.items() if k in alive}
    time.sleep(max(0, interval - (time.time() - t0)))
sh(["docker", "rm", "-f", sidecar])
