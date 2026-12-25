#!/usr/bin/env python3
# LAB ONLY: one connect() as the calling uid/gid/capabilities; prints "CONNECT <path> ok|<errno name>".
import errno, socket, sys
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.settimeout(2)
try: s.connect(sys.argv[1]); r = "ok"
except OSError as e: r = errno.errorcode.get(e.errno, str(e.errno))
print("CONNECT %s %s" % (sys.argv[1], r))
