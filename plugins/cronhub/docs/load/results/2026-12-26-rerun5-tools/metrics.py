#!/usr/bin/env python3
"""metrics.py PROJECT OUTFILE: every 5 s scrape /metrics (ops port 9090) of each Webkit replica container from the host over the
Compose bridge and append the cronhub plugin series (rejected by reason, inflight, requests by class) and, since rerun5, webkit_audit_plugin_* and webkit_job(s)_* series (no buckets) as JSONL. Read-only."""
import json, re, subprocess, sys, time, urllib.request, signal
project, out = sys.argv[1], sys.argv[2]
stop = False
def term(*_):
    global stop; stop = True
signal.signal(signal.SIGTERM, term); signal.signal(signal.SIGINT, term)
pat = re.compile(r'^(webkit_plugin_[a-z_]+|[a-z_]*plugin[a-z_]*)(\{[^}]*\})?\s+([0-9.eE+-]+)$')
pat2 = re.compile(r'^([a-zA-Z_:][a-zA-Z0-9_:]*)(\{[^}]*\})?\s+([0-9.eE+-]+|NaN|[+-]Inf)$')
def ip(c):
    r = subprocess.run(["docker","inspect","-f","{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}",c],capture_output=True,text=True)
    return r.stdout.strip() if r.returncode == 0 else ""
with open(out, "a") as f:
    while not stop:
        t = time.time()
        for svc in ("webkit", "webkit2"):
            a = ip(f"{project}-{svc}-1")
            if not a: continue
            try:
                body = urllib.request.urlopen(f"http://{a}:9090/metrics", timeout=3).read().decode()
            except Exception as e:
                f.write(json.dumps({"t": t, "svc": svc, "err": str(e)[:80]}) + "\n"); continue
            series = {}
            for line in body.splitlines():
                if line.startswith("#"): continue
                if ("cronhub" in line and "plugin" in line) or line.startswith(("webkit_audit_plugin", "webkit_jobs_", "webkit_job_")) and "_bucket" not in line:
                    m = pat2.match(line)
                    if m: series[m.group(1) + (m.group(2) or "")] = float(m.group(3))
            f.write(json.dumps({"t": t, "svc": svc, "s": series}) + "\n")
        f.flush()
        time.sleep(max(0.5, 5 - (time.time() - t)))
