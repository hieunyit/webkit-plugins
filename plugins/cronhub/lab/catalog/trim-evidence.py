#!/usr/bin/env python3
# LAB ONLY: trims one raw result directory of lab/catalog/run.sh to what the report cites (about 100 KB per distro):
# drops center/ (the fake center's raw logs) and journal.txt, keeps a distilled heartbeat history, the Local reports and
# the launcher's refusals, and scrubs host paths. Usage: trim-evidence.py <raw-dir> <out-dir>
import json, os, re, shutil, sys

src, dst = sys.argv[1], sys.argv[2]
shutil.rmtree(dst, ignore_errors=True)
shutil.copytree(src, dst, ignore=shutil.ignore_patterns("center", "journal.txt", "boot-failed-units.txt", ".*"))

def jsonl(path):
    if not os.path.exists(path):
        return []
    with open(path) as f:
        return [json.loads(l) for l in f if l.strip()]

# heartbeat history: one line per change of (capabilities, tasks, launcher profile flag)
last, out = None, []
for h in jsonl(os.path.join(src, "center", "heartbeats.jsonl")):
    key = json.dumps([h.get("capabilities"), h.get("tasks"), (h.get("profile") or {}).get("launcher")], sort_keys=True)
    if key != last:
        out.append({"at": h["at"], "launcher_caps": [c for c in h.get("capabilities") or [] if "launcher" in c], "tasks": len(h.get("tasks") or []),
                    "profile_launcher": (h.get("profile") or {}).get("launcher"), "profile_root": (h.get("profile") or {}).get("root")})
        last = key
with open(os.path.join(dst, "heartbeat-changes.jsonl"), "w") as f:
    for o in out:
        f.write(json.dumps(o, sort_keys=True) + "\n")
with open(os.path.join(dst, "local-reports.jsonl"), "w") as f:
    for r in jsonl(os.path.join(src, "center", "reports.jsonl")):
        f.write(json.dumps({"at": r.get("at"), "job_id": r.get("job_id"), "status": r.get("status"), "reason": r.get("reason"), "exit_code": r.get("exit_code")}, sort_keys=True) + "\n")
jp = os.path.join(src, "journal.txt")
if os.path.exists(jp):
    lines = open(jp, errors="replace").read().splitlines()
    keep = [l for l in lines if "launcher: v=" in l and not re.search(r"outcome=ok\b", l)] + [l for l in lines if "unsupported_version" in l or "task launcher" in l and "unavailable" in l]
    keep = sorted(set(keep))[:80]
    with open(os.path.join(dst, "journal-launcher-excerpt.txt"), "w") as f:
        f.write("\n".join(keep) + "\n")
# scrub: no host paths in the evidence
for root, _, files in os.walk(dst):
    for n in files:
        p = os.path.join(root, n)
        try:
            t = open(p).read()
        except (UnicodeDecodeError, OSError):
            continue
        t2 = re.sub(r"/home/[A-Za-z0-9_.-]+", "<home>", t)
        if t2 != t:
            open(p, "w").write(t2)
