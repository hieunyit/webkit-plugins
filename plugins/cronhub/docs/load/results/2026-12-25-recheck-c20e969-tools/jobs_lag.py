#!/usr/bin/env python3
"""jobs_lag.py DIR...: from core-jobs.csv (core.jobs rows of cronhub.*): per job name, created (after the minute), created->published,
created->started, run time and how many runs started more than 1 s after creation (a late publish), with the lateness values."""
import csv, datetime as d, sys, os
def t(s): return d.datetime.fromisoformat(s.replace('+00', '+00:00')) if s else None
q = lambda v, p: sorted(v)[min(len(v) - 1, int(p * len(v)))]
for dd in sys.argv[1:]:
    seen = {}
    for r in csv.DictReader(open(f"{dd}/core-jobs.csv")): seen[r['id']] = r
    print(f"## {os.path.basename(dd)} ({len(seen)} distinct core.jobs rows of cronhub.*)")
    for name in ("cronhub.dispatch", "cronhub.incidents", "cronhub.archive_reconcile"):
        rs = [r for r in seen.values() if r['name'] == name]
        done = [r for r in rs if r['finished_at']]
        m = lambda r: t(r['created_at']).replace(second=0, microsecond=0)
        if not done: print(f'- {name}: {len(rs)} jobs, none finished'); continue
        mc = [(t(r['created_at']) - m(r)).total_seconds() for r in done]
        st = [(t(r['started_at']) - t(r['created_at'])).total_seconds() for r in done]
        run = [(t(r['finished_at']) - t(r['started_at'])).total_seconds() for r in done]
        late = sorted(round(x, 1) for x in st if x > 1)
        late2 = sum(1 for x in st if x > 2)
        notdone = [r for r in rs if not r['finished_at']]
        print(f"- {name}: {len(rs)} jobs, {len(done)} finished, {len(notdone)} unfinished at the last dump; minute->created p50 {q(mc,.5):.3f} s max {max(mc):.3f}; created->started p50 {q(st,.5):.3f} s p95 {q(st,.95):.3f} s max {max(st):.1f} s; "
              f"run time p50 {q(run,.5):.2f} s p95 {q(run,.95):.2f} s max {max(run):.2f} s; started >1 s late: {len(late)} of {len(done)} {late}; started >2 s late: {late2}; retried (attempt>1): {sum(1 for r in done if r['attempt']!='1')}")
