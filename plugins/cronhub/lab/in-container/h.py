# LAB helper (python3 -I). Subcommands: rec, mkjob, get
import json, os, sys, time
cmd = sys.argv[1]
if cmd == "rec":      # rec <out> <id> <status> <evidence>
    with open(sys.argv[2], "a") as f:
        f.write(json.dumps({"id": sys.argv[3], "status": sys.argv[4], "evidence": sys.argv[5]}) + "\n")
elif cmd == "mkjob":  # mkjob <dir> <name> <account> <scriptfile> [json-overrides]
    d, name, acct, sf = sys.argv[2:6]
    j = {"name": name, "account": acct, "script": open(sf).read(), "kind": "script", "deadline_seconds": 60, "kill_after_ms": 0}
    if len(sys.argv) > 6:
        j.update(json.loads(sys.argv[6]))
    res = os.path.join(os.path.dirname(d.rstrip("/")), "results", name + ".json")
    if os.path.exists(res):
        os.unlink(res)
    tmp = os.path.join(d, name + ".tmp")
    json.dump(j, open(tmp, "w"))
    os.rename(tmp, os.path.join(d, name + ".json"))
elif cmd == "get":    # get <file> <python expr on d>
    d = json.load(open(sys.argv[2]))
    print(eval(sys.argv[3], {}, {"d": d}))
