import sys, json, re, collections
# usage: reqs.py <from ISO> <to ISO> [route-regex] < docker logs   -> per route: count, statuses, max/avg duration_ms; with -v every line
args=[a for a in sys.argv[1:] if a!='-v']; verbose='-v' in sys.argv
lo,hi=args[0],args[1]; rx=re.compile(args[2]) if len(args)>2 else None
agg=collections.OrderedDict()
for line in sys.stdin:
    try: d=json.loads(line)
    except Exception: continue
    if d.get('msg')!='http request' or d.get('module')!='cronhub': continue
    t=d['time']
    if t<lo or t>hi: continue
    route=d.get('route','')
    route=route.replace('/api/v1/cronhub/','')
    if rx and not rx.search(route): continue
    p=d.get('path','')
    if verbose: print(t[11:23], d['status'], d.get('duration_ms'), route, p.split('/attempts/')[1] if '/attempts/' in p else '')
    k=(route)
    a=agg.setdefault(k,{'n':0,'st':collections.Counter(),'max':0,'sum':0})
    a['n']+=1; a['st'][d['status']]+=1; a['max']=max(a['max'],d.get('duration_ms',0)); a['sum']+=d.get('duration_ms',0)
for k,a in agg.items():
    print(f"  {k}: n={a['n']} status={dict(a['st'])} max_ms={a['max']} avg_ms={a['sum']/a['n']:.1f}")
