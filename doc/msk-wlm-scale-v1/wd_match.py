import bz2,xml.etree.ElementTree as E,re,json,math,unicodedata,hashlib,sys,struct,gzip,tarfile
from collections import Counter,defaultdict
def norm(s):
 # One unambiguous complete address. Keep street-type, numeric and corpus namespaces.
 s=unicodedata.normalize('NFKC',s).lower().replace('ё','е').strip()
 s=re.sub(r'[\u2013\u2014]','-',s)
 if ',' not in s:return None
 street,number=s.split(',',1);street=' '.join(street.split())
 for kind in ('улица','переулок','бульвар','проспект','набережная','площадь','проезд','шоссе','тупик'):
  if street.startswith(kind+' '):street=street[len(kind)+1:]+' '+kind;break
  if street.endswith(' '+kind):break
 else:return None
 if not re.fullmatch(r'[а-я0-9 -]+',street):return None
 number=number.strip()
 number=re.sub(r'^(?:дом|д\.)\s*','',number)
 m=re.fullmatch(r'(\d+[а-я]?(?:\s*[-/]\s*\d+[а-я]?)*)(?:\s*,?\s*(строение|стр\.|с\.?|корпус|корп\.|к\.?)\s*(\d+[а-я]?))?',number)
 if not m:return None
 house=re.sub(r'\s+','',m[1]);kind=m[2];unit=m[3]
 if kind:kind='с' if kind.startswith('с') else 'к'
 return (street,house,kind or '',unit or '')
def test_norm():
 assert norm('улица Воронцово Поле, 6-8 с1')==norm('Воронцово Поле улица, 6-8, строение 1')
 assert norm('Малый Ивановский переулок, 2/4с3')==norm('Малый Ивановский переулок, 2/4, строение 3')
 assert norm('Печатников переулок, 18 с2')!=norm('Печатников переулок, 16')
 assert norm('Печатников переулок, 18 с2')!=norm('Печатников переулок, 18 к2')
 assert norm('Печатников переулок, 18 с2')!=norm('Печатников переулок, 18')
 assert norm('Малый Козихинский переулок, 4 с2')!=norm('Большой Козихинский переулок, 4 с2')
 assert norm('Большой Афанасьевский переулок, 27, строения 2, 3, 4') is None
 assert norm('Покровка улица, 22А с7')!=norm('Покровка улица, 22А с1')
 assert norm('Малая Дмитровка улица, 11')!=norm('Дегтярный переулок, 10, строение 2')
 assert norm('Печатников переулок, 18/2')!=norm('Печатников переулок, 18 с2')
 assert norm('Малая Дмитровка улица, 11')!=norm('Малая Дмитровка переулок, 11')
test_norm()
def parse_fields(t):
 # Split only top-level pipes, tolerate nested templates/links; reject malformed fields.
 out={}; start=0; stack=[]; pieces=[]; i=0
 while i<len(t):
  if t[i:i+2] in ('{{','[['):
   stack.append(t[i:i+2]);i+=2;continue
  if t[i:i+2] in ('}}',']]'):
   if stack and stack[-1]==({'}}':'{{',']]':'[['}[t[i:i+2]]):stack.pop()
   i+=2;continue
  if t[i]=='|' and not stack:pieces.append(t[start:i]);start=i+1
  i+=1
 pieces.append(t[start:])
 for f in pieces[1:]:
  if '=' not in f:continue
  k,v=f.split('=',1);k=k.strip();v=v.strip()
  if k in out:return {}
  out[k]=v
 return out
def mon_templates(txt):
 # balanced outer braces (all monuments in recognized canonical pages)
 for m in re.finditer(r'\{\{\s*monument\s*\|',txt,re.I):
  i=m.start()+2;d=1
  while i<len(txt)-1 and d:
   if txt[i:i+2]=='{{':d+=1;i+=2
   elif txt[i:i+2]=='}}':d-=1;i+=2
   else:i+=1
  if d==0:yield parse_fields(txt[m.start()+2:i-2])
def node_text(el,n):
 if el is None:return ''
 return next((ch.text or '' for ch in el if ch.tag.rsplit('}',1)[-1]==n),'')
def xy(pt,ref):
 return ((pt[0]-ref[0])*111195*math.cos(math.radians(ref[1])),(pt[1]-ref[1])*111195)
def ring_inside(p,r):
 x,y=p; inside=False
 for a,b in zip(r,r[1:]+r[:1]):
  if (a[1]>y)!=(b[1]>y) and x<(b[0]-a[0])*(y-a[1])/(b[1]-a[1])+a[0]:inside=not inside
 return inside
def point_dist(p,r):
 def seg(a,b):
  x,y=xy(a,p);X,Y=xy(b,p);u=X-x;v=Y-y;t=max(0,min(1,-(x*u+y*v)/(u*u+v*v))) if u*u+v*v else 0
  return math.hypot(x+t*u,y+t*v)
 return min(seg(a,b) for a,b in zip(r,r[1:]+r[:1]))
def geometry_check(p,g):
 polys=[g['coordinates']] if g['type']=='Polygon' else g['coordinates']
 ins=any(ring_inside(p,poly[0]) and not any(ring_inside(p,h) for h in poly[1:]) for poly in polys)
 d=min(point_dist(p,r) for poly in polys for r in poly)
 return ins,round(d,2)
# Research-only, holdout exclusion applied before any building metadata matching.
def digest(path):
 with open(path,'rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()
SPEC=json.load(open('frame-spec.json'));hold=set(SPEC['holdout_exclusion_ids']);assert len(hold)==70
assert len(set(SPEC['dev_ids']))==30 and not hold.intersection(SPEC['dev_ids'])
assert digest('msk.pack.tar.gz')==SPEC['pack_transport_sha256']=='aa90d2acfa5345c787a18a53b40a37ee6d9744373a45a304f03ce58a115e7475'
assert digest('ruwikivoyage-20261201-pages-articles.xml.bz2')=='55e6a17c989acec42f4cb0f714232d675e7e011449e4a8649062f570d44c10e9'
assert digest('msk-hoith-photo-candidates.json')=='3ff23d0b98b5a373f4314a7199e06d4b1f66798578f33f5bdf41d16844bc6bc7'
with tarfile.open('msk.pack.tar.gz') as tar:
 manifest=json.load(tar.extractfile('msk.pack/manifest.json'))
 assert manifest['footprints_sha256']==SPEC['footprints_sha256'] and manifest['building_count']==290204 and manifest['city']=='msk'
 # Read in archive order; verify every packed file before interpretation.
 blobs={}
 for member in tar:
  n=member.name.split('/')[-1]
  if n not in manifest['files']:continue
  b=tar.extractfile(member).read();m=manifest['files'][n]
  assert len(b)==m['size'] and hashlib.sha256(b).hexdigest()==m['sha256']
  if n=='entries.bin' or n.startswith('data-'):blobs[n]=b
 assert len(blobs)==manifest['shards']+1
ent=blobs.pop('entries.bin')
assert len(ent)==manifest['building_count']*168
def decode(i):
 b=ent[i*168:(i+1)*168];id=b[:120].rstrip(b'\0').decode();shard,o,l=struct.unpack('>IQI',b[120:136]);bounds=struct.unpack('>dddd',b[136:])
 assert re.fullmatch(r'msk-osm-(?:way|relation)-[1-9][0-9]*',id) and 0<=shard<manifest['shards']
 return id,shard,o,l,bounds
def feature(entry):
 id,shard,o,l,bb=entry;b=blobs['data-%03d.bin'%shard]
 assert l>0 and o+l<=len(b)
 j=json.loads(gzip.decompress(b[o:o+l]));assert j['id']==id
 return j
central={};allids=set();byaddr=defaultdict(set);frame_total=0;excluded=0;frame_stats=Counter(); outer=[min(x[0] for x in SPEC['boundary']),min(x[1] for x in SPEC['boundary']),max(x[0] for x in SPEC['boundary']),max(x[1] for x in SPEC['boundary'])]
for i in range(manifest['building_count']):
 e=decode(i);id,s,o,l,b=e;assert id not in allids;allids.add(id)
 mid=((b[0]+b[2])/2,(b[1]+b[3])/2)
 if not (outer[0]<=mid[0]<=outer[2] and outer[1]<=mid[1]<=outer[3]) or not ring_inside(mid,SPEC['boundary']):continue
 frame_total+=1
 if id in hold:excluded+=1;continue
 p=feature(e)['properties'];a=p.get('address','');k=norm(a) if a else None
 central[id]=(a,k)
 frame_stats['map_addressed']+=bool(a)
 frame_stats['fully_parseable_typed_address']+=bool(k)
 if k:byaddr[k].add(id)
assert frame_total==SPEC['population_n']==9594 and excluded==70 and len(central)==9524
hoith=json.load(open('msk-hoith-photo-candidates.json'));assert hoith['footprints_sha256']==SPEC['footprints_sha256']
hoithids=set(hoith['records'] if 'records' in hoith else hoith['Records']).intersection(central)
from urllib.parse import urlparse,unquote
assert digest('wikidata-central-v2.json')=='6dad0a6fec5a32ead3b703fe1443a96101ac5bc032448de69c8a909bf1089528'
assert digest('wikidata-central-precision.json')=='63016cf6e67417ef7b939137f4cfc717593c8222e9cea8abf2791f4275f916e2'
assert digest('wlm-scale-candidates-draft.json')=='788cd257b6c781e4469d4806daf4fb6ee84a4db9a83fce943d8b10141ef15048'
wlm=json.load(open('wlm-scale-candidates-draft.json'))['records']
assert not hold.intersection(wlm)
rows=json.load(open('wikidata-central-v2.json'))['results']['bindings']
prec=json.load(open('wikidata-central-precision.json'))['results']['bindings']
def value(r,k):return r.get(k,{}).get('value','')
def qid(s):
 m=re.fullmatch(r'https?://www\.wikidata\.org/entity/(Q[1-9]\d*)',s)
 return m[1] if m else ''
def coord(s):
 m=re.fullmatch(r'Point\(([-+0-9.eE]+) ([-+0-9.eE]+)\)',s)
 return tuple(map(float,m.groups())) if m else None
subjects=defaultdict(lambda:defaultdict(set))
for r in rows:
 q=qid(value(r,'item'));p=coord(value(r,'loc'))
 if not q or not p:continue
 s=subjects[q];s['coords'].add(p)
 for key in ['itemLabel','class','classLabel','image','heritage','egrkn','category','address']:
  if value(r,key):s[key].add(value(r,key))
precision_by=defaultdict(list)
for r in prec:
 q=qid(value(r,'item'))
 try:p=(float(value(r,'longitude')),float(value(r,'latitude')));precision=float(value(r,'precision'))
 except ValueError:continue
 if q and math.isfinite(precision) and precision>0:precision_by[q].append((p,precision))
# Candidate geometry requires explicit source precision and its uncertainty to fit inside target outline.
# WLM corroboration can make an identity stronger but does not override coarse or conflicting coordinates.
c=Counter();points=[]
strict_building={
 'здание','многоквартирное жилое здание','особняк','здание театра','офисное здание','историческое здание','дом','доходный дом','жилое здание','дворец','здание школы','здание больницы','здание музея','здание гостиницы','здание железнодорожного вокзала','христианский храм','православный храм','храм','православная часовня','часовня','собор','церковь','мечеть','синагога','оборонительная башня','башня',
 'building','historic building','house','residential building','apartment building','mansion','palace','church building','chapel','mosque','synagogue','cathedral','office building','theatre building','school building','hospital building','museum building'}
blocked=re.compile(r'\b(?:ограда|забор|ворота|парк|ансамбль|сквер|фонтан|скульптура|мемориальная доска|бюст|территория|сад|комплекс зданий|усадьба|поместье|монастырь|жилой комплекс|утраченное здание|улица|площадь|метрополитен|станция метрополитена|подземная станция|археологический памятник|фасад|фрагмент)\b',re.I)
scope_block=lambda s:bool(blocked.search(s))
for q,s in subjects.items():
 c['source_qids']+=1
 inside=[p for p in s['coords'] if outer[0]<=p[0]<=outer[2] and outer[1]<=p[1]<=outer[3] and ring_inside(p,SPEC['boundary'])]
 # do not export outcomes for QIDs outside center. Coordinates are public source metadata, not holdout linkage.
 if not inside:continue
 c['qids_with_coord_inside_ring']+=1
 if len(s['coords'])!=1 or len(inside)!=1:c['ambiguous_multiple_coordinates']+=1;continue
 p=inside[0];pr=[pr for p2,pr in precision_by.get(q,[]) if abs(p[0]-p2[0])<=1e-8 and abs(p[1]-p2[1])<=1e-8]
 if not pr:c['missing_matching_precision']+=1;continue
 pr=max(pr)
 if pr>1e-5:c['coarse_precision']+=1;continue
 # reject explicit non-building class, even if another claim says "architecture monument"
 labels={unicodedata.normalize('NFKC',x).lower().replace('ё','е') for x in s['classLabel']}
 names={x.lower().replace('ё','е') for x in s['itemLabel']}
 if any(scope_block(x) for x in labels) or any(re.match(r'^(?:ограда|ворота|фрагмент|фасад|парк|мемориальная доска|скульптура|ансамбль)\b',x) for x in names):
  c['nonbuilding_scope']+=1;continue
 physical=bool(labels.intersection(strict_building))
 points.append({'q':q,'point':p,'precision':pr,'physical':physical})
c['precision_scope_candidate_points']=len(points)
# All frozen footprints are considered for uniqueness. Holdout feature properties are
# never read; only geometry is used and a match to excluded ID is discarded.
grid=defaultdict(list);owners=[[] for _ in points]
for i,r in enumerate(points):
 x,y=r['point'];grid[(math.floor(x*1000),math.floor(y*1000))].append(i)
for i in range(manifest['building_count']):
 e=decode(i);id,shard,o,l,b=e;possible=[]
 for x in range(math.floor(b[0]*1000),math.floor(b[2]*1000)+1):
  for y in range(math.floor(b[1]*1000),math.floor(b[3]*1000)+1):
   for k in grid.get((x,y),[]):
    p=points[k]['point']
    if b[0]<=p[0]<=b[2] and b[1]<=p[1]<=b[3]:possible.append(k)
 if not possible:continue
 geom=feature(e)['geometry']
 for k in possible:
  inside,dist=geometry_check(points[k]['point'],geom)
  if inside:owners[k].append((id,dist))
candidates=defaultdict(list)
def address_norm(s):
 s=re.sub(r'^\s*(?:город\s+Москва|г\.\s*Москва|Москва)\s*,\s*','',s,flags=re.I)
 return norm(s)
def safe_image(value):
 u=urlparse(value)
 if u.scheme not in ('http','https') or u.hostname!='commons.wikimedia.org' or not u.path.startswith('/wiki/Special:FilePath/'):return None
 name=unquote(u.path[len('/wiki/Special:FilePath/'):]).replace('_',' ').strip()
 if len(name.encode())>240 or not re.search(r'\.(jpe?g|png|tiff?|webp)$',name,re.I) or set(name)&set('/\\%:;|#?[]{}<>') or any(unicodedata.category(x) in ('Cc','Cf') for x in name):return None
 return 'File:'+name
for row,own in zip(points,owners):
 if not own:c['point_no_outline']+=1;continue
 if len(own)!=1:c['point_multiple_outlines']+=1;continue
 id,margin=own[0]
 if id not in central:continue
 assert id not in hold
 c['nonholdout_unique_point_qids']+=1
 # Round-trip margin is measured in meters; bound angular precision by conservative 2-axis radius.
 if margin<=row['precision']*111195*math.sqrt(2):c['uncertainty_crosses_outline']+=1;continue
 q=row['q'];s=subjects[q];w=wlm.get(id)
 wlmcor=bool(w and (w['wdid']==q or w['heritage_id'] in s['heritage']))
 parsed={address_norm(a) for a in s['address']};parsed.discard(None)
 exactaddr=central[id][1] is not None and central[id][1] in parsed
 if parsed and (not exactaddr or len(parsed)!=1):c['address_conflict']+=1;continue
 if not row['physical'] and not wlmcor:c['no_explicit_physical_class']+=1;continue
 if not any(s[k] for k in ('image','category','heritage','egrkn')):c['no_pointer']+=1;continue
 images=sorted({x for u in s['image'] if (x:=safe_image(u))})
 trust='exact_wlm_crosswalk' if wlmcor else ('exact_typed_address' if exactaddr else 'coordinate_only_human_review')
 candidates[id].append({'qid':q,'point':list(row['point']),'precision':row['precision'],'point_boundary_m':margin,'trust':trust,'images':images,'has_category':bool(s['category']),'heritage_ids':sorted(x for x in s['heritage'] if re.fullmatch(r'\d{10}',x)),'egrkn_ids':sorted(x for x in s['egrkn'] if re.fullmatch(r'\d{15}',x)),'display_allowed':False,'generation_allowed':False})
out={}
for id,cc in candidates.items():
 if len(cc)!=1:c['multiple_qids_same_outline']+=1;continue
 out[id]=cc[0]
assert not hold.intersection(out)
c['single_qid_review_buildings']=len(out)
for v in out.values():
 c['trust_'+v['trust']]+=1
 if v['images']:c['safe_photo_pointer_buildings']+=1;c['photo_'+v['trust']]+=1
wd_file={id for id,v in out.items() if v['images']};wlm_file={id for id,v in wlm.items() if v['file_title']}
result={'schema':'steria-wikidata-central-nonholdout-review-v1-draft','data_license':'CC0','source':'Wikidata Query Service 2026-12-31; exact queries and response SHA256 retained; source entity link is https://www.wikidata.org/wiki/{qid}','photo_rights':'unverified, no media fetched','bbox_source_rows':len(rows),'bbox_precision_rows':len(prec),'frame_count':len(central),'excluded_holdout':70,'source_counts':dict(c),'wd_unique_review_buildings':len(out),'wd_file_pointer_buildings':len(wd_file),'wlm_overlap_buildings':len(set(out)&set(wlm)),'wlm_overlap_file_buildings':len(wd_file&wlm_file),'wd_new_additional_file_over_wlm_hoith':len(wd_file-wlm_file-hoithids),'union_file_wlm_wd_hoith':len(wd_file|wlm_file|hoithids),'union_all_pointer_wlm_wd_hoith':len(set(out)|set(wlm)|hoithids),'verified_new_photos':0,'records':out}
print(json.dumps(result,ensure_ascii=False,sort_keys=True,indent=2))
