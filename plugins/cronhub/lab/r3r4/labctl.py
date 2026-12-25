#!/usr/bin/env python3
# LAB ONLY: drives fakecenter.py from proofs.sh (enqueue claims, scripts, grants; wait for results). Python 3.6.
import hashlib, json, os, sys, time, uuid

CTL = os.environ.get("CTL", "/run/lab-center")
OUT = os.environ.get("OUT", "/results/center")
JOB = os.environ.get("LAB_JOB", "44444444-4444-4444-8444-444444444444")

def jsonl(name):
    path = os.path.join(OUT, name)
    if not os.path.exists(path):
        return []
    with open(path) as f:
        return [json.loads(l) for l in f if l.strip()]

def main():
    cmd, args = sys.argv[1], sys.argv[2:]
    if cmd == "uuid":
        print(uuid.uuid4())
    elif cmd == "script":  # version interpreter file -> prints sha256 size
        version, interp, path = args
        content = open(path).read()
        json.dump({"content": content, "interpreter": interp}, open(os.path.join(CTL, "scripts", version), "w"))
        data = content.encode()
        print(hashlib.sha256(data).hexdigest(), len(data))
    elif cmd == "claim":  # attempt version sha size interp run_as max_run args_json [job]
        attempt, version, sha, size, interp, run_as, max_run, arguments = args[:8]
        job = args[8] if len(args) > 8 else JOB
        offer = {"execution_id": str(uuid.uuid4()), "target_id": str(uuid.uuid4()), "attempt_id": attempt, "revision_id": str(uuid.uuid4()),
                 "policy_id": "lab-policy", "policy_version": "1", "task_kind": "script",
                 "script": {"version_id": version, "sha256": sha, "interpreter": interp, "size": int(size)},
                 "run_as": run_as, "arguments": json.loads(arguments), "job_id": job, "max_run_seconds": int(max_run),
                 "ceiling_remaining_seconds": int(max_run) + 120, "scheduled_for": time.strftime("%Y-%m-%dT%H:%M:00Z", time.gmtime())}
        if os.environ.get("LAB_MEMORY_MAX"):  # memory_max/1: the job's own limit in bytes (script claims only)
            offer["memory_max"] = int(os.environ["LAB_MEMORY_MAX"])
        name = "%020d-%s.json" % (int(time.time() * 1e6), attempt)
        tmp = os.path.join(CTL, "queue", "." + name)
        json.dump(offer, open(tmp, "w"))
        os.rename(tmp, os.path.join(CTL, "queue", name))
    elif cmd == "claim-catalog":  # attempt task_id task_version
        attempt, task_id, version = args
        offer = {"execution_id": str(uuid.uuid4()), "target_id": str(uuid.uuid4()), "attempt_id": attempt, "revision_id": str(uuid.uuid4()),
                 "policy_id": "lab-policy", "policy_version": "1", "task_id": task_id, "task_version": version, "job_id": JOB,
                 "max_run_seconds": 600, "ceiling_remaining_seconds": 720}
        name = "%020d-%s.json" % (int(time.time() * 1e6), attempt)
        tmp = os.path.join(CTL, "queue", "." + name)
        json.dump(offer, open(tmp, "w"))
        os.rename(tmp, os.path.join(CTL, "queue", name))
    elif cmd == "grant-catalog":  # job task_id task_version state (Local catalog grant, snapshot format 1; lab/catalog)
        job, task_id, task_version, state = args
        rev = "55555555-5555-4555-8555-555555555555"
        snap = ("cronhub-local-snapshot/1\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=%s\ntimezone=%s\ntask=%s@%s\npolicy=%s@%s\nttl=%d\n") % (
            job, rev, "cronhub-5-field", 1, "* * * * *", "UTC", task_id, task_version, "lab-policy", "1", 3600)
        g = {"job_id": job, "revision_id": rev, "state": state, "digest": hashlib.sha256(snap.encode()).hexdigest(),
             "schedule": "* * * * *", "timezone": "UTC", "dialect": "cronhub-5-field", "rules_version": 1, "tz_data_version": "lab",
             "policy_id": "lab-policy", "policy_version": "1", "offline_ttl_seconds": 3600, "task_id": task_id, "task_version": task_version}
        path = os.path.join(CTL, "grants.json")
        json.dump([g], open(path + ".tmp", "w"))
        os.rename(path + ".tmp", path)
    elif cmd == "wait-report-since":  # job status timeout since_epoch -> first report with ts > since
        job, status, deadline, since = args[0], args[1], time.time() + float(args[2]), float(args[3])
        while time.time() < deadline:
            for r in jsonl("reports.jsonl"):
                if r.get("job_id") == job and r.get("status") == status and r.get("ts", 0) > since:
                    print(json.dumps(r, sort_keys=True))
                    return 0
            time.sleep(1)
        print("NO-REPORT " + json.dumps(jsonl("reports.jsonl")[-3:]))
        return 1
    elif cmd == "cancel":
        open(os.path.join(CTL, "cancel", args[0]), "w").close()
    elif cmd == "wait-result":  # attempt timeout
        attempt, deadline = args[0], time.time() + float(args[1])
        while time.time() < deadline:
            for r in jsonl("results.jsonl"):
                if r.get("attempt_id") == attempt:
                    print(json.dumps(r, sort_keys=True))
                    return 0
            time.sleep(0.5)
        print("NO-RESULT")
        return 1
    elif cmd == "wait-start":
        attempt, deadline = args[0], time.time() + float(args[1])
        while time.time() < deadline:
            if any(r.get("attempt_id") == attempt for r in jsonl("starts.jsonl")):
                return 0
            time.sleep(0.2)
        return 1
    elif cmd == "wait-heartbeat":  # python-expression timeout ; h = heartbeat dict
        expr, deadline = args[0], time.time() + float(args[1])
        since = time.time()
        while time.time() < deadline:
            hbs = jsonl("heartbeats.jsonl")
            if hbs:
                h = hbs[-1]
                if eval(expr, {}, {"h": h, "caps": h.get("capabilities") or [], "p": h.get("profile") or {}}):
                    print(json.dumps(h, sort_keys=True))
                    return 0
            time.sleep(0.5)
        print("NO-MATCH " + json.dumps(jsonl("heartbeats.jsonl")[-1:]))
        return 1
    elif cmd == "grant":  # job version sha size interp run_as state max_run args_json
        job, version, sha, size, interp, run_as, state, max_run, arguments = args
        rev = "55555555-5555-4555-8555-555555555555"
        a = json.loads(arguments)
        canon = json.dumps(a, sort_keys=True, separators=(",", ":"))
        snap = ("cronhub-local-snapshot/2\njob=%s\nrevision=%s\ndialect=%s\nrules=%d\nschedule=%s\ntimezone=%s\nscript=%s@sha256:%s\n"
                "interpreter=%s\nrun_as=%s\narguments=%s\npolicy=%s@%s\nttl=%d\nmax_run=%d\n") % (
            job, rev, "cronhub-5-field", 1, "* * * * *", "UTC", version, sha, interp, run_as, canon, "lab-policy", "1", 3600, int(max_run))
        g = {"job_id": job, "revision_id": rev, "state": state, "digest": hashlib.sha256(snap.encode()).hexdigest(),
             "schedule": "* * * * *", "timezone": "UTC", "dialect": "cronhub-5-field", "rules_version": 1, "tz_data_version": "lab",
             "policy_id": "lab-policy", "policy_version": "1", "offline_ttl_seconds": 3600, "task_kind": "script",
             "script": {"version_id": version, "sha256": sha, "interpreter": interp, "size": int(size)}, "run_as": run_as,
             "arguments": a, "max_run_seconds": int(max_run)}
        path = os.path.join(CTL, "grants.json")
        json.dump([g], open(path + ".tmp", "w"))
        os.rename(path + ".tmp", path)
    elif cmd == "wait-report":  # job status timeout [after_iso]
        job, status, deadline = args[0], args[1], time.time() + float(args[2])
        while time.time() < deadline:
            for r in jsonl("reports.jsonl"):
                if r.get("job_id") == job and r.get("status") == status:
                    print(json.dumps(r, sort_keys=True))
                    return 0
            time.sleep(1)
        print("NO-REPORT " + json.dumps(jsonl("reports.jsonl")[-3:]))
        return 1
    return 0

if __name__ == "__main__":
    sys.exit(main() or 0)
