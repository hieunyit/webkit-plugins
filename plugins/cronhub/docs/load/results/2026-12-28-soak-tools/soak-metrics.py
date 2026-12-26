#!/usr/bin/env python3
"""soak-metrics.py PROJECT OUTFILE [NAMESFILE]: scrape /metrics (ops port 9090) of each Webkit replica every 5 s from the host over the
Compose bridge and write ONE JSONL line per replica per UTC minute: the last value of every kept series ("s") and, for the gauges that
spike (in-flight, acquired connections, goroutines, FDs), the maximum seen inside the minute ("mx"). Kept: go_*/process_* runtime series
(histogram buckets dropped) and webkit_* series of the plugin, pools, audit, jobs and HTTP status counters. The set of metric NAMES seen
at the first successful scrape is written to NAMESFILE. Read-only."""
import json, re, signal, subprocess, sys, time, urllib.request
project, out = sys.argv[1], sys.argv[2]
names_out = sys.argv[3] if len(sys.argv) > 3 else None
stop = False
def term(*_):
    global stop; stop = True
signal.signal(signal.SIGTERM, term); signal.signal(signal.SIGINT, term)
KEEP = re.compile(r'^(go_goroutines|go_threads|go_gc_duration_seconds_(sum|count)|go_memstats_(heap_[a-z_]+|sys_bytes|stack_[a-z_]+|alloc_bytes_total|mallocs_total|frees_total|next_gc_bytes|gc_sys_bytes|other_sys_bytes)|process_[a-z_]+|webkit_.*)$')
MAXED = re.compile(r'(inflight|acquired|total_conns|idle_conns|goroutines|open_fds|pending|queue|depth)')
line = re.compile(r'^([a-zA-Z_:][a-zA-Z0-9_:]*)(\{[^}]*\})?\s+([0-9.eE+-]+|NaN|[+-]Inf)$')
def ip(c):
    r = subprocess.run(["docker", "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", c], capture_output=True, text=True)
    return (r.stdout.split() or [""])[0] if r.returncode == 0 else ""
state = {}   # svc -> [minute, last, max]
names_done = False
f = open(out, "a", buffering=1)
def emit(svc):
    m, last, mx = state[svc]
    f.write(json.dumps({"t": m * 60, "svc": svc, "s": last, "mx": mx}, separators=(",", ":")) + "\n")
while not stop:
    t = time.time()
    for svc in ("webkit", "webkit2"):
        a = ip(f"{project}-{svc}-1")
        if not a: continue
        try:
            body = urllib.request.urlopen(f"http://{a}:9090/metrics", timeout=4).read().decode()
        except Exception as e:
            f.write(json.dumps({"t": int(t), "svc": svc, "err": str(e)[:80]}) + "\n"); continue
        cur, names = {}, set()
        for l in body.splitlines():
            if l.startswith("#"): continue
            m = line.match(l)
            if not m: continue
            names.add(m.group(1))
            if m.group(1).endswith("_bucket") or not KEEP.match(m.group(1)): continue
            try: cur[m.group(1) + (m.group(2) or "")] = float(m.group(3))
            except ValueError: pass
        if names_out and not names_done and names:
            open(names_out, "w").write("\n".join(sorted(names)) + "\n"); names_done = True
        minute = int(t // 60)
        st = state.get(svc)
        if st and st[0] != minute:
            emit(svc); st = None
        if not st:
            st = state[svc] = [minute, {}, {}]
        st[1] = cur
        for k, v in cur.items():
            if MAXED.search(k) and v > st[2].get(k, float("-inf")): st[2][k] = v
    time.sleep(max(0.5, 5 - (time.time() - t)))
for svc in list(state): emit(svc)
