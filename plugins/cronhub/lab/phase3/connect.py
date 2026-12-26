#!/usr/bin/env python3
# LAB ONLY: one connect() as the calling uid/gid/capabilities (nothing is sent); prints "CONNECT <path> ok|<errno name>".
# The product's exec socket is SOCK_SEQPACKET, the stand-in listener and docker.sock are SOCK_STREAM: EPROTOTYPE means "try the other type".
import errno, socket, sys
r = "?"
for kind in (socket.SOCK_STREAM, socket.SOCK_SEQPACKET):
    s = socket.socket(socket.AF_UNIX, kind); s.settimeout(2)
    try: s.connect(sys.argv[1]); r = "ok"
    except OSError as e: r = errno.errorcode.get(e.errno, str(e.errno))
    s.close()
    if r != "EPROTOTYPE": break
print("CONNECT %s %s" % (sys.argv[1], r))
