#!/usr/bin/env python3
"""logs.py DIR...: build DIR/server-logs.log.gz (the interesting replica log lines) and DIR/server-logsummary.txt.
Source: DIR/compose.log (full `docker compose logs`, only written by scripts/load.sh when a threshold fails) if present, otherwise the live
capture of run.sh (server-logs-<svc>.log, server-logmsgs-<svc>.txt). Interesting: "job failed", "job panicked", "job lease lost", plugin_unavailable,
audit drain/backpressure messages ("audit", "not chained"), every ERROR/WARN line (a 503 plugin_unavailable is logged as an ERROR `http request`
with status 503) and every 5xx http request line. Lines are de-duplicated (the live capture re-attaches after a replica restart).
Per-message counts come from the full compose.log or from the live capture streams. Removes compose.log and the raw capture files afterwards."""
import gzip, os, re, sys, collections, json
PAT = re.compile(r'"job failed"|"job panicked"|job lease lost|plugin_unavailable|audit|backpressure|not chained|"status":5\d\d|"level":"(ERROR|WARN)"')
for d in sys.argv[1:]:
    keep = {}; msgs = collections.Counter(); status = collections.Counter()
    def take(line, svc):
        line = line.rstrip("\n")
        if not line: return
        if PAT.search(line):
            keep.setdefault(line, svc)
    src = "compose.log" if os.path.exists(f"{d}/compose.log") else "live capture"
    if src == "compose.log":
        for l in open(f"{d}/compose.log", errors="replace"):
            m = re.match(r"(webkit2?)-1\s+\| (.*)", l)
            if not m: continue
            body = m.group(2)
            mm = re.search(r'"msg":"([^"]*)"', body); msgs[(m.group(1), mm.group(1) if mm else "(no msg)")] += 1
            st = re.search(r'"status":(\d+)', body)
            if st and '"msg":"http request"' in body: status[(m.group(1), st.group(1))] += 1
            take(l if False else body, m.group(1))
    else:
        for svc in ("webkit", "webkit2"):
            p = f"{d}/server-logs-{svc}.log"
            if os.path.exists(p):
                for l in open(p, errors="replace"):
                    take(l.split(" ", 1)[1] if l[:1] == "2" and " " in l else l, svc)
            p = f"{d}/server-logmsgs-{svc}.txt"
            if os.path.exists(p):
                for l in open(p):
                    a = l.rstrip("\n").split(" ", 1)
                    if len(a) == 2 and a[0].isdigit(): msgs[(svc, a[1])] += int(a[0])
    lines = sorted(keep, key=lambda x: (re.search(r'"time":"([^"]+)"', x) or [0, ""])[1] if re.search(r'"time":"([^"]+)"', x) else "")
    with gzip.open(f"{d}/server-logs.log.gz", "wt") as f:
        for l in lines: f.write(l + "\n")
    cnt = collections.Counter()
    for l in lines:
        for k, p in (("job failed", '"job failed"'), ("job panicked", '"job panicked"'), ("job lease lost", "job lease lost"), ("plugin_unavailable", "plugin_unavailable"),
                     ("audit/backpressure/not chained", None), ("http 5xx", None), ("other WARN/ERROR", None)):
            pass
        if '"job failed"' in l: cnt["job failed"] += 1
        elif '"job panicked"' in l: cnt["job panicked"] += 1
        elif "job lease lost" in l: cnt["job lease lost"] += 1
        elif "plugin_unavailable" in l: cnt["plugin_unavailable"] += 1
        elif re.search(r"audit|backpressure|not chained", l.lower()) and '"msg":"http request"' not in l: cnt["audit/backpressure/not chained"] += 1
        elif '"msg":"http request"' in l and re.search(r'"status":5\d\d', l): cnt["http 5xx request lines"] += 1
        else: cnt["other WARN/ERROR"] += 1
    with open(f"{d}/server-logsummary.txt", "w") as f:
        f.write(f"source: {src}; kept lines: {len(lines)} (gzipped in server-logs.log.gz)\n")
        for k in ("job failed", "job panicked", "job lease lost", "plugin_unavailable", "audit/backpressure/not chained", "http 5xx request lines", "other WARN/ERROR"):
            f.write(f"{k}: {cnt.get(k, 0)}\n")
        f.write("\nmessage counts per replica (all lines):\n")
        for (svc, m), n in sorted(msgs.items(), key=lambda x: -x[1]): f.write(f"{n:8d} {svc} {m}\n")
        if status:
            f.write("\nhttp request status per replica (compose.log only):\n")
            for (svc, s), n in sorted(status.items()): f.write(f"{n:8d} {svc} {s}\n")
    for p in ("compose.log", "server-logs-webkit.log", "server-logs-webkit2.log", "server-logmsgs-webkit.txt", "server-logmsgs-webkit2.txt"):
        if os.path.exists(f"{d}/{p}"): os.remove(f"{d}/{p}")
    print(d, src, len(lines), dict(cnt))
