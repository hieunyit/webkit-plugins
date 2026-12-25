#!/usr/bin/env python3
# LAB ONLY: Q11 latency driver (docs/lab/catalog-launcher-lab-2026-12-25.md). Python 3.6 compatible.
#   latency.py block <mode> <label> <n> <csv>   enqueue n catalog claims for c.lat, wait for every result, append rows to csv
#   latency.py stats <csv>                      print the Q11 statistics as JSON
# Marker: start = the instant the fake center answers the claim (claims.jsonl ts); end = the instant the task process
# reads the clock as its first command (`date +%s.%N`, printed as the first output line, parsed from the result log).
# Both are CLOCK_REALTIME of the same host. The center's start and result posts give the secondary marks.
import json, os, sys, time, uuid

CTL = os.environ.get("CTL", "/run/lab-center")
OUT = os.environ.get("OUT", "/results/center")
JOB = os.environ.get("LAB_JOB", "44444444-4444-4444-8444-444444444444")

def jsonl(name):
    path = os.path.join(OUT, name)
    if not os.path.exists(path):
        return []
    with open(path) as f:
        return [json.loads(l) for l in f if l.strip()]

def enqueue(attempt):
    offer = {"execution_id": str(uuid.uuid4()), "target_id": str(uuid.uuid4()), "attempt_id": attempt, "revision_id": str(uuid.uuid4()),
             "policy_id": "lab-policy", "policy_version": "1", "task_id": "c.lat", "task_version": "1", "job_id": JOB,
             "max_run_seconds": 600, "ceiling_remaining_seconds": 720}
    name = "%020d-%s.json" % (int(time.time() * 1e6), attempt)
    tmp = os.path.join(CTL, "queue", "." + name)
    json.dump(offer, open(tmp, "w"))
    os.rename(tmp, os.path.join(CTL, "queue", name))

def pct(xs, p):  # nearest rank
    xs = sorted(xs)
    return xs[max(0, int(-(-p * len(xs) // 100)) - 1)]

def block(mode, label, n, csv):
    ids = [str(uuid.uuid4()) for _ in range(n)]
    for a in ids:
        enqueue(a)
    deadline = time.time() + max(300, n * 15)
    want = set(ids)
    while want and time.time() < deadline:
        done = set(r.get("attempt_id") for r in jsonl("results.jsonl"))
        want -= done
        time.sleep(1)
    claims = dict((c["attempt_id"], c["ts"]) for c in jsonl("claims.jsonl"))
    starts = dict((c["attempt_id"], c["ts"]) for c in jsonl("starts.jsonl"))
    results = dict((r["attempt_id"], r) for r in jsonl("results.jsonl"))
    new = not os.path.exists(csv)
    with open(csv, "a") as f:
        if new:
            f.write("mode,block,attempt,status,claim_ts,start_post_ts,first_output_ts,result_ts,first_output_ms,result_ms\n")
        for a in ids:
            r = results.get(a)
            status = r["status"] if r else "no_result"
            first = ""
            if r and r.get("log"):
                try:
                    first = "%.6f" % float(r["log"].split("\n", 1)[0])
                except ValueError:
                    first = ""
            c, s, e = claims.get(a), starts.get(a), (r or {}).get("ts")
            fo = "%.1f" % ((float(first) - c) * 1000) if first and c else ""
            rm = "%.1f" % ((e - c) * 1000) if e and c else ""
            f.write("%s,%s,%s,%s,%s,%s,%s,%s,%s,%s\n" % (mode, label, a, status, "%.6f" % c if c else "", "%.6f" % s if s else "", first,
                                                         "%.6f" % e if e else "", fo, rm))
    print("block %s %s: %d enqueued, %d without result" % (mode, label, n, len(want)))
    return 0

def stats(csv):
    rows = [l.rstrip("\n").split(",") for l in open(csv)][1:]
    out = {}
    for mode in sorted(set(r[0] for r in rows)):
        mr = [r for r in rows if r[0] == mode]
        ok = [r for r in mr if r[3] == "succeeded" and r[8]]
        d = [float(r[8]) for r in ok]
        e = [float(r[9]) for r in ok if r[9]]
        out[mode] = {"starts": len(mr), "failed": len(mr) - len(ok),
                     "start_ms": {"p50": pct(d, 50), "p95": pct(d, 95), "max": max(d), "min": min(d)} if d else None,
                     "claim_to_result_ms": {"p50": pct(e, 50), "p95": pct(e, 95), "max": max(e)} if e else None}
    if "in_process" in out and "launcher" in out and out["in_process"]["start_ms"] and out["launcher"]["start_ms"]:
        a, b = out["in_process"]["start_ms"], out["launcher"]["start_ms"]
        added = {"p50": round(b["p50"] - a["p50"], 1), "p95": round(b["p95"] - a["p95"], 1), "max": round(b["max"] - a["max"], 1)}
        out["added_ms"] = added
        out["q11_pass"] = bool(added["p95"] <= 1000 and out["launcher"]["failed"] == 0 and out["launcher"]["starts"] >= 200)
    print(json.dumps(out, sort_keys=True))
    return 0

if __name__ == "__main__":
    if sys.argv[1] == "block":
        sys.exit(block(sys.argv[2], sys.argv[3], int(sys.argv[4]), sys.argv[5]))
    sys.exit(stats(sys.argv[2]))
