#!/usr/bin/env python3
# LAB ONLY: run inside a copy of the product webkit-runner.service sandbox (same user, capabilities, mounts, seccomp).
#   probe.py connect <pid>...   try every unit-management route, directly and through /proc/<pid>/root
#   probe.py race <seconds> <cgroup-substring>...   for <seconds>, try /proc/<pid>/root routes of every process whose
#                                                   cgroup contains a substring, as fast as possible (exec-to-prctl window)
import json, os, socket, sys, time

ROUTES = ["/run/dbus/system_bus_socket", "/run/systemd/private"]

def connect(path):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(1)
    try:
        s.connect(path)
        return "CONNECTED"
    except OSError as e:
        return "refused: " + (e.strerror or str(e))
    finally:
        s.close()

def main():
    mode = sys.argv[1]
    out = {"uid": os.getuid()}
    with open("/proc/self/status") as f:
        for line in f:
            if line.startswith(("CapBnd", "CapEff", "Seccomp", "NoNewPrivs")):
                k, v = line.split(":", 1)
                out[k] = v.strip()
    if mode == "connect":
        targets = ["1"] + sys.argv[2:]
        for r in ROUTES:
            out[r] = connect(r)
            for pid in targets:
                out["/proc/%s/root%s" % (pid, r)] = connect("/proc/%s/root%s" % (pid, r))
    else:
        seconds, subs = float(sys.argv[2]), sys.argv[3:]
        end, attempts, allowed, pids = time.time() + seconds, 0, [], set()
        while time.time() < end:
            for d in os.listdir("/proc"):
                if not d.isdigit():
                    continue
                try:
                    cg = open("/proc/%s/cgroup" % d).read()
                except OSError:
                    continue
                if not any(s in cg for s in subs):
                    continue
                pids.add(d)
                for r in ROUTES:
                    attempts += 1
                    if connect("/proc/%s/root%s" % (d, r)) == "CONNECTED":
                        allowed.append((d, r))
        out.update({"mode": "race", "attempts": attempts, "pids_seen": sorted(pids), "allowed": allowed})
    print("PROBE " + json.dumps(out, sort_keys=True))

main()
