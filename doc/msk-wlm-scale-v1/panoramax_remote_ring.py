import io,urllib.request,re,math,json,hashlib,sys,time,pyarrow.parquet as pq
URL='https://api.panoramax.xyz/data/geoparquet/panoramax.parquet'
SIZE=27076696641;ETAG='"6b27ce0e-64de59a41"';LAST='Sun, 20 Dec 2026 12:46:06 GMT'
CAP=64*1024*1024;PER=16*1024*1024;START=time.monotonic()
class CappedRangeFile(io.RawIOBase):
 def __init__(self):self.pos=0;self.used=0;self.requests=0
 def readable(self):return True
 def seekable(self):return True
 def tell(self):return self.pos
 def seek(self,offset,whence=0):
  p=offset if whence==0 else self.pos+offset if whence==1 else SIZE+offset
  if not 0<=p<=SIZE:raise IOError('invalid seek')
  self.pos=p;return p
 def read(self,n=-1):
  if n<0:raise IOError('unbounded read denied')
  n=min(n,SIZE-self.pos)
  if n==0:return b''
  if n>PER or self.used+n>CAP or time.monotonic()-START>90:raise IOError('remote byte/time cap: no fallback')
  end=self.pos+n-1;req=urllib.request.Request(URL,headers={'User-Agent':'SteriaMoscowResearch/1.0 (https://github.com/steria-team/steria)','Range':f'bytes={self.pos}-{end}','If-Match':ETAG,'Accept-Encoding':'identity'})
  self.requests+=1
  with urllib.request.urlopen(req,timeout=20) as r:
   if r.status!=206 or r.headers.get('ETag')!=ETAG or r.headers.get('Content-Range')!=f'bytes {self.pos}-{end}/{SIZE}':raise IOError('range/status/ETag mismatch, stop without full read')
   if int(r.headers.get('Content-Length','-1'))!=n:raise IOError('range length mismatch')
   b=r.read(n+1)
  if len(b)!=n:raise IOError('short/overlong range')
  self.pos+=n;self.used+=n;return b
 def readinto(self,b):
  x=self.read(len(b));b[:len(x)]=x;return len(x)
def ring_inside(p,r):
 x,y=p;ret=False
 for a,b in zip(r,r[1:]+r[:1]):
  if (a[1]>y)!=(b[1]>y) and x<(b[0]-a[0])*(y-a[1])/(b[1]-a[1])+a[0]:ret=not ret
 return ret
frame=json.load(open('frame-spec.json'));ring=frame['boundary']
west,south,east,north=min(p[0] for p in ring),min(p[1] for p in ring),max(p[0] for p in ring),max(p[1] for p in ring)
dev=json.load(open('dev30.json'));assert [x['rank'] for x in dev]==list(range(1,31)) and not {x['id'] for x in dev}.intersection(frame['holdout_exclusion_ids'])
f=CappedRangeFile()
try:
 pf=pq.ParquetFile(f,pre_buffer=False)
 meta=pf.metadata;schema=pf.schema
 paths={schema.column(i).path:i for i in range(meta.num_columns)}
 required={'bbox.xmin','bbox.ymin','bbox.xmax','bbox.ymax'}
 if not required.issubset(paths):raise IOError('bbox stats schema unavailable')
 select=['id','bbox','datetime','license','view:azimuth','quality:horizontal_accuracy','pers:interior_orientation.field_of_view']
 selected=[];estimate=0
 for i in range(meta.num_row_groups):
  rg=meta.row_group(i)
  def stat(k):
   s=rg.column(paths[k]).statistics
   if s is None or not s.has_min_max:raise IOError('missing spatial min/max statistics; stop rather than crawl')
   return s.min,s.max
  if stat('bbox.xmin')[1]<west or stat('bbox.xmax')[0]>east or stat('bbox.ymin')[1]<south or stat('bbox.ymax')[0]>north:continue
  selected.append(i)
  for k,j in paths.items():
   if k in select or k.startswith('bbox.') or k=='pers:interior_orientation.field_of_view':
    estimate+=rg.column(j).total_compressed_size
 if estimate+f.used>CAP or len(selected)>100:raise IOError('estimated projected row group scan exceeds conservative bound')
 print('rowgroups',meta.num_row_groups,'selected',len(selected),'compressed metadata projection estimate',estimate,'bytes already read',f.used,file=sys.stderr)
 cameras=[]
 for i in selected:
  table=pf.read_row_group(i,columns=select,use_threads=False)
  for r in table.to_pylist():
   b=r.get('bbox') or {};x=b.get('xmin');y=b.get('ymin')
   if x is None or y is None or not west<=x<=east or not south<=y<=north or not ring_inside((x,y),ring):continue
   if b.get('xmax')!=x or b.get('ymax')!=y:continue
   r.pop('bbox',None);r['point']=[x,y];cameras.append(r)
   if len(cameras)>100000:raise IOError('local metadata row cap exceeded')
 # no asset/links/media columns retrieved. Per-image license metadata does not establish subject.
 ids={r['id'] for r in cameras};assert len(ids)==len(cameras)
 def xy(p,ref):
  return ((p[0]-ref[0])*111195*math.cos(math.radians(ref[1])),(p[1]-ref[1])*111195)
 def closest(p,g):
  polys=[g['coordinates']] if g['type']=='Polygon' else g['coordinates']
  best=None
  for poly in polys:
   # Outer footprint only; cameras within a building or hole are not automatically facade views.
   for a,b in zip(poly[0],poly[0][1:]+poly[0][:1]):
    x,y=xy(a,p);X,Y=xy(b,p);u=X-x;v=Y-y;t=max(0,min(1,-(x*u+y*v)/(u*u+v*v))) if u*u+v*v else 0
    dx=x+t*u;dy=y+t*v;dist=math.hypot(dx,dy)
    if best is None or dist<best[0]:best=(dist,math.degrees(math.atan2(dx,dy))%360)
  return best
 known_licenses={'CC-BY-SA-4.0','LO-2.0'}
 stats=[]
 for d in dev:
  near50=near100=eligible_near100=aligned=pano=unknown_heading=0
  for r in cameras:
   p=r['point'];dist,bearing=closest(p,d['geometry'])
   if dist>100:continue
   near100+=1;near50+=dist<=50
   if r.get('license') not in known_licenses:continue
   eligible_near100+=1
   ori=r.get('pers:interior_orientation') or {};fov=ori.get('field_of_view')
   az=r.get('view:azimuth');acc=r.get('quality:horizontal_accuracy')
   if not isinstance(fov,(int,float)) or not 0<fov<=360 or not isinstance(az,(int,float)) or not 0<=az<=360:
    unknown_heading+=1;continue
   if fov>=300:pano+=1
   elif abs((az-bearing+180)%360-180)<=min(fov/2,45) and (acc is None or isinstance(acc,(int,float)) and 0<=acc<=20):aligned+=1
  stats.append({'rank':d['rank'],'id':d['id'],'cameras_within50m_of_outline':near50,'cameras_within100m_of_outline':near100,'license_metadata_recognized_near100m':eligible_near100,'planar_heading_signal_only':aligned,'panoramic_fov_near100m':pano,'heading_or_fov_unknown':unknown_heading})
 from collections import Counter
 result={'source_url':URL,'source_etag':ETAG,'source_size':SIZE,'source_last_modified':LAST,'http_range_requests':f.requests,'downloaded_bytes':f.used,'matched_row_groups':len(selected),'total_row_groups':meta.num_row_groups,'projection_estimated_compressed_bytes':estimate,'ring_camera_metadata_rows':len(cameras),'license_counts':dict(Counter(r.get('license') or 'unknown' for r in cameras)),'dev30_within50m':sum(s['cameras_within50m_of_outline']>0 for s in stats),'dev30_within100m':sum(s['cameras_within100m_of_outline']>0 for s in stats),'dev30_with_recognized_license_near100m':sum(s['license_metadata_recognized_near100m']>0 for s in stats),'dev30_with_planar_heading_signal':sum(s['planar_heading_signal_only']>0 for s in stats),'dev30_with_panorama_fov_near100m':sum(s['panoramic_fov_near100m']>0 for s in stats),'dev30_verified_exact_photos':0,'stats':stats,'note':'Metadata-only camera proximity/direction; no visual, subject, currentness, or rights acceptance; not coverage of exact building photos. No holdout matching.'}
 print(json.dumps(result,ensure_ascii=False,sort_keys=True,indent=2))
except Exception as exc:
 print('STOP:',type(exc).__name__,str(exc),'range requests',f.requests,'bytes',f.used,file=sys.stderr)
 raise SystemExit(1)
