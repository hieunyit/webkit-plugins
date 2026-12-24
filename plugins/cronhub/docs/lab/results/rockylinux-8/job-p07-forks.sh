import os, time
pids = []
fail = None
for i in range(300):
    try:
        p = os.fork()
    except OSError as e:
        fail = (i, str(e)); break
    if p == 0:
        time.sleep(30); os._exit(0)
    pids.append(p)
print("forked", len(pids), "first failure", fail)
for p in pids:
    os.kill(p, 9)