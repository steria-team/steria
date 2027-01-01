#!/usr/bin/env python3
"""Paired exact public B / optimized C; benchmark only, same runner."""
import argparse, base64, collections, concurrent.futures, csv, hashlib, hmac
import http.client, json, math, os, pathlib, random, secrets, signal, socket
import subprocess, threading, time, urllib.parse
import http_baseline as a

A_SHA=a.BASE
B_SHA="95f181b0c46267a75a6fcb4bc8c13a0242d88dbe"
C_SHA="54cea72f2583f3c5fa2456af07244b5fa98d4b6e"
SPB_IDS=["46c21a0ced64be76","7fd8c1b7e10cc830","6e75632ccf52d10a","3687ee9f01feb47a","ea9997a76d5d3f25","7c336ebedd2670a4","c8fb799958d5ecab"]
FORBIDDEN={"photo_reference","quota","trace","traces","research_block_reason","research_refresh_available",
           "entry_available","auto_photo_available","yandex_photo_search_available","photo_search_available",
           "owner_secret","token","session","provider_trace","research_stage"}
def req(ok,msg): a.require(ok,msg)
def payload(path, client):
    code,body,ttfb,ms,headers=client.get(path)
    req(code==200,"HTTP "+str(code)+" "+path)
    req("no-store" in headers.get("cache-control","") and "authorization" in headers.get("vary","").lower(),"cache headers "+path)
    return json.loads(body),{"ms":ms,"ttfb_ms":ttfb,"bytes":len(body),"sha256":hashlib.sha256(body).hexdigest(),"cache":headers.get("cache-control"),"vary":headers.get("vary")}
class Client(a.Client):
    def get(self,path):
        a.permitted(path)
        port=a.PHOTO_PORT if path=="/fixture-photo.png" else a.PORT
        c=self.conns.setdefault(port,http.client.HTTPConnection("127.0.0.1",port,timeout=10))
        headers={"Accept":"application/json","Accept-Encoding":"identity","User-Agent":"Steria-isolated-paired/2"}
        if self.token and port==a.PORT: headers["Authorization"]="Bearer "+self.token
        t=time.perf_counter()
        try:
            c.request("GET",path,headers=headers);r=c.getresponse();head=time.perf_counter()
            body=r.read();done=time.perf_counter()
            return r.status,body,(head-t)*1000,(done-t)*1000,{k.lower():v for k,v in r.getheaders()}
        except Exception:
            c.close();self.conns.pop(port,None);raise
def token_for(secret,person):
    prk=hmac.digest(bytes(32),secret.encode(),"sha256")
    key=hmac.digest(prk,b"steria sign-in v1"+bytes([1]),"sha256")
    mac=lambda purpose,data:hmac.digest(key,(purpose+"\n"+data).encode(),"sha256")
    login=mac("login","yandex:"+person)[:16].hex()
    claims=a.b64(json.dumps({"u":"synthetic-"+person,"l":login,"e":int(time.time())+3600},separators=(",",":")).encode())
    return claims+"."+a.b64(mac("session",claims))
def gate(method,path,token=None):
    # Only these local preflight cases, never an authenticated mutation or OAuth.
    allowed={"/v1/cities","/v1/research/quota","/v1/feature/msk-osm-relation-5969167/research"}
    req(urllib.parse.urlsplit(path).path in allowed,"gate path")
    req(method=="GET" or method=="POST" and token in (None,"visitor-placeholder"),"gate method")
    c=http.client.HTTPConnection("127.0.0.1",a.PORT,timeout=10)
    h={"Authorization":"Bearer "+token} if token else {}
    if token=="visitor-placeholder": raise ValueError("placeholder must not dispatch")
    try:
        c.request(method,path,headers=h);r=c.getresponse();b=r.read();return r.status,b
    finally:c.close()
def guest_post_denied(path,visitor):
    req(path=="/v1/feature/msk-osm-relation-5969167/research?city=msk","unexpected mutation probe")
    out=[]
    for token,code in ((None,401),(visitor,403)):
        c=http.client.HTTPConnection("127.0.0.1",a.PORT,timeout=10)
        try:
            h={"Authorization":"Bearer "+token} if token else {}
            c.request("POST",path,body=b"",headers=h);r=c.getresponse();r.read()
            req(r.status==code,"guest mutation not denied before provider");out.append(r.status)
        finally:c.close()
    return out
def media_refs(obj):
    out=[]
    def walk(x):
        if isinstance(x,dict):
            p=x.get("photo")
            if isinstance(p,dict) and p.get("url"):
                out.append(("photo",p.get("url"),p.get("page"),p.get("author"),p.get("license")))
            for k in ("illustration","illustration_beta","illustration_approximate"):
                if isinstance(x.get(k),str) and x[k]: out.append((k,x[k]))
            for v in x.values(): walk(v)
        elif isinstance(x,list):
            for v in x: walk(v)
    walk(obj);return out
def safe_public(obj):
    req(not media_refs(obj),"public media exposed without approval")
    def walk(x):
        if isinstance(x,dict):
            req(not (set(x)&FORBIDDEN),"private field leaked")
            for v in x.values():walk(v)
        elif isinstance(x,list):
            for v in x:walk(v)
    walk(obj)
def text_equal_or_missing(old,new,label):
    if new not in ("",None): req(str(old).strip()==str(new).strip(),"changed public "+label)
def fact_subset(old,new):
    if not isinstance(old,dict):old={}
    if not isinstance(new,dict):new={}
    for key,g in new.items():
        if key not in a.FIELDS:continue
        o=old.get(key,{})
        os={(s.get("value"),(s.get("source") or {}).get("url")) for s in o.get("sources",[]) if isinstance(s,dict)}
        gs={(s.get("value"),(s.get("source") or {}).get("url")) for s in g.get("sources",[]) if isinstance(s,dict)}
        req(gs.issubset(os),"new unbacked public claim "+key)
        if g.get("value"):
            req(g["value"]==o.get("value") or g["value"] in {v for v,_ in os},"new public primary fact "+key)
        if g.get("conflict"):req(o.get("conflict"),"new public conflict "+key)
def house_compare(old,new,spb=False):
    req(isinstance(old,dict) and isinstance(new,dict),"missing public house")
    for k in ("lat","lon","feature_id"):
        req(old.get(k)==new.get(k),"changed house identity "+k)
    if not spb:req(old.get("city_id")==new.get("city_id"),"changed house city")
    for k in ("r_name","r_adress","r_years_string","r_architect","r_style"):
        text_equal_or_missing(old.get(k),new.get(k),k)
    fact_subset(old.get("building_facts"),new.get("building_facts"))
def guest_core(family,old,new,city):
    safe_public(new)
    diff={"empty_catalog":False,"featured_removed":0,"meaningful_hidden":0,"facts_removed":0}
    if family=="cities":
        req(a.semantic(family,old,city)==a.semantic(family,new,city),"public city set/count changed")
    elif family=="map":
        oo=old["features"];gg=new["features"]
        req([x["id"] for x in oo]==[x["id"] for x in gg] and old.get("truncated")==new.get("truncated"),"public viewport identity changed")
        for x,y in zip(oo,gg):
            req(x["geometry"]==y["geometry"],"public geometry changed")
            p,q=x["properties"],y["properties"]
            req(not q.get("has_meaningful_info") or p.get("has_meaningful_info"),"new map info in guest")
            req(q.get("source")==p.get("source"),"map source changed")
            diff["meaningful_hidden"]+=bool(p.get("has_meaningful_info") and not q.get("has_meaningful_info"))
            for k in ("name","address","legacy_id"):text_equal_or_missing(p.get(k),q.get(k),k)
    elif family.startswith("catalog"):
        oo=old["houses"];gg=new["houses"]
        req(len(oo)==len(gg) and old["total"]==new["total"] and old.get("next_offset")==new.get("next_offset"),"ordinary public catalog changed")
        for x,y in zip(oo,gg):house_compare(x,y,city=="spb")
        oldf=old.get("featured_houses") or [];newf=new.get("featured_houses") or []
        req(not newf,"photo-only featured retained without approved media")
        diff["featured_removed"]=len(oldf)
        diff["empty_catalog"]=not gg and not newf
        if diff["empty_catalog"]:req(len(oo)==0 and old["total"]==0,"unexpected empty ordinary catalog")
    elif family=="suggest":
        oo=old["suggestions"];gg=new["suggestions"]
        req(len(oo)==len(gg) and gg,"suggestion count changed")
        for x,y in zip(oo,gg):
            for k in ("query","feature_id","city_id","type"):
                text_equal_or_missing(x.get(k),y.get(k),k)
            req(y.get("query"),"public suggestion query missing")
    elif family.startswith("detail"):
        req(old["id"]==new["id"] and old["city"]==new["city"] and old.get("lat")==new.get("lat") and old.get("lon")==new.get("lon"),"detail identity changed")
        for k in ("name","address"):text_equal_or_missing(old.get(k),new.get(k),k)
        fact_subset(old.get("building_facts") or (old.get("house") or {}).get("building_facts"),new.get("building_facts") or (new.get("house") or {}).get("building_facts"))
        if old.get("house") or new.get("house"):house_compare(old.get("house"),new.get("house"),city=="spb")
        req(new.get("photo_status")=="not_published","unexpected guest photo status")
        af=a.facts_signature(old.get("building_facts") or (old.get("house") or {}).get("building_facts"))
        bf=a.facts_signature(new.get("building_facts") or (new.get("house") or {}).get("building_facts"))
        diff["facts_removed"]=len(af)-len(bf)
        if family=="detail_known":req(a.meaningful(bf),"no useful public known card")
        else:req(not a.meaningful(bf),"generated fact on empty contour")
    elif family=="house":
        house_compare(old,new,city=="spb")
    else:raise ValueError("unexpected guest family "+family)
    return diff
def guest_sig(family,obj,city):
    safe_public(obj)
    if family=="guest_spb_feed":
        return {"rows":[{"id":h["legacy_id"],"house":a.identity_signature(h),"facts":a.facts_signature(h.get("building_facts"))} for h in obj["houses"]],
                "total":obj["total"],"next":obj.get("next_offset")}
    if family.startswith("catalog") and not obj.get("houses") and not obj.get("featured_houses"):
        req(obj.get("total")==0,"empty public ordinary feed inconsistent")
        return {"empty_expected":True,"total":0,"next":obj.get("next_offset")}
    return a.semantic(family,obj,city)
def plan(n):
    req(n%10==0,"balanced model requires blocks of 10")
    cities=list(a.CITIES)
    out=[]
    for j in range(n//10):
        maps={cities[(2*j)%5],cities[(2*j+1)%5]}
        for city in cities:
            out.extend([(city,"catalog"),(city,"map" if city in maps else "search")])
    random.Random(20270101+n).shuffle(out)
    req(collections.Counter(k for _,k in out)=={"catalog":n//2,"search":3*n//10,"map":n//5},"wrong phase mix")
    return out
def clean_fixture(f):
    # only frozen path/semantic digests, no reselection
    return {"schema":2,"original_fixture_sha256":f["original_fixture_sha256"],"original_artifact_id":f["original_artifact_id"],
            "cities":f["cities"],"scenarios":{city:{kind:[dict(r,common=r["family"]!="fixture_photo",useful=True) for r in routes] for kind,routes in kinds.items()} for city,kinds in f["scenarios"].items()}}
def get_routes(f):
    seen={}
    for city,kinds in f["scenarios"].items():
        for routes in kinds.values():
            for r in routes:
                if r["family"]!="fixture_photo":
                    seen.setdefault(r["path"],r)
    return seen
def stats(rows):
    valid=[r for r in rows if r["ok"]]
    t=[r["ms"] for r in valid]
    return {"n":len(rows),"valid":len(valid),"useful":sum(r["ok"] and r["useful"] for r in rows),
      "errors":len(rows)-len(valid),"timeouts":sum(r["timeout"] for r in rows),
      "p50_ms":a.percentile(t,.5),"p95_ms":a.percentile(t,.95) if len(t)>=20 else None,
      "p99_ms":a.percentile(t,.99) if len(t)>=100 else None,"max_ms":round(max(t),3) if t else None,
      "bytes":sum(r["bytes"] for r in valid),"ttfb_p95_ms":a.percentile([r["ttfb_ms"] for r in valid],.95) if len(t)>=20 else None}
def dump(out,name,obj):
    (out/name).write_text(json.dumps(obj,ensure_ascii=False,indent=2))
def csv_write(out,name,rows):
    with open(out/name,"w",newline="") as f:
        w=csv.DictWriter(f,fieldnames=list(rows[0]));w.writeheader();w.writerows(rows)
def mode_run(name,binary,code,version,public,audience,source_fixture,work,out,owner_ref=None,short=False,guest_ref=None):
    out.mkdir(parents=True,exist_ok=True)
    state=work/(name+"-runtime");state.mkdir()
    cache=state/"catalog";cache.mkdir()
    secret=secrets.token_urlsafe(32);token=token_for(secret,"benchmark-owner");visitor=token_for(secret,"benchmark-visitor")
    env={"PATH":os.environ.get("PATH","/usr/bin:/bin"),"HOME":str(state),"PORT":str(a.PORT),
         "YANDEX_CLIENT_ID":"fixture-id","YANDEX_CLIENT_SECRET":secret,"OWNER_YANDEX_LOGIN":"benchmark-owner",
         "PUBLIC_URL":"http://127.0.0.1:"+str(a.PORT),"APP_URL":"http://127.0.0.1:18082",
         "GOMEMLIMIT":"300MiB","GOMAXPROCS":"2","MAP_DATA_DIR":str(work/"map-data"),
         "MAP_DATA_CACHE_DIR":str(cache),"MAP_RESEARCH_DIR":str(cache),
         "MAP_METROPOLISES_ENABLED":"true","MAP_NYC_ENABLED":"true","MAP_OSM_ENRICHMENT_ENABLED":"true",
         "AUTO_AI_EMERGENCY_OFF":"true","MAP_UNIFIED_BUILDING_RESEARCH_ENABLED":"false",
         "YANDEX_API_KEY":"","YANDEX_FOLDER_ID":"","PICTURES_DIR":"",
         "PUBLIC_READ_ONLY_ENABLED":"true" if public else "false",
         "PUBLIC_READ_ONLY_MEDIA_APPROVED":"false","PUBLIC_READ_ONLY_MEDIA_DIR":""}
    log=open(out/"server-startup.log","wb");start=time.monotonic()
    proc=subprocess.Popen([binary],env=env,stdout=log,stderr=log)
    stop=threading.Event();resources=[];phase=["boot"]
    sampler=threading.Thread(target=a.sample_proc,args=(proc.pid,stop,resources,phase),daemon=True);sampler.start()
    rows=[];sessions=[];phases=[];gates={};references={};differences=[];guest_raw={}
    try:
        ready=None
        while time.monotonic()-start<180:
            req(proc.poll() is None,"server exited")
            c=Client(None)
            try:
                status,body,*_=c.get("/test")
                if status==200 and body==b"test":ready=time.monotonic()-start;break
            except OSError:pass
            finally:c.close()
            time.sleep(.05)
        req(ready is not None,"boot timeout")
        c=Client(token,audience);owner=Client(token)
        v,_,_,_,_=c.get("/v1/version")
        version_obj=json.loads(c.get("/v1/version")[1])
        req(v==200 and version_obj.get("version")==version,"wrong build")
        anon_status,anonbody=gate("GET","/v1/cities")
        gates["anonymous_cities"]=anon_status
        req(anon_status==(200 if public else 401),"wrong public mode")
        req(gate("GET","/v1/cities","invalid")[0]==401,"invalid session accepted")
        if public:
            gstatus,gbody=gate("GET","/v1/cities",visitor)
            req(gstatus==200 and json.loads(gbody)==json.loads(anonbody),"visitor not same as guest")
            gates["valid_nonowner_cities"]=gstatus
            gates["guest_quota"]=gate("GET","/v1/research/quota")[0]
            gates["nonowner_quota"]=gate("GET","/v1/research/quota",visitor)[0]
            req(gates["guest_quota"]==401 and gates["nonowner_quota"]==403,"private quota exposed")
            gates["owner_quota"]=gate("GET","/v1/research/quota",token)[0]
            req(gates["owner_quota"]==200,"owner quota unavailable")
            gates["mutation_denied"]=guest_post_denied("/v1/feature/msk-osm-relation-5969167/research?city=msk",visitor)
            gates["query_credentials_denied"]=gate("GET","/v1/cities?token=fixture")[0]
            req(gates["query_credentials_denied"]==400,"query credential accepted")
        phase[0]="first_reads"
        first=[]
        for path in ("/v1/cities",a.feed("msk"),a.viewport("msk"),a.detail("msk",a.CITIES["msk"][3]),a.suggest("msk","Тверская")):
            _,r=payload(path,c);first.append(dict(path=path,**r))
        phase[0]="fixture_preflight"
        fixture=clean_fixture(source_fixture)
        ref_routes=get_routes(fixture)
        if audience=="admin":
            for path,r in ref_routes.items():
                obj,meta=payload(path,c)
                sig=a.semantic(r["family"],obj,r["city"])
                req(a.digest(sig)==r["signature"],"frozen A signature mismatch "+path)
                references[path]=obj
                if owner_ref is not None:
                    req(media_refs(obj)==media_refs(owner_ref[path]),"owner media metadata changed "+path)
            # Exact known, no-owner B guest SPB feed preflight baseline for all seven.
            for ident in SPB_IDS:
                path="/v1/house/id/"+ident
                if path not in references:
                    obj,_=payload(path,c);references[path]=obj
                if owner_ref is not None and path in owner_ref:
                    req(a.identity_signature(references[path])==a.identity_signature(owner_ref[path])
                        and media_refs(references[path])==media_refs(owner_ref[path]),"legacy card changed "+ident)
        else:
            req(owner_ref is not None,"guest reference absent")
            # Preflight all shared paths once against same-run B owner facts.
            guest_by_path={}
            for path,r in ref_routes.items():
                obj,meta=payload(path,c)
                diff=guest_core(r["family"],owner_ref[path],obj,r["city"])
                sig=a.digest(guest_sig(r["family"],obj,r["city"]))
                guest_raw[path]=meta["sha256"]
                if guest_ref is not None: req(guest_ref[path]==guest_raw[path],"guest bytes changed "+path)
                guest_by_path[path]=(sig,not diff["empty_catalog"],guest_raw[path])
                differences.append(dict(path=path,family=r["family"],city=r["city"],owner_media=len(media_refs(owner_ref[path])),
                                  guest_media=len(media_refs(obj)),**diff))
            # Guest SPB home requests real 6+1 public feed; extra paths are not in A/B owner pair.
            added=[]
            for offset,expected in ((0,SPB_IDS[:6]),(6,SPB_IDS[6:])):
                path=a.qpath("/v1/city/houses",city="spb",offset=offset,limit=6)
                obj,meta=payload(path,c);safe_public(obj)
                guest_raw[path]=meta["sha256"]
                if guest_ref is not None: req(guest_ref[path]==guest_raw[path],"guest SPB feed bytes changed "+path)
                req(obj.get("total")==7 and [h.get("legacy_id") for h in obj["houses"]]==expected,"SPB guest curated order/page")
                req(obj.get("next_offset")== (6 if offset==0 else None),"SPB guest pagination")
                for h in obj["houses"]:house_compare(owner_ref["/v1/house/id/"+h["legacy_id"]],h,True)
                added.append({"family":"guest_spb_feed","path":path,"city":"spb","signature":a.digest(guest_sig("guest_spb_feed",obj,"spb")),"raw_sha256":guest_raw[path],"common":False,"useful":True})
            for city,kinds in fixture["scenarios"].items():
                for kind,rr in kinds.items():
                    # No artificial photo fetch in anonymous user path, because no media is approved.
                    rr=[dict(r,signature=guest_by_path[r["path"]][0],useful=guest_by_path[r["path"]][1],raw_sha256=guest_by_path[r["path"]][2]) for r in rr if r["family"]!="fixture_photo"]
                    if city=="spb" and kind=="catalog":rr=rr[:1]+added+rr[1:]
                    fixture["scenarios"][city][kind]=rr
            # Ensure same B process's owner response is still unchanged after guest reads.
            obj,_=payload("/v1/house/id/"+a.LEGACY_ID,owner)
            req(media_refs(obj)==media_refs(owner_ref["/v1/house/id/"+a.LEGACY_ID]),"guest affected owner media")
        c.close();owner.close()
        dump(out,"fixture.json",fixture);dump(out,"parity.json",{"gates":gates,"public_differences":differences,
             "owner_media_by_path":{p:len(media_refs(o)) for p,o in references.items()},"guest_raw_sha256":guest_raw})
        config={"mode":name,"source_sha":code,"version":version_obj,"public_flag":public,"audience":audience,
             "boot_ready_ms":round(ready*1000,3),"first_api_reads":first,"affinity":sorted(os.sched_getaffinity(0)),
             "gomaxprocs":2,"gomemlimit":"300MiB","private_journals":"empty local synthetic","network_interfaces":["lo"],
             "public_media_approved":False,"original_fixture_sha256":source_fixture["original_fixture_sha256"]}
        dump(out,"config.json",config);lock=threading.Lock()
        def one(phase_name,i,city,kind,scheduled):
            began=time.monotonic();client=Client(token,audience);local=[]
            for r in fixture["scenarios"][city][kind]:
                row={"mode":name,"phase":phase_name,"session":i,"city":city,"kind":kind,"family":r["family"],"path":r["path"],
                    "common":r["common"],"useful":r["useful"],"ok":False,"timeout":False,"status":0,"ms":None,"ttfb_ms":None,"bytes":0,
                    "cache":"","vary":"","error":""}
                try:
                    status,b,ttfb,ms,headers=client.get(r["path"]);row.update(status=status,ms=ms,ttfb_ms=ttfb,bytes=len(b),
                      cache=headers.get("cache-control",""),vary=headers.get("vary",""))
                    req(status==200,"HTTP "+str(status))
                    if r["family"]=="fixture_photo":req(hashlib.sha256(b).hexdigest()==r["signature"],"synthetic image changed")
                    else:
                        req("no-store" in row["cache"] and "authorization" in row["vary"].lower(),"cache difference")
                        obj=json.loads(b)
                        sig=guest_sig(r["family"],obj,r["city"]) if audience=="anonymous" else a.semantic(r["family"],obj,r["city"])
                        req(a.digest(sig)==r["signature"],"semantic route mismatch")
                        if audience=="anonymous":req(hashlib.sha256(b).hexdigest()==r["raw_sha256"],"guest raw bytes changed during workload")
                    row["ok"]=True
                except (socket.timeout,TimeoutError):row.update(timeout=True,error="timeout")
                except Exception as e:row["error"]=type(e).__name__+":"+str(e)[:180]
                local.append(row);time.sleep(.02)
            client.close()
            with lock:
                rows.extend(local);sessions.append({"phase":phase_name,"session":i,"city":city,"kind":kind,"scheduled":scheduled,
                    "started":began,"finished":time.monotonic(),"valid":all(r["ok"] for r in local),
                    "fully_useful":all(r["ok"] and r["useful"] for r in local),"requests":len(local),"dropped":False})
        def run_phase(p,n,seconds):
            phase[0]=p;origin=time.monotonic();sem=threading.Semaphore(16);futures=[]
            with concurrent.futures.ThreadPoolExecutor(max_workers=16) as pool:
                for i,(city,kind) in enumerate(plan(n)):
                    scheduled=origin+i*seconds/n;time.sleep(max(0,scheduled-time.monotonic()))
                    if not sem.acquire(blocking=False):
                        with lock:sessions.append({"phase":p,"session":i,"city":city,"kind":kind,"scheduled":scheduled,"started":None,"finished":None,
                            "valid":False,"fully_useful":False,"requests":0,"dropped":True})
                        continue
                    def guarded(i=i,city=city,kind=kind,scheduled=scheduled):
                        try:one(p,i,city,kind,scheduled)
                        finally:sem.release()
                    futures.append(pool.submit(guarded))
                for f in futures:f.result()
            duration=time.monotonic()-origin;ss=[x for x in sessions if x["phase"]==p]
            rr=[x for x in rows if x["phase"]==p and x["family"]!="fixture_photo"]
            phases.append({"phase":p,"scheduled":n,"completed":sum(not x["dropped"] for x in ss),"valid_sessions":sum(x["valid"] for x in ss),
               "fully_useful_sessions":sum(x["fully_useful"] for x in ss),"dropped":sum(x["dropped"] for x in ss),
               "mix":dict(collections.Counter(k for _,k in plan(n))),"duration_s":round(duration,3),"arrival_sessions_per_s":n/seconds,
               "backend":stats(rr),"common":stats([x for x in rr if x["common"]]),
               "guest_only":stats([x for x in rr if not x["common"]]),
               "productive":stats([x for x in rr if x["useful"]]),"expected_empty":sum(x["ok"] and not x["useful"] for x in rr),
               "backend_rps":len(rr)/duration})
            time.sleep(1)
        run_phase("day100",100,60)
        if short == "tail":
            run_phase("stress480",480,30)
        elif not short:
            run_phase("peak20",20,60);run_phase("burst10",10,6)
            for n in (30,60,120,240,480):run_phase("stress"+str(n),n,30)
        phase[0]="finish"
        for p in phases:
            rr=[r for r in resources if r["phase"]==p["phase"]]
            p["peak_rss_mib"]=round(max((r["rss_kib"] for r in rr),default=0)/1024,2)
            p["peak_cpu_pct_one_core"]=round(max((r["cpu_pct_one_core"] or 0 for r in rr),default=0),2)
            p["cpu_seconds"]=round(rr[-1]["cpu_seconds"]-rr[0]["cpu_seconds"],3) if len(rr)>=2 else None
        groups={}
        for r in rows:
            for key in ((r["phase"],r["family"],"all"),(r["phase"],r["family"],r["city"])):
                groups.setdefault(key,[]).append(r)
        route_summary=[{"phase":p,"family":family,"city":city,**stats(rr)} for (p,family,city),rr in sorted(groups.items())]
        summary={"config":config,"gates":gates,"public_differences":differences,"phases":phases,"routes":route_summary,
                 "boot_peak_rss_mib":round(max((r["rss_kib"] for r in resources if r["phase"]=="boot"),default=0)/1024,2)}
        dump(out,"summary.json",summary);csv_write(out,"requests.csv",rows);csv_write(out,"sessions.csv",sessions);csv_write(out,"resources.csv",resources)
        print(name,json.dumps({"config":config,"phases":phases},ensure_ascii=False),flush=True)
        normal=phases[:1] if short else phases[:3]
        req(all(p["backend"]["errors"]==0 and p["dropped"]==0 and p["valid_sessions"]==p["scheduled"] for p in normal),"ordinary scenario errors")
        return (guest_raw if audience=="anonymous" else references),summary
    finally:
        stop.set();sampler.join(timeout=2);proc.send_signal(signal.SIGTERM)
        try:proc.wait(timeout=15)
        except subprocess.TimeoutExpired:proc.kill();proc.wait()
        log.close()
def delta(old,new):
    if old is None or new is None or old==0:return None
    return round(100*(new/old-1),3)
def paired_phases(b,c):
    out=[]
    B={p["phase"]:p for p in b["phases"]};C={p["phase"]:p for p in c["phases"]}
    req(set(B)==set(C),"phase sets differ")
    for p in B:
        x,y=B[p],C[p]
        req(x["mix"]==y["mix"] and x["scheduled"]==y["scheduled"],"phase mix differs")
        if not (x["dropped"] or y["dropped"] or x["backend"]["errors"] or y["backend"]["errors"]):
            req(x["backend"]["n"]==y["backend"]["n"] and x["backend"]["bytes"]==y["backend"]["bytes"] and x["expected_empty"]==y["expected_empty"],"paired payload/workload differs "+p)
        out.append({"phase":p,"b":x,"c":y,"p95_delta_pct":delta(x["backend"]["p95_ms"],y["backend"]["p95_ms"]),
            "p99_delta_pct":delta(x["backend"]["p99_ms"],y["backend"]["p99_ms"]),
            "cpu_delta_pct":delta(x["cpu_seconds"],y["cpu_seconds"]),
            "rss_delta_pct":delta(x["peak_rss_mib"],y["peak_rss_mib"])})
    return out
def paired_routes(b,c):
    B={(r["phase"],r["family"],r["city"]):r for r in b["routes"]}
    C={(r["phase"],r["family"],r["city"]):r for r in c["routes"]}
    out=[]
    for k in sorted(B.keys() & C.keys()):
        x,y=B[k],C[k]
        out.append({"phase":k[0],"family":k[1],"city":k[2],"b":x,"c":y,
                    "p95_delta_pct":delta(x["p95_ms"],y["p95_ms"]),"p99_delta_pct":delta(x["p99_ms"],y["p99_ms"])})
    return out
def main():
    ap=argparse.ArgumentParser();ap.add_argument("--b-binary",required=True);ap.add_argument("--c-binary",required=True)
    ap.add_argument("--work",required=True);ap.add_argument("--fixture",required=True);ap.add_argument("--out",required=True)
    args=ap.parse_args();a.assert_isolated();work=pathlib.Path(args.work).resolve();out=pathlib.Path(args.out);out.mkdir(exist_ok=True)
    f=json.loads(pathlib.Path(args.fixture).read_text())
    req(f["base"]==A_SHA and f["original_fixture_sha256"]=="c6ba76eafd3f6388c4159612a15867168f43ceb15d0b2597afeb6e80a8594604","wrong frozen A")
    httpd=a.http.server.ThreadingHTTPServer(("127.0.0.1",a.PHOTO_PORT),a.PhotoFixture)
    threading.Thread(target=httpd.serve_forever,daemon=True).start()
    try:
        br,ba=mode_run("B_admin_control",args.b_binary,B_SHA,"0.42.0",True,"admin",f,work,out/"B_admin_control",short=True)
        braw,b1=mode_run("B_guest_stress_1",args.b_binary,B_SHA,"0.42.0",True,"anonymous",f,work,out/"B_guest_stress_1",br,short="tail")
        craw,c1=mode_run("C_guest_stress_1",args.c_binary,C_SHA,"0.42.0",True,"anonymous",f,work,out/"C_guest_stress_1",br,short="tail",guest_ref=braw)
        _,c2=mode_run("C_guest_stress_2",args.c_binary,C_SHA,"0.42.0",True,"anonymous",f,work,out/"C_guest_stress_2",br,short="tail",guest_ref=braw)
        _,b2=mode_run("B_guest_stress_2",args.b_binary,B_SHA,"0.42.0",True,"anonymous",f,work,out/"B_guest_stress_2",br,short="tail",guest_ref=braw)
        req(braw==craw,"B/C guest preflight bytes differ")
        results=[("B1",b1),("C1",c1),("C2",c2),("B2",b2)]
        for name,x in results:
            req(all(p["backend"]["errors"]==0 and p["dropped"]==0 and p["scheduled"]==p["valid_sessions"] for p in x["phases"]),name+" stress invalid")
        dump(out,"tail-summary.json",{"B_source":B_SHA,"C_source":C_SHA,"guest_raw_equal_paths":len(braw),
          "order":[name for name,_ in results],"pairs":[{"pair":"forward","phases":paired_phases(b1,c1),"routes":paired_routes(b1,c1)},{"pair":"reverse","phases":paired_phases(b2,c2),"routes":paired_routes(b2,c2)}],
          "note":"New ABBA run with same exact stress480 workload after day100 warmup in every mode; earlier full phase run unchanged. Same-run comparison only, no production."})
    finally:httpd.shutdown();httpd.server_close()
if __name__=="__main__":main()
