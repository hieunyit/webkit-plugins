#!/usr/bin/env python3
# LAB ONLY: runs as ExecStart of a temporary drop-in of webkit-runner.service (so the launcher sees its one allowed peer:
# uid 0 in that unit's cgroup) and sends the requests given in LCALL_REQUESTS (JSON list) to the launcher, one connection
# each, printing "LCALL <request> -> <reply>". Used for the launcher/1 refusal test (T21) and the launcher/2 features reply.
import json, socket, sys

SOCK = "/run/cronhub-task-launcher.sock"

def call(req):
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(10)
    s.connect(SOCK)
    s.sendall(json.dumps(req).encode())
    s.shutdown(socket.SHUT_WR)
    data = b""
    while True:
        chunk = s.recv(4096)
        if not chunk:
            break
        data += chunk
    s.close()
    return data.decode()

for req in json.load(open(sys.argv[1])):
    try:
        print("LCALL %s -> %s" % (json.dumps(req, sort_keys=True), call(req).strip()))
    except OSError as e:
        print("LCALL %s -> ERROR %s" % (json.dumps(req, sort_keys=True), e))
