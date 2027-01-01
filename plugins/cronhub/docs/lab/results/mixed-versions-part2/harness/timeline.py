import sys, json, subprocess
# timeline.py <attempt id>... : merged per-attempt request timeline of both replicas (UTC time, replica, step, status)
proj='cronhub-mix2'
rows=[]
ids=sys.argv[1:]
for rep in ('old','new'):
    out=subprocess.run(['docker','logs',f'{proj}-webkit-{rep}-1'],capture_output=True,text=True)
    for line in (out.stdout+out.stderr).splitlines():
        if '"http request"' not in line: continue
        try: d=json.loads(line)
        except Exception: continue
        p=d.get('path','')
        for a in ids:
            if '/attempts/'+a+'/' in p:
                rows.append((d['time'],a[:8],rep,p.split(a+'/')[1],d['status']))
rows.sort()
last={}
for t,a,rep,step,st in rows:
    print(f"  {t[11:23]} attempt {a} replica-{rep} {step} {st}")
