#!/usr/bin/env python3
# LAB ONLY, defensive permission probes. Each probe makes one permission-checked call and reports the errno; nothing is
# written, no payload is sent except where named. Run inside a copy of a runner unit sandbox (same user, bounding set,
# mounts, seccomp). Output: one line "PROBE {json}".
#   probe3.py id|all [--pid1-sig N] [--root-pid P] [--user-pid P] [--journal] [--statefile PATH]
import errno, json, os, signal, socket, sys

def caps():
    out = {"uid": os.getuid(), "gid": os.getgid(), "groups": sorted(os.getgroups())}
    for line in open("/proc/self/status"):
        if line.startswith(("CapBnd", "CapEff", "CapPrm", "NoNewPrivs", "Seccomp:")):
            k, v = line.split(":", 1); out[k] = v.strip()
    return out

def res(fn):
    try:
        r = fn()
        return "ok" if r is None else str(r)
    except OSError as e:
        return errno.errorcode.get(e.errno, str(e.errno))

def connect(path, send=None):
    def f():
        s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.settimeout(2)
        try:
            s.connect(path)
            if send:
                s.sendall(send); return "ok:" + s.recv(300).decode(errors="replace").replace("\x00", "|")[:120]
        finally:
            s.close()
    return res(f)

def openmode(path, flags):
    def f():
        fd = os.open(path, flags); os.close(fd)
    return res(f)

def main():
    a = sys.argv[1:]
    mode = a.pop(0)
    opt = {}
    while a:
        k = a.pop(0)
        opt[k] = True if k == "--journal" else a.pop(0)
    out = caps()
    if mode == "id":
        print("PROBE " + json.dumps(out, sort_keys=True)); return
    p = {}
    p["kill0_pid1"] = res(lambda: os.kill(1, 0))
    if "--root-pid" in opt: p["kill0_root_process"] = res(lambda: os.kill(int(opt["--root-pid"]), 0))
    p["kill0_all_minus1"] = res(lambda: os.kill(-1, 0))
    # Further signals to PID 1 only when kill(1,0) was refused (EPERM): then the signal must be refused too. Never sent when kill(1,0)
    # succeeded (a runner that may signal PID 1 must not be probed with a signal that acts: RTMIN+1 would isolate rescue.target).
    if "--pid1-sig" in opt and p["kill0_pid1"] == "EPERM":
        for n in (int(x) for x in opt["--pid1-sig"].split(",")):  # +22 only: systemd's debug log level, restored by +23
            p["kill_pid1_rtmin%d" % n] = res(lambda n=n: os.kill(1, signal.SIGRTMIN + n))
    for name, path in (("bus", "/run/dbus/system_bus_socket"), ("systemd_private", "/run/systemd/private")):
        p["connect_" + name] = connect(path)
    if "--user-pid" in opt:  # F1 route without setfsuid: the /proc/<pid>/root view of another user's process
        up = opt["--user-pid"]
        p["connect_bus_via_proc_root"] = connect("/proc/%s/root/run/dbus/system_bus_socket" % up)
        p["open_w_rootfile_via_proc_root"] = openmode("/proc/%s/root/etc/passwd" % up, os.O_WRONLY)  # no data written
        p["open_w_userfile_via_proc_root"] = openmode("/proc/%s/root/srv/lab-work/userfile" % up, os.O_WRONLY)
    p["connect_docker_sock"] = connect("/run/docker.sock")
    p["read_ssh_host_key"] = openmode("/etc/ssh/ssh_host_ed25519_key", os.O_RDONLY)
    p["read_shadow"] = openmode("/etc/shadow", os.O_RDONLY)
    if "--journal" in opt:  # connect only, nothing is sent
        p["connect_journal_varlink"] = connect("/run/systemd/journal/io.systemd.journal")
    if "--statefile" in opt:
        def suid():
            f = opt["--statefile"]; open(f, "w").close(); os.chmod(f, 0o4755)
        p["chmod_u_s_statefile"] = res(suid)
    out["probes"] = p
    print("PROBE " + json.dumps(out, sort_keys=True))

main()
