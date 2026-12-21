import json, math, statistics, sys, time, urllib.parse, urllib.request
BIAS=(-6.9175,107.6191)
JAVA_ONLY = False
def hav(a,b,c,d):
    R=6371000;p=math.pi/180
    x=math.sin((c-a)*p/2)**2+math.cos(a*p)*math.cos(c*p)*math.sin((d-b)*p/2)**2
    return 2*R*math.asin(math.sqrt(x))
def get(url, timeout=20):
    t=time.time()
    req=urllib.request.Request(url, headers={'User-Agent':'geocode-benchmark/1.0'})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            body=json.load(r)
        return body, (time.time()-t)*1000, None
    except Exception as e:
        return None, (time.time()-t)*1000, str(e)[:80]
import re
ABBR=[(r'(?i)\bjl\.?(\s|$)',r'Jalan\1'),(r'(?i)\bgg\.?(\s|$)',r'Gang\1'),(r'(?i)\bkp\.?(\s|$)',r'Kampung\1'),(r'(?i)\bkomp\.?(\s|$)',r'Komplek\1'),(r'(?i)\bperum\.?(\s|$)',r'Perumahan\1'),(r'(?i)\bkel\.?(\s|$)',r'Kelurahan\1'),(r'(?i)\bkec\.?(\s|$)',r'Kecamatan\1'),(r'(?i)\bkab\.?(\s|$)',r'Kabupaten\1'),(r'(?i)\bno\.?\s*(\d)',r'Nomor \1')]
def expand(q):
    q=' '.join(q.split())
    for a,b in ABBR: q=re.sub(a,b,q)
    return q
def pelias(q):
    q=expand(q)
    u='http://localhost:4000/v1/autocomplete?'+urllib.parse.urlencode({'text':q,'boundary.country':'ID','focus.point.lat':BIAS[0],'focus.point.lon':BIAS[1],'size':5})
    b,ms,err=get(u)
    out=[]
    for f in (b or {}).get('features',[]):
        lon,lat=f['geometry']['coordinates'];p=f['properties']
        out.append((lat,lon,p.get('label','')))
    return out,ms,err
PHOTON_LOCAL='http://127.0.0.1:2322/api/?'
def photon_local(q): return photon(q, base=PHOTON_LOCAL)
def photon(q, base='https://photon.komoot.io/api/?'):
    u=base+urllib.parse.urlencode({'q':q,'lat':BIAS[0],'lon':BIAS[1],'limit':10,'lang':'en'})
    b,ms,err=get(u)
    out=[]
    for f in (b or {}).get('features',[]):
        p=f['properties']
        if p.get('countrycode','').upper()!='ID': continue
        lon,lat=f['geometry']['coordinates']
        label=', '.join(x for x in [p.get('name'),p.get('street'),p.get('district'),p.get('city'),p.get('county'),p.get('state')] if x)
        out.append((lat,lon,label))
    return out[:5],ms,err
rows=[l.rstrip('\n').split('\t') for l in open(sys.argv[1]) if l.strip()]
import os
PROV={'pelias':pelias,'photon':photon,'photon_local':photon_local}
SEL=os.environ.get('PROVIDERS','pelias,photon').split(',')
res={k:[] for k in SEL}
for i,(q,cat,la,lo,tol,city) in enumerate(rows):
    la,lo,tol=float(la),float(lo),float(tol)
    for name,fn in ((k,PROV[k]) for k in SEL):
        out,ms,err=fn(q)
        d=[hav(la,lo,r[0],r[1]) for r in out]
        res[name].append(dict(q=q,cat=cat,city=city,n=len(out),err=err,ms=ms,top1=bool(d and d[0]<=tol),top5=any(x<=tol for x in d),
            admin=bool(out and city.lower() in out[0][2].lower()),d1=d[0] if d else None,label=out[0][2] if out else None))
    if 'photon' in SEL: time.sleep(0.6)  # politeness toward the public instance only
json.dump(res,open(sys.argv[2],'w'),ensure_ascii=False,indent=1)
def summ(items,name):
    n=len(items);ok=sum(1 for x in items if x['n']>0);t1=sum(x['top1'] for x in items);t5=sum(x['top5'] for x in items)
    ad=sum(x['admin'] for x in items);er=sum(1 for x in items if x['err']);ms=sorted(x['ms'] for x in items)
    p95=ms[int(0.95*(len(ms)-1))] if ms else 0
    return f"{name:7s} n={n} success={ok/n:.0%} top1={t1/n:.0%} top5={t5/n:.0%} admin(top1 contains expected city)={ad/n:.0%} median={statistics.median(ms):.0f}ms p95={p95:.0f}ms errors={er}"
for name in res: print(summ(res[name],name))
inj=[i for i,r in enumerate(rows) if r[1]!='outside_java']
print('-- excluding outside_java:')
for name in res: print(summ([res[name][i] for i in inj],name))
cats=sorted(set(r[1] for r in rows))
print('-- by category (top5 pelias/photon):')
for c in cats:
    ix=[i for i,r in enumerate(rows) if r[1]==c]
    print(f"{c:13s} n={len(ix):2d} "+' '.join(f"{k}={sum(res[k][i]['top5'] for i in ix)}/{len(ix)}" for k in SEL))
