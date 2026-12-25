#!/usr/bin/env python3
# LAB ONLY: stand-in for the runner's exec socket in the fixture runs. Listens on a unix socket (mode 0660, the Phase 3
# value) and closes every connection; the only thing under test is who may connect, not what is said.
#   listener.py /run/webkit-runner/exec.sock
import os, socket, sys
path = sys.argv[1]
try: os.unlink(path)
except FileNotFoundError: pass
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.bind(path); os.chmod(path, 0o660); s.listen(8)
while True:
    c, _ = s.accept(); c.close()
