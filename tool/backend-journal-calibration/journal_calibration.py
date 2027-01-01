#!/usr/bin/env python3
"""Synthetic journal scale calibration; actual B/C binary local-only GET."""
import argparse, collections, concurrent.futures, csv, hashlib, http.client, json
import math, os, pathlib, secrets, shutil, signal, socket, subprocess, threading, time
import urllib.parse
import http_baseline as a

B="95f181b0c46267a75a6fcb4bc8c13a0242d88dbe"
C="54cea72f2583f3c5fa2456af07244b5fa98d4b6e"
KNOWN="msk-osm-relation-5969167"
UNKNOWN="msk-osm-relation-1359372"
def req(x,msg):a.require(x,msg)
def q(path,**kw):return path+"?"+urllib.parse.urlencode(kw)
def digest(b):return hashlib.sha256(b).hexdigest()
def normalized(x):
    if isinstance(x,dict):
        out={k:normalized(v) for k,v in x.items()}
        for k in ("research_sources",):
            if isinstance(out.get(k),list):out[k]=sorted(out[k],key=lambda v:json.dumps(v,sort_keys=True,ensure_ascii=False))
        return out
    if isinstance(x,list):return [normalized(v) for v in x]
    return x
def signature(obj):return a.digest(normalized(obj))
class Client:
    def __init__(self,token):
        self.token=token;self.conn=None
    def close(self):
        if self.conn:self.conn.close();self.conn=None
    def get(self,path):
        parsed=urllib.parse.urlsplit(path)
        req(not parsed.scheme and not parsed.netloc and not parsed.fragment,"not local")
        req(parsed.path in ("/test","/v1/version","/v1/city/houses") or parsed.path.startswith(("/v1/feature/","/v1/building-research/")) and len(parsed.path.split("/"))==4,"unexpected read")
        if self.conn is None:self.conn=http.client.HTTPConnection("127.0.0.1",18080,timeout=20)
        headers={"Accept":"application/json","Accept-Encoding":"identity","User-Agent":"Steria-synthetic-journal-calibration"}
        if self.token:headers["Authorization"]="Bearer "+self.token
        began=time.perf_counter()
        try:
            self.conn.request("GET",path,headers=headers);r=self.conn.getresponse();head=time.perf_counter()
            data=r.read();end=time.perf_counter()
            return r.status,data,(head-began)*1000,(end-began)*1000,r.getheader("Cache-Control","")
        except Exception:
            self.close();raise
def fact(obj):
    return (obj.get("building_facts") or {}).get("years") or {}
def visible(obj):return bool(fact(obj).get("value") or fact(obj).get("conflict"))
def route_set(meta):
    ids={"known":KNOWN,"unknown":UNKNOWN,"accuracy":meta["accuracy_id"],"conflict":meta["conflict_id"]}
    out=[]
    for label,id in ids.items():
        out.append({"family":"detail_"+label,"path":q("/v1/feature/"+id,city="msk"),"id":id,"kind":"detail","label":label})
        for accuracy in ("strict","expanded"):
            out.append({"family":"unified_"+label+"_"+accuracy,"path":q("/v1/building-research/"+id,city="msk",accuracy=accuracy),
                        "id":id,"kind":"unified","label":label,"accuracy":accuracy})
    out.extend([{"family":"feed_recent","path":q("/v1/city/houses",city="msk",offset=0,limit=20),"kind":"feed"},
                {"family":"feed_next","path":q("/v1/city/houses",city="msk",offset=20,limit=20),"kind":"feed"}])
    return out
def validate(obj,r,role,sz):
    if r["kind"]=="feed":
        req(isinstance(obj.get("houses"),list) and len(obj["houses"])>0,"empty recent feed")
        req(obj.get("total",0)>=len(obj["houses"]),"feed total")
        if role=="guest": req(not obj.get("featured_houses"),"unapproved featured media")
        return
    req(obj.get("city")=="msk" and (obj.get("id")==r["id"] or obj.get("requested_id")==r["id"]),"wrong card identity")
    if r["kind"]=="unified":
        req(obj.get("accuracy")==r["accuracy"],"accuracy mode wrong")
        if role=="owner":
            quota=obj.get("quota") or {};req(quota.get("owner")==True and quota.get("budget_remaining_milli_rub")==max(0,1000000-3000*sz["paid_today"]),"journal quota not loaded")
        else:
            req("quota" not in obj and not obj.get("entry_available") and not obj.get("search_available") and not obj.get("free_search_available"),"guest privilege leak")
    label=r["label"]
    if label=="known":
        req("1784" in str(fact(obj).get("value")),"Pashkov known year changed")
    if label=="unknown":
        req(not visible(obj),"frozen raw unknown fabricated year")
    if label=="accuracy" and r["kind"]=="unified":
        if sz["paid"]==0 or r["accuracy"]=="strict":req(not visible(obj),"unverified year exposed in strict/empty")
        else:
            req(fact(obj).get("value")=="1902" and any("steria-synthetic-calibration" in (x.get("source") or {}).get("url","") for x in fact(obj).get("sources",[])),
                "synthetic expanded claim unavailable")
    if label=="conflict" and r["kind"]=="unified":
        if sz["paid"]==0:req(not visible(obj),"empty journal fabricated conflict")
        else:req(fact(obj).get("conflict") and {x.get("value") for x in fact(obj).get("sources",[])}.issuperset({"1901","1902"}),"synthetic stored conflict unavailable")
def metrics(rows):
    valid=[x for x in rows if x["ok"]]
    t=[x["ms"] for x in valid]
    return {"n":len(rows),"valid":len(valid),"errors":len(rows)-len(valid),"timeouts":sum(r["timeout"] for r in rows),
      "p50_ms":a.percentile(t,.5),"p95_ms":a.percentile(t,.95) if len(t)>=20 else None,"p99_ms":a.percentile(t,.99) if len(t)>=100 else None,"max_ms":round(max(t),3) if t else None,
      "bytes_p50":a.percentile([r["bytes"] for r in valid],.5)}
def dump(out,name,obj):(out/name).write_text(json.dumps(obj,ensure_ascii=False,indent=2))
def csvwrite(out,name,rows):
    with open(out/name,"w",newline="") as f:w=csv.DictWriter(f,fieldnames=list(rows[0]));w.writeheader();w.writerows(rows)
def run(code,binary,sz,meta,work,out,compare=None):
    out.mkdir(parents=True,exist_ok=True)
    state=work/(code+"-"+sz["name"]);state.mkdir()
    cache=state/"catalog";cache.mkdir()
    src=work/"journals"/(sz["name"]+".json")
    fixture=cache/"unified-research-v1.json";shutil.copyfile(src,fixture)
    req(digest(fixture.read_bytes())==sz["sha256"],"journal sha mismatch")
    secret=secrets.token_urlsafe(32);token=a.fixture_session(secret)
    env={"PATH":os.environ.get("PATH","/usr/bin:/bin"),"HOME":str(state),"PORT":"18080",
      "YANDEX_CLIENT_ID":"fixture-id","YANDEX_CLIENT_SECRET":secret,"OWNER_YANDEX_LOGIN":"benchmark-owner",
      "PUBLIC_URL":"http://127.0.0.1:18080","APP_URL":"http://127.0.0.1:18082",
      "GOMAXPROCS":"2","GOMEMLIMIT":"300MiB","MAP_DATA_DIR":str(work/"map-data"),"MAP_DATA_CACHE_DIR":str(cache),
      "MAP_RESEARCH_DIR":str(cache),"MAP_METROPOLISES_ENABLED":"true","MAP_NYC_ENABLED":"true","MAP_OSM_ENRICHMENT_ENABLED":"true",
      "AUTO_AI_EMERGENCY_OFF":"true","MAP_UNIFIED_BUILDING_RESEARCH_ENABLED":"false","MAP_UNIFIED_RESEARCH_OWNER_BUDGET_MILLI_RUB":"1000000",
      "YANDEX_API_KEY":"","YANDEX_FOLDER_ID":"","PICTURES_DIR":"","PUBLIC_READ_ONLY_ENABLED":"true","PUBLIC_READ_ONLY_MEDIA_APPROVED":"false"}
    log=open(out/"server-startup.log","wb");start=time.monotonic();proc=subprocess.Popen([binary],env=env,stdout=log,stderr=log)
    stop=threading.Event();resources=[];phase=["boot"]
    sampler=threading.Thread(target=a.sample_proc,args=(proc.pid,stop,resources,phase),daemon=True);sampler.start()
    rows=[];refs={};routeinfo={};coldfeed=None
    routes=route_set(meta)
    try:
        ready=None
        while time.monotonic()-start<180:
            req(proc.poll() is None,"server exited")
            k=Client(None)
            try:
                status,b,*_=k.get("/test")
                if status==200 and b==b"test":ready=time.monotonic()-start;break
            except OSError:pass
            finally:k.close()
            time.sleep(.05)
        req(ready is not None,"boot readiness timeout")
        c=Client(None);status,body,*_=c.get("/v1/version")
        req(status==200 and json.loads(body).get("version")=="0.42.0","wrong exact binary version")
        def one(phase_name, role, r, client, expected=None):
            row={"code":code,"size":sz["name"],"phase":phase_name,"role":role,"family":r["family"],"path":r["path"],"ok":False,"timeout":False,"status":0,"ms":None,"ttfb_ms":None,"bytes":0,"error":""}
            obj=None
            began=time.perf_counter()
            try:
                status,b,ttfb,ms,cache=client.get(r["path"])
                row.update(status=status,ms=ms,ttfb_ms=ttfb,bytes=len(b))
                req(status==200,"HTTP "+str(status));req("no-store" in cache,"cache mismatch")
                obj=json.loads(b);validate(obj,r,role,sz)
                if expected is not None:req(signature(obj)==expected,"semantic response changed")
                row["ok"]=True
            except (socket.timeout,TimeoutError):row.update(timeout=True,error="timeout",ms=(time.perf_counter()-began)*1000)
            except Exception as e:row.update(error=type(e).__name__+":"+str(e)[:180],ms=(time.perf_counter()-began)*1000 if row["ms"] is None else row["ms"])
            return row,obj
        phase[0]="cold_feed"
        recent=next(r for r in routes if r["family"]=="feed_recent")
        coldfeed,obj=one("cold_feed","guest",recent,c)
        rows.append(coldfeed);c.close()
        # If the first request timed out while building the revision cache,
        # record it honestly and let the local server settle before warm reads.
        if not coldfeed["ok"]:time.sleep(10)
        phase[0]="preflight"
        for role in ("owner","guest"):
            client=Client(token if role=="owner" else None)
            for r in routes:
                row,obj=one("preflight",role,r,client)
                rows.append(row);key=role+"/"+r["family"]
                if not row["ok"]:
                    # Persist diagnostic evidence before fail closed on an
                    # invalid journal, source/confidence, or mismatched contract.
                    dump(out,"preflight-failure.json",row)
                    req(False,"preflight failed "+key+" "+row["error"])
                refs[key]=signature(obj);routeinfo[key]={"path":r["path"],"semantic":refs[key],"bytes":row["bytes"]}
                if r["kind"]=="feed":routeinfo[key].update(total=obj.get("total"),rows=len(obj.get("houses",[])))
                if compare is not None:req(refs[key]==compare[key],"B/C synthetic semantic mismatch "+key)
            client.close()
        phase[0]="warm_sequential"
        for role in ("owner","guest"):
            client=Client(token if role=="owner" else None)
            for r in routes:
                for _ in range(25):
                    row,_=one("warm_sequential",role,r,client,refs[role+"/"+r["family"]]);rows.append(row)
            client.close()
        phase[0]="mixed_concurrency4"
        worklist=[(role,r) for role in ("owner","guest") for r in routes]*4
        def worker(arg):
            role,r=arg;client=Client(token if role=="owner" else None)
            try:return one("mixed_concurrency4",role,r,client,refs[role+"/"+r["family"]])[0]
            finally:client.close()
        with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:rows.extend(pool.map(worker,worklist))
        phase[0]="finish"
        groups=collections.defaultdict(list)
        for row in rows:groups[(row["phase"],row["role"],row["family"])].append(row)
        summary={"source_sha":B if code=="B" else C,"size":sz,"boot_ready_ms":round(ready*1000,3),
          "boot_peak_rss_mib":round(max((x["rss_kib"] for x in resources if x["phase"]=="boot"),default=0)/1024,2),
          "cold_feed":coldfeed,"routeinfo":routeinfo,"routes":[{"phase":p,"role":role,"family":f,**metrics(rs)} for (p,role,f),rs in sorted(groups.items())]}
        for p in ("warm_sequential","mixed_concurrency4"):
            rs=[r for r in resources if r["phase"]==p]
            summary[p+"_resources"]={"peak_rss_mib":round(max((r["rss_kib"] for r in rs),default=0)/1024,2),
               "cpu_seconds":round(rs[-1]["cpu_seconds"]-rs[0]["cpu_seconds"],3) if len(rs)>=2 else None}
        req(digest(fixture.read_bytes())==sz["sha256"],"read altered synthetic journal")
        summary["journal_read_unchanged"]=True
        dump(out,"summary.json",summary);csvwrite(out,"requests.csv",rows);csvwrite(out,"resources.csv",resources)
        return refs,summary
    finally:
        stop.set();sampler.join(timeout=2);proc.send_signal(signal.SIGTERM)
        try:proc.wait(timeout=15)
        except subprocess.TimeoutExpired:proc.kill();proc.wait()
        log.close()
def main():
    ap=argparse.ArgumentParser();ap.add_argument("--b-binary",required=True);ap.add_argument("--c-binary",required=True);ap.add_argument("--work",required=True)
    args=ap.parse_args();a.assert_isolated();work=pathlib.Path(args.work).resolve();out=work/"evidence"
    meta=json.loads((work/"journals/journal-meta.json").read_text())
    results={}
    for sz in meta["sizes"]:
        br,bs=run("B",args.b_binary,sz,meta,work,out/("B_"+sz["name"]))
        _,cs=run("C",args.c_binary,sz,meta,work,out/("C_"+sz["name"]),br)
        results[sz["name"]]={"B":bs,"C":cs}
    dump(out,"calibration-summary.json",{"fixture":meta,"results":results,"note":"Synthetic valid local claims and reservations only; no production journal, no actual spending or providers. Mock saves are same implementation fsync on local test disk; not Railway volume."})
if __name__=="__main__":main()
