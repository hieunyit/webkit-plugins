#!/usr/bin/env python3
# LAB ONLY: judges the saved parity scenarios (parity/<mode>/*.json) and prints one JSON line per proof.
import json, os, sys
res = sys.argv[1]

def load(mode, name):
    p = os.path.join(res, "parity", mode, name + ".json")
    return json.load(open(p)) if os.path.exists(p) else {}

def text(mode, name, ext):
    p = os.path.join(res, "parity", mode, name + "." + ext)
    return open(p).read().strip() if os.path.exists(p) else ""

def emit(pid, ok, ev):
    print(json.dumps({"proof": pid, "pass": bool(ok), "evidence": ev}))

modes = ["launcher", "in_process"]
# C01 outcomes, both modes
exp = {"ok": ("succeeded", 0), "fail": ("failed", 3), "sig": ("failed", None), "timeout": ("timed_out", None), "big": ("succeeded", 0)}
for m in modes:
    bad, ev = [], []
    for n, (st, code) in sorted(exp.items()):
        d = load(m, n)
        ev.append("%s=%s/%s" % (n, d.get("status"), d.get("exit_code")))
        if d.get("status") != st or (code is not None and d.get("exit_code") != code):
            bad.append(n)
    secs = text(m, "timeout", "seconds")
    ev.append("timeout_after=%ss" % secs)
    if not secs or not (4 <= float(secs) <= 20):
        bad.append("timeout-seconds")
    ok = load(m, "ok").get("log", "")
    if not all(x in ok for x in ("out-1", "err-1", "out-2")):
        bad.append("ok-log-lines")
    big = load(m, "big")
    if not (big.get("log_truncated") is True and big.get("log", "").startswith("line-0-")):
        bad.append("big-head")
    ev.append("big: truncated=%s len=%d head=%r tail=%r" % (big.get("log_truncated"), len(big.get("log", "")), big.get("log", "")[:12], big.get("log", "")[-30:]))
    emit("C01-outcomes-" + m, not bad, "; ".join(ev) + ("; BAD: %s" % bad if bad else ""))
# C02 log parity between modes
diffs, same = [], []
for n in ("ok", "fail", "sig", "big", "write"):
    a, b = load("launcher", n), load("in_process", n)
    if all(a.get(k) == b.get(k) for k in ("status", "exit_code", "log", "log_truncated")):
        same.append(n)
    else:
        diffs.append({"scenario": n, "launcher": dict((k, a.get(k)) for k in ("status", "exit_code", "log_truncated")), "in_process": dict((k, b.get(k)) for k in ("status", "exit_code", "log_truncated")),
                      "log_launcher": a.get("log", "")[:600], "log_in_process": b.get("log", "")[:600]})
emit("C02-log-parity", not diffs, "byte-identical status/exit/log/truncation: %s; different: %s" % (same, json.dumps(diffs, sort_keys=True)))
# C03 cancel
for m in modes:
    d, after, secs = load(m, "cancel"), text(m, "cancel", "after"), text(m, "cancel", "seconds")
    ok = d.get("status") == "cancelled" and "task-gone" in after and after.split("units:")[1].split("\n")[0].strip() == ""
    emit("C03-cancel-" + m, ok, "status=%s after %ss; %s" % (d.get("status"), secs, after.replace("\n", " | ")))
# C04 writes
for m in modes:
    log = load(m, "write").get("log", "")
    view = text(m, "write", "host-view").replace("\n", " ")
    ok = ("/srv/labrw=writable" in log and "/srv/labother=denied" in log and "/etc=denied" in log and "/srv/labacct=denied" in log
          and "labrw: lab-write-probe" in view and view.strip().endswith("labother:"))
    emit("C04-write-paths-" + m, ok, "log=%r host-view=%r" % (log, view))
# C05 root
for m in modes:
    r, den = load(m, "root"), load(m, "root-denied")
    ok = r.get("status") == "succeeded" and "uid=0" in r.get("log", "") and "/etc=writable" in r.get("log", "") and text(m, "root", "etc-file") == "yes" and den.get("status") == "policy_denied"
    emit("C05-root-" + m, ok, "root=%s %r etc-file=%s; with deny-root: %s/%s" % (r.get("status"), r.get("log", "")[:90], text(m, "root", "etc-file"), den.get("status"), den.get("reason")))
# C07 bus hiding
for m in modes:
    nr, rt = load(m, "bus").get("log", ""), load(m, "rootbus").get("log", "")
    ok = ("/run/dbus/system_bus_socket=absent" in nr and "bus-socket=none" in nr and "system_bus_socket" not in nr.split("dbus-dir:")[1] and "/run/systemd/private=absent" in nr
          and "uid=0" in rt and "/run/dbus/system_bus_socket=present" in rt and "bus-socket=reachable-socket" in rt)
    emit("C07-bus-" + m, ok, "non-root: %r | root: %r" % (" ".join(nr.split("\n")[1:6]), " ".join(rt.split("\n")[1:6])))
# C06 T21 and L8 (launcher only)
t = open(os.path.join(res, "t21-lcall.txt")).read() if os.path.exists(os.path.join(res, "t21-lcall.txt")) else ""
v1 = [l for l in t.splitlines() if l.startswith("LCALL") and '"v": 1' in l.split("->")[0]]
unk = [l for l in t.splitlines() if l.startswith("LCALL") and "no.such" in l]
feat = [l for l in t.splitlines() if l.startswith("LCALL") and '"op": "features"' in l]
ok = bool(v1) and "config_refused" in v1[0] and bool(unk) and "unknown_task" in unk[0] and bool(feat) and '"ok":true' in feat[0].replace(" ", "")
emit("C06-T21-v1-catalog-refused", ok, "v1 catalog start -> %s | v2 unknown task -> %s | v2 features -> %s" % (v1[0].split("->")[1].strip() if v1 else None, unk[0].split("->")[1].strip() if unk else None, feat[0].split("->")[1].strip() if feat else None))
u = open(os.path.join(res, "l8-task-unit.txt")).read() if os.path.exists(os.path.join(res, "l8-task-unit.txt")) else ""
caps = [l for l in u.splitlines() if l.startswith("CapabilityBoundingSet=")]
j0600 = load("launcher", "ok-runnerjson-0600")
mode0600 = open(os.path.join(res, "l8-runnerjson-mode.txt")).read() if os.path.exists(os.path.join(res, "l8-runnerjson-mode.txt")) else ""
ok = ("--task-id" in u and "c.sleep" in u and "ActiveState=active" in u and caps and "cap_dac_override" not in caps[0] and "ProtectSystem=strict" in u
      and j0600.get("status") == "succeeded" and "uid=" in j0600.get("log", "") and "600 root" in mode0600)
emit("L8-helper-reads-runnerjson-in-nonroot-unit", ok, "unit: %s | %s: %s, %r" % (
    " ".join(l for l in u.splitlines() if l.split("=")[0] in ("ActiveState", "User", "ProtectSystem", "CapabilityBoundingSet", "ReadWritePaths", "NoNewPrivileges"))[:400], mode0600.strip(), j0600.get("status"), j0600.get("log", "")[:60]))
