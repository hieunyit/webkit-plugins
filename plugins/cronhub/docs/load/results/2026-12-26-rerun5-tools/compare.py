#!/usr/bin/env python3
"""compare.py DIR...: one row per result dir with the per-request cost numbers (req/s, DB cores, ms/request, commits/request,
WAL B/request, machine_require calls/request, mean ms, share of statement time, scope lookup calls/request, docker R3 mean)."""
import re, sys, os
def num(s): return float(s.replace(",", ""))
rows = []
for d in sys.argv[1:]:
    a = open(f"{d}/analysis.txt").read(); g = open(f"{d}/groups.md").read(); s = open(f"{d}/summary.md").read()
    reqs = num(re.search(r"total (\d+) = ([\d.]+) req/s", a).group(2)); total = num(re.search(r"total (\d+) = ", a).group(1))
    cores = num(re.search(r"CPU of the DB container .*?: ([\d.]+) cores", a).group(1))
    commits = num(re.search(r"xact_commit\s+(\d+)\s+\(([\d.]+)/s", a).group(2))
    wal = num(re.search(r"WAL bytes per request (\d+)", a).group(1))
    mr = re.search(r"\| machine_require[^|]*\| (\d+) \| [\d.]+ \| (\d+) \| (\d+) \| (\d+) %", g)
    sc = re.search(r"\| scope provider lookup[^|]*\| (\d+) \|", g)
    st = re.search(r"= ([\d.]+) core-equivalents", g)
    r3 = re.search(r"\| R3-cpu \|[^|]*\|[^|]*\| mean=(\d+)%", s)
    n = num(re.search(r"over (\d+) s", g).group(1)) if re.search(r"over (\d+) s", g) else 0
    tc = re.search(r"toplevel=True:.*?calls (\d+)", a)
    stm = num(tc.group(1)) / (reqs * n) if tc and n else 0
    mrcalls, mrexec = num(mr.group(1)), num(mr.group(2))
    rows.append((os.path.basename(d), reqs, cores, cores / reqs * 1000, commits / reqs, wal, mrcalls / (reqs * n), mrexec / mrcalls * 1000, int(mr.group(4)), num(sc.group(1)) / (reqs * n), float(st.group(1)) if st else 0, stm, r3.group(1) if r3 else "?"))
print("| run | req/s | DB cores | DB ms/req | commits/req | WAL B/req | machine_require calls/req | mr mean ms | mr share | scope lookups/req | stmt core-eq | statements/req (= round trips) | R3 docker % |")
print("|---|---|---|---|---|---|---|---|---|---|---|---|---|")
for r in rows:
    print("| %s | %.1f | %.2f | %.1f | %.2f | %.0f | %.2f | %.2f | %d %% | %.2f | %.2f | %.1f | %s |" % r)
