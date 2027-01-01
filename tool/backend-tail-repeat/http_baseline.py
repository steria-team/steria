#!/usr/bin/env python3
"""Isolated HTTP baseline, exact actual Steria binary. Only loopback GETs."""
import argparse, base64, collections, concurrent.futures, csv, hashlib, hmac
import http.client, http.server, json, math, os, pathlib, random, secrets
import signal, socket, struct, subprocess, threading, time, urllib.parse, zlib

BASE = "6cebcc651f577ed91077a2bb90fca42d99d6eeb7"
CITIES = {
    "spb": (30.3351, 59.9343, ["Невский", "Невский проспект, 28"], "spb-osm-way-102305449"),
    "msk": (37.6175, 55.7558, ["Тверская", "Тверская улица"], "msk-osm-relation-5969167"),
    "bangkok": (100.5169, 13.7261, ["Grand Postal", "สาทร", "Grand Postal Building"], "bangkok-osm-way-231293478"),
    "nyc": (-73.9857, 40.7484, ["Broadway", "350 Fifth"], "nyc-oti-778052"),
    "samui": (100.065, 9.529, ["Chaweng", "Chaweng Beach", "Wat"], "samui-osm-way-179791388"),
}
LEGACY_ID = "7fd8c1b7e10cc830"
FIELDS = ("years", "architect", "style", "purpose", "original_purpose")
PORT = 18080
PHOTO_PORT = 18081
ALLOWED = {"/test", "/v1/version", "/v1/cities", "/v1/city/houses", "/v1/map/features",
           "/v1/suggest", "/v1/house", "/fixture-photo.png"}
def require(ok, message):
    if not ok:
        raise ValueError(message)
def digest(v):
    return hashlib.sha256(json.dumps(v, ensure_ascii=False, sort_keys=True,
                                      separators=(",", ":")).encode()).hexdigest()
def qpath(path, **params):
    return path + "?" + urllib.parse.urlencode(params)
def detail(city, fid):
    return qpath("/v1/feature/" + fid, city=city)
def box(city, pan=0):
    x,y,_,_=CITIES[city]
    x += .0015*pan
    y += .0007*pan
    return ",".join(f"{v:.6f}" for v in (x-.004,y-.002,x+.004,y+.002))
def viewport(city, pan=0):
    return qpath("/v1/map/features", city=city, bbox=box(city,pan), zoom=17)
def feed(city, offset=0):
    return qpath("/v1/city/houses", city=city, offset=offset, limit=20)
def suggest(city, q):
    return qpath("/v1/suggest", city=city, q=q)
def house(city, address):
    return qpath("/v1/house", city=city, address=address)
def b64(data):
    return base64.urlsafe_b64encode(data).decode().rstrip("=")
def fixture_session(secret):
    # Exact local test signing format; no production secret, no OAuth calls.
    prk=hmac.digest(bytes(32), secret.encode(), "sha256")
    key=hmac.digest(prk,b"steria sign-in v1"+bytes([1]),"sha256")
    mac=lambda purpose,data:hmac.digest(key,(purpose+"\n"+data).encode(),"sha256")
    login=mac("login","yandex:benchmark-owner")[:16].hex()
    claims=b64(json.dumps({"u":"synthetic-load-test","l":login,"e":int(time.time())+3600},
                          separators=(",",":")).encode())
    return claims+"."+b64(mac("session",claims))
def png_fixture():
    # Deterministic synthetic colored grid only; never real photo or provider.
    def chunk(kind,data):
        return struct.pack(">I",len(data))+kind+data+struct.pack(">I",zlib.crc32(kind+data)&0xffffffff)
    w,h=960,640
    raw=b"".join(b"\0"+bytes((x*17+y*31+(x//20)*13)&255 for x in range(w*3)) for y in range(h))
    return b"\x89PNG\r\n\x1a\n"+chunk(b"IHDR",struct.pack(">IIBBBBB",w,h,8,2,0,0,0))+chunk(b"IDAT",zlib.compress(raw,6))+chunk(b"IEND",b"")
PHOTO = png_fixture()
PHOTO_HASH = hashlib.sha256(PHOTO).hexdigest()
class PhotoFixture(http.server.BaseHTTPRequestHandler):
    protocol_version="HTTP/1.1"
    def do_GET(self):
        if self.path != "/fixture-photo.png":
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type","image/png")
        self.send_header("Content-Length",str(len(PHOTO)))
        self.end_headers()
        self.wfile.write(PHOTO)
    def log_message(self,*_): pass
def identity_signature(h):
    if not isinstance(h,dict): return None
    return {k:h.get(k) for k in ("feature_id","city_id","r_adress","r_name","r_years_string","r_style","r_architect","lat","lon")}
def facts_signature(facts):
    if not isinstance(facts,dict): return {}
    return {k:{"value":v.get("value"),"confidence":v.get("confidence"),
                "conflict":v.get("conflict",False),
                "sources":sorted((s.get("value",""),s.get("confidence",""),
                          (s.get("source") or {}).get("url",""))
                          for s in v.get("sources",[]) if isinstance(s,dict))}
            for k,v in facts.items() if k in FIELDS and isinstance(v,dict) and (v.get("value") or v.get("conflict"))}
def meaningful(facts):
    return any(v.get("value") or v.get("conflict") for v in facts.values())
def semantic(family, obj, city):
    if family=="cities":
        rows=obj.get("cities")
        require(isinstance(rows,list) and {x["id"] for x in rows}==set(CITIES),"five cities missing")
        return sorted((x["id"],x.get("footprints"),x.get("building_count")) for x in rows)
    if family.startswith("catalog"):
        rows=obj.get("houses")
        featured=obj.get("featured_houses") or []
        require(isinstance(rows,list) and isinstance(featured,list) and isinstance(obj.get("total"),int),"catalog shape")
        require(obj["total"]>=len(rows),"catalog total")
        require(rows or featured,"empty catalog response (not success)")
        require(all(x.get("r_adress") or x.get("r_name") for x in rows+featured),"blank catalog identity")
        return {"rows":[identity_signature(x) for x in rows],"featured":[identity_signature(x) for x in featured],"total":obj["total"],"next":obj.get("next_offset")}
    if family=="suggest":
        rows=obj.get("suggestions")
        require(isinstance(rows,list) and rows,"empty suggestions (not success)")
        require(all(x.get("query") for x in rows),"missing suggestion query")
        return [{k:x.get(k) for k in ("type","query","feature_id","city_id","title","subtitle")} for x in rows]
    if family=="map":
        rows=obj.get("features")
        require(obj.get("type")=="FeatureCollection" and isinstance(rows,list) and rows,"empty viewport")
        ids=[x.get("id") for x in rows]
        require(all(ids) and len(set(ids))==len(ids),"duplicate/missing geometry identity")
        require(all(isinstance(x.get("properties",{}).get("has_meaningful_info"),bool) for x in rows),"map classification missing")
        return {"count":len(rows),"truncated":obj.get("truncated"),"geometry_and_properties":digest(rows)}
    if family.startswith("detail"):
        require(obj.get("city")==city and obj.get("id"),"wrong detail city/id")
        h=obj.get("house")
        f=facts_signature(obj.get("building_facts") or (h or {}).get("building_facts"))
        require(obj.get("status") not in ("failed",None),"detail failed")
        if family=="detail_known":
            require(meaningful(f) or (isinstance(h,dict) and any(h.get(k) for k in ("r_years_string","r_architect","r_style"))),"known card missing facts")
        if family=="detail_empty":
            require(not meaningful(f) and not (isinstance(h,dict) and any(h.get(k) for k in ("r_years_string","r_architect","r_style"))),"empty contour fabricated facts")
        return {"id":obj["id"],"city":city,"status":obj["status"],"name":obj.get("name"),"address":obj.get("address"),"house":identity_signature(h),"facts":f}
    if family=="house":
        require(obj.get("r_adress") or obj.get("r_name"),"blank house result")
        if city!="spb":
            require(obj.get("city_id")==city and obj.get("feature_id"),"wrong search house identity")
        return {"house":identity_signature(obj),"facts":facts_signature(obj.get("building_facts"))}
    raise ValueError("unrecognized family")
def permitted(path):
    p=urllib.parse.urlsplit(path)
    require(not p.scheme and not p.netloc and not p.fragment,"non-local path")
    require(p.path in ALLOWED or p.path.startswith("/v1/feature/") and len(p.path.split("/"))==4
            or p.path.startswith("/v1/house/id/") and len(p.path.split("/"))==5,
            "request not allowed")
class Client:
    def __init__(self, token, audience="admin"):
        self.token=token if audience=="admin" else None
        self.conns={}
    def close(self):
        for c in self.conns.values(): c.close()
    def get(self,path):
        permitted(path)
        port=PHOTO_PORT if path=="/fixture-photo.png" else PORT
        c=self.conns.setdefault(port,http.client.HTTPConnection("127.0.0.1",port,timeout=10))
        headers={"Accept":"application/json","Accept-Encoding":"identity","User-Agent":"Steria-isolated-baseline/1"}
        if self.token and port==PORT: headers["Authorization"]="Bearer "+self.token
        t=time.perf_counter()
        try:
            c.request("GET",path,headers=headers)
            r=c.getresponse()
            head=time.perf_counter()
            body=r.read()
            done=time.perf_counter()
            return r.status,body,(head-t)*1000,(done-t)*1000,r.getheader("Cache-Control","")
        except Exception:
            c.close()
            self.conns.pop(port,None)
            raise
def json_get(c,path):
    status,b,ttfb,ms,cache=c.get(path)
    require(status==200,"HTTP "+str(status)+" "+path)
    return json.loads(b),{"path":path,"ms":ms,"ttfb_ms":ttfb,"bytes":len(b),"cache":cache}
def route(c,family,path,city):
    obj,_=json_get(c,path)
    sig=semantic(family,obj,city)
    if family.startswith("detail"):
        require(obj["id"]==urllib.parse.urlsplit(path).path.rsplit("/",1)[-1],"wrong feature")
    return {"family":family,"path":path,"city":city,"signature":digest(sig),"semantic":sig},obj
def freeze(c):
    result={"schema":1,"base":BASE,"scenarios":{},"cities":{}}
    common,_=route(c,"cities","/v1/cities","all")
    for city,(_,_,queries,known_id) in CITIES.items():
        cat=[common]
        if city!="spb":
            first,obj=route(c,"catalog",feed(city),city)
            cat.append(first)
            if obj.get("next_offset") is not None:
                second,_=route(c,"catalog_next",feed(city,obj["next_offset"]),city)
                cat.append(second)
        known,_=route(c,"detail_known",detail(city,known_id),city)
        if city=="spb":
            card,_=route(c,"house","/v1/house/id/"+LEGACY_ID,city)
            cat.append(card)
        else:
            cat.append(known)
        cat.append({"family":"fixture_photo","path":"/fixture-photo.png","city":city,"signature":PHOTO_HASH})
        vp,raw=route(c,"map",viewport(city),city)
        vp2,_=route(c,"map",viewport(city,1),city)
        eligible=sorted(x["id"] for x in raw["features"] if not x["properties"]["has_meaningful_info"] and x["geometry"]["type"] in ("Polygon","MultiPolygon"))
        require(eligible,"no meaningful empty polygon in fixed viewport "+city)
        # Explicit predeclared order, no latency-based selection.
        empty_id=eligible[0]
        empty,_=route(c,"detail_empty",detail(city,empty_id),city)
        search=[common]
        nonempty=[]
        for q in queries:
            try:
                r,o=route(c,"suggest",suggest(city,q),city)
                nonempty.append((r,o))
            except ValueError:
                continue
        require(nonempty,"no suggestions for "+city)
        # Search uses two debounce-stops where available and exact chosen result.
        selected=None
        for r,o in reversed(nonempty):
            for item in o["suggestions"]:
                if item.get("type")!="house" and not item.get("feature_id"): continue
                try:
                    card,obj=route(c,"house",house(city,item["query"]),city)
                    if city!="spb" and obj.get("feature_id")!=item.get("feature_id"): continue
                    selected=(r,card)
                    break
                except ValueError:
                    continue
            if selected: break
        require(selected,"no exact searchable building "+city)
        first=nonempty[0][0]
        search.append(first)
        if first["path"]!=selected[0]["path"]: search.append(selected[0])
        search.extend([selected[1],{"family":"fixture_photo","path":"/fixture-photo.png","city":city,"signature":PHOTO_HASH}])
        mapping=[common,vp,vp2,empty,known]
        result["scenarios"][city]={"catalog":cat,"search":search,"map":mapping}
        result["cities"][city]={"known_id":known_id,"empty_id":empty_id,"viewport_bbox":box(city),
             "viewport_counts":[vp["semantic"]["count"],vp2["semantic"]["count"]],
             "catalog_requests":len(cat),"search_requests":len(search),"map_requests":len(mapping)}
    return result
def model():
    sessions=[(city,kind) for city in CITIES for kind,n in (("catalog",10),("search",6),("map",4)) for _ in range(n)]
    random.Random(20270101).shuffle(sessions)
    return sessions
def percentile(values,p):
    if not values: return None
    values=sorted(values)
    return round(values[math.ceil(len(values)*p)-1],3)
def summarize(rows, by_city=False):
    groups=collections.defaultdict(list)
    for r in rows: groups[(r["phase"],r["family"],r["city"] if by_city else "all")].append(r)
    out=[]
    for (phase,family,city), rr in sorted(groups.items()):
        valid=[r for r in rr if r["ok"]]
        ms=[r["ms"] for r in valid]
        out.append({"phase":phase,"family":family,"city":city,"attempts":len(rr),"ok":len(valid),
                    "errors":len(rr)-len(valid),"timeouts":sum(r["timeout"] for r in rr),
                    "p50_ms":percentile(ms,.5),"p95_ms":percentile(ms,.95) if len(ms)>=20 else None,
                    "p99_ms":percentile(ms,.99) if len(ms)>=100 else None,"max_ms":round(max(ms),3) if ms else None,
                    "ttfb_p95_ms":percentile([r["ttfb_ms"] for r in valid],.95) if len(ms)>=20 else None,
                    "bytes_p50":percentile([r["bytes"] for r in valid],.5),
                    "bytes_total":sum(r["bytes"] for r in valid)})
    return out
def sample_proc(pid,stop,rows,phase):
    clk=os.sysconf("SC_CLK_TCK")
    old=None
    while not stop.wait(.2):
        try:
            stat=pathlib.Path(f"/proc/{pid}/stat").read_text().split(") ",1)[1].split()
            cpu=(int(stat[11])+int(stat[12]))/clk
            status=pathlib.Path(f"/proc/{pid}/status").read_text()
            rss=int(next(x.split()[1] for x in status.splitlines() if x.startswith("VmRSS:")))
            t=time.monotonic()
            rows.append({"phase":phase[0],"t":t,"rss_kib":rss,"cpu_seconds":cpu,
                         "cpu_pct_one_core":None if old is None else max(0,(cpu-old[1])/(t-old[0])*100)})
            old=(t,cpu)
        except (OSError,StopIteration,IndexError,ProcessLookupError): break
def assert_isolated():
    interfaces={name for _,name in socket.if_nameindex()}
    require(interfaces=={"lo"},"network namespace not loopback-only: "+str(interfaces))
    routes=pathlib.Path("/proc/net/route").read_text().splitlines()[1:]
    require(all(x.split()[0]=="lo" for x in routes if x.strip()),"non-loopback route")
def main():
    parser=argparse.ArgumentParser()
    parser.add_argument("--binary",required=True)
    parser.add_argument("--map-dir",required=True)
    parser.add_argument("--out",required=True)
    parser.add_argument("--source-sha",default=BASE)
    parser.add_argument("--expected-version",default="0.41.1")
    parser.add_argument("--audience",choices=("admin","anonymous"),default="admin")
    parser.add_argument("--fixture")
    args=parser.parse_args()
    assert_isolated()
    out=pathlib.Path(args.out);out.mkdir(parents=True,exist_ok=True)
    state=out/"runtime-private";state.mkdir()
    cache=state/"catalog";cache.mkdir()
    secret=secrets.token_urlsafe(32)
    env={"PATH":os.environ.get("PATH","/usr/bin:/bin"),"HOME":str(state),"PORT":str(PORT),
         "YANDEX_CLIENT_ID":"fixture-id","YANDEX_CLIENT_SECRET":secret,
         "OWNER_YANDEX_LOGIN":"benchmark-owner","PUBLIC_URL":"http://127.0.0.1:"+str(PORT),
         "APP_URL":"http://127.0.0.1:18082","GOMEMLIMIT":"300MiB","GOMAXPROCS":"2",
         "MAP_DATA_DIR":str(pathlib.Path(args.map_dir).resolve()),"MAP_DATA_CACHE_DIR":str(cache.resolve()),
         "MAP_RESEARCH_DIR":str(cache.resolve()),"MAP_METROPOLISES_ENABLED":"true","MAP_NYC_ENABLED":"true",
         "MAP_OSM_ENRICHMENT_ENABLED":"true","AUTO_AI_EMERGENCY_OFF":"true",
         "MAP_UNIFIED_BUILDING_RESEARCH_ENABLED":"false","YANDEX_API_KEY":"","YANDEX_FOLDER_ID":"","PICTURES_DIR":""}
    # Only known fake client secret is passed; no inherited provider credentials.
    token=fixture_session(secret)
    log=open(out/"server-startup.log","wb")
    start=time.monotonic()
    proc=subprocess.Popen([args.binary],env=env,stdout=log,stderr=log)
    stop=threading.Event();resources=[];phase=["boot"]
    sampler=threading.Thread(target=sample_proc,args=(proc.pid,stop,resources,phase),daemon=True);sampler.start()
    httpd=http.server.ThreadingHTTPServer(("127.0.0.1",PHOTO_PORT),PhotoFixture)
    threading.Thread(target=httpd.serve_forever,daemon=True).start()
    rows=[];sessions=[];phase_summaries=[]
    try:
        ready=None
        while time.monotonic()-start<180:
            require(proc.poll() is None,"server exited")
            cc=Client(None)
            try:
                status,body,*_=cc.get("/test")
                if status==200 and body==b"test":
                    ready=time.monotonic()-start
                    break
            except OSError: pass
            finally: cc.close()
            time.sleep(.05)
        require(ready is not None,"boot readiness timeout")
        cc=Client(token,args.audience)
        phase[0]="first_reads"
        version,_=json_get(cc,"/v1/version")
        require(version.get("version")==args.expected_version,"wrong server version")
        denied=Client(None)
        if args.audience=="admin" and args.source_sha==BASE:
            require(denied.get("/v1/cities")[0]==401,"private gate did not reject anonymous")
        denied.close()
        first=[]
        for path in ("/v1/cities",feed("msk"),viewport("msk"),detail("msk",CITIES["msk"][3]),suggest("msk","Тверская")):
            _,r=json_get(cc,path);first.append(r)
        phase[0]="fixture_preflight"
        fixture=json.loads(pathlib.Path(args.fixture).read_text()) if args.fixture else freeze(cc)
        # Explicitly verify every frozen route on this run before timing.
        checked=set()
        for city,types in fixture["scenarios"].items():
            for routes in types.values():
                for r in routes:
                    key=(r["family"],r["path"])
                    if key in checked: continue
                    checked.add(key)
                    if r["family"]=="fixture_photo": continue
                    actual,_=route(cc,r["family"],r["path"],r["city"])
                    require(actual["signature"]==r["signature"],"semantic fixture mismatch "+r["path"])
        cc.close()
        (out/"fixture.json").write_text(json.dumps(fixture,ensure_ascii=False,indent=2))
        config={"source_sha":args.source_sha,"version":version,"audience":args.audience,
             "boot_ready_ms":round(ready*1000,3),"first_api_reads":first,"fixture_photo_bytes":len(PHOTO),
             "fixture_photo_sha256":PHOTO_HASH,"affinity":sorted(os.sched_getaffinity(0)),
             "gomaxprocs":2,"gomemlimit":"300MiB","network_interfaces":["lo"],
             "private_journals":"empty synthetic directory; no owner journal",
             "build":"CGO_ENABLED=0 go build -trimpath -ldflags -s -w; actual main",
             "model":"assumed sessions, equal city 20 each, 50 catalog/30 search/20 map; synthetic local media excluded"}
        (out/"config.json").write_text(json.dumps(config,ensure_ascii=False,indent=2))
        plan=model()
        lock=threading.Lock()
        def one(phase_name,idx,city,kind,scheduled):
            began=time.monotonic()
            client=Client(token,args.audience)
            local=[]
            for r in fixture["scenarios"][city][kind]:
                row={"phase":phase_name,"session":idx,"city":city,"kind":kind,"family":r["family"],"path":r["path"],
                     "ok":False,"timeout":False,"status":0,"ms":None,"ttfb_ms":None,"bytes":0,"error":""}
                try:
                    status,b,ttfb,ms,cache=client.get(r["path"])
                    row.update(status=status,ms=ms,ttfb_ms=ttfb,bytes=len(b))
                    require(status==200,"HTTP "+str(status))
                    if r["family"]=="fixture_photo":
                        require(hashlib.sha256(b).hexdigest()==r["signature"],"fixture media differs")
                    else:
                        sig=semantic(r["family"],json.loads(b),r["city"])
                        require(digest(sig)==r["signature"],"semantic response differs")
                    row["ok"]=True
                except (socket.timeout,TimeoutError): row.update(timeout=True,error="timeout")
                except Exception as e: row["error"]=type(e).__name__+":"+str(e)[:180]
                local.append(row)
                # A small fixed think time, not dependent on server latency.
                time.sleep(.02)
            client.close()
            with lock:
                rows.extend(local)
                sessions.append({"phase":phase_name,"session":idx,"city":city,"kind":kind,
                   "scheduled":scheduled,"started":began,"finished":time.monotonic(),
                   "ok":all(r["ok"] for r in local),"requests":len(local),"dropped":False})
        def run_phase(name,n,seconds,maxworkers):
            phase[0]=name
            origin=time.monotonic()
            sem=threading.Semaphore(maxworkers)
            futures=[]
            with concurrent.futures.ThreadPoolExecutor(max_workers=maxworkers) as pool:
                for i in range(n):
                    scheduled=origin+i*seconds/n
                    time.sleep(max(0,scheduled-time.monotonic()))
                    city,kind=plan[i%len(plan)]
                    if not sem.acquire(blocking=False):
                        with lock:
                            sessions.append({"phase":name,"session":i,"city":city,"kind":kind,"scheduled":scheduled,"started":None,
                                             "finished":None,"ok":False,"requests":0,"dropped":True})
                        continue
                    def guarded(i=i,city=city,kind=kind,scheduled=scheduled):
                        try: one(name,i,city,kind,scheduled)
                        finally: sem.release()
                    futures.append(pool.submit(guarded))
                for f in futures: f.result()
            duration=time.monotonic()-origin
            ss=[s for s in sessions if s["phase"]==name]
            rr=[r for r in rows if r["phase"]==name and r["family"]!="fixture_photo"]
            phase_summaries.append({"phase":name,"scheduled":n,"completed":sum(not s["dropped"] for s in ss),
                 "successful":sum(s["ok"] for s in ss),"dropped":sum(s["dropped"] for s in ss),"duration_s":round(duration,3),
                 "arrival_sessions_per_s":n/seconds,"backend_requests":len(rr),"backend_errors":sum(not r["ok"] for r in rr),
                 "backend_timeout":sum(r["timeout"] for r in rr),"backend_rps":len(rr)/duration})
            time.sleep(1)
        # Not actual service traffic: compressed day, separate peak, burst and controlled steps.
        run_phase("day100",100,60,16)
        run_phase("peak20",20,60,16)
        run_phase("burst10",10,6,16)
        for n in (30,60,120,240,480):
            run_phase("stress"+str(n),n,30,16)
        phase[0]="finish"
        for summary in phase_summaries:
            rs=[r for r in resources if r["phase"]==summary["phase"]]
            summary["peak_rss_mib"]=round(max((r["rss_kib"] for r in rs),default=0)/1024,2)
            summary["peak_cpu_pct_one_core"]=round(max((r["cpu_pct_one_core"] or 0 for r in rs),default=0),2)
            summary["cpu_seconds"]=round(rs[-1]["cpu_seconds"]-rs[0]["cpu_seconds"],3) if len(rs)>=2 else None
        (out/"summary.json").write_text(json.dumps({"config":config,"phases":phase_summaries,"routes":summarize(rows),"routes_by_city":summarize(rows,True),
             "boot_peak_rss_mib":round(max((r["rss_kib"] for r in resources if r["phase"]=="boot"),default=0)/1024,2)},ensure_ascii=False,indent=2))
        for filename, data in (("requests.csv",rows),("sessions.csv",sessions),("resources.csv",resources)):
            with open(out/filename,"w",newline="") as f:
                w=csv.DictWriter(f,fieldnames=list(data[0]));w.writeheader();w.writerows(data)
        print(json.dumps({"config":config,"phases":phase_summaries,"routes":summarize(rows)},ensure_ascii=False))
        # Don't hide overload in stress, but ordinary model must have zero errors/drops.
        require(all(p["backend_errors"]==0 and p["dropped"]==0 and p["successful"]==p["scheduled"]
                    for p in phase_summaries[:3]),"ordinary scenario failures")
    finally:
        stop.set();sampler.join(timeout=2)
        httpd.shutdown();httpd.server_close()
        proc.send_signal(signal.SIGTERM)
        try: proc.wait(timeout=15)
        except subprocess.TimeoutExpired: proc.kill();proc.wait()
        log.close()
if __name__=="__main__": main()
