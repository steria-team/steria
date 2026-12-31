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
central={};allids=set();byaddr=defaultdict(set);frame_total=0;excluded=0;frame_stats=Counter()
for i in range(manifest['building_count']):
 e=decode(i);id,s,o,l,b=e;assert id not in allids;allids.add(id)
 mid=((b[0]+b[2])/2,(b[1]+b[3])/2)
 if not ring_inside(mid,SPEC['boundary']):continue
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
# Scope gate is intentionally identical to the DEV-only draft gate.
nonbuilding=re.compile(r'\b(?:ограда|ворота|парк|ансамбль|сквер|фонтан|памятник|скульптура|мемориал|надгробие|бюст|территория|сад)\b',re.I)
rows=[];counts=Counter();matched_ids=set()
for _,el in E.iterparse(bz2.open('ruwikivoyage-20261201-pages-articles.xml.bz2'),events=('end',)):
 if not el.tag.endswith('}page'):continue
 t=node_text(el,'title')
 if t.startswith('Культурное наследие России/Москва/') and '/Центральный округ/' in t:
  rev=next((x for x in el if x.tag.endswith('}revision')),None);tx=node_text(rev,'text');rev_id=node_text(rev,'id')
  counts['source_pages']+=1
  for f in mon_templates(tx):
   counts['source_rows']+=1
   k=norm(f.get('address',''))
   if not k or k not in byaddr:continue
   counts['exact_address_source_rows']+=1
   matched_ids.update(byaddr[k])
   if nonbuilding.search(f.get('name','')):counts['nonbuilding_scope']+=1;continue
   if not re.fullmatch(r'\d{10}',f.get('knid','')):counts['invalid_id']+=1;continue
   if f.get('status',''):counts['nonempty_status']+=1;continue
   if f.get('type','')!='architecture':counts['not_architecture']+=1;continue
   if f.get('precise','')!='yes':counts['imprecise']+=1;continue
   try:p=(float(f['long']),float(f['lat']))
   except (ValueError,KeyError):counts['missing_point']+=1;continue
   if not all(map(math.isfinite,p)) or not 37<=p[0]<=38 or not 55<=p[1]<=56:counts['invalid_point']+=1;continue
   rows.append({'point':p,'key':k,'fields':{q:f.get(q,'') for q in ['address','knid','knid-new','wdid','name','image','commonscat','complex','precise']},'page':t,'revision':rev_id,'timestamp':node_text(rev,'timestamp')})
 el.clear()
counts['eligible_address_point_rows']=len(rows)
# Point-bin geometry join uses only immutable base polygon, including excluded holdout
# geometry solely to check global ambiguity. No holdout properties or match IDs emitted.
sizes=1000
grid=defaultdict(list)
for i,r in enumerate(rows):
 p=r['point'];grid[(math.floor(p[0]*sizes),math.floor(p[1]*sizes))].append(i)
owners=[[] for _ in rows]
for i in range(manifest['building_count']):
 e=decode(i);id,s,o,l,b=e
 possible=[]
 for x in range(math.floor(b[0]*sizes),math.floor(b[2]*sizes)+1):
  for y in range(math.floor(b[1]*sizes),math.floor(b[3]*sizes)+1):
   for k in grid.get((x,y),[]):
    p=rows[k]['point']
    if b[0]<=p[0]<=b[2] and b[1]<=p[1]<=b[3]:possible.append(k)
 if not possible:continue
 geom=feature(e)['geometry']
 for k in possible:
  inside,dist=geometry_check(rows[k]['point'],geom)
  if inside and dist>0:owners[k].append(id)
matched=defaultdict(list)
for row,own in zip(rows,owners):
 if not own:counts['point_in_no_outline']+=1;continue
 if len(own)!=1:counts['point_in_multiple_outlines']+=1;continue
 id=own[0]
 if id not in central or id not in byaddr[row['key']]:counts['point_wrong_outline']+=1;continue
 assert id not in hold
 matched[id].append(row)
counts['unique_point_exact_address_rows']=sum(map(len,matched.values()))
# Duplicate source ID / physical-scope candidates reject all rather than pick one.
byknid=defaultdict(set)
for id,rr in matched.items():
 for r in rr:byknid[r['fields']['knid']].add(id)
accepted={}
for id,rr in matched.items():
 if len(rr)!=1 or len(byknid[rr[0]['fields']['knid']])!=1:counts['ambiguous_building_ids']+=1;continue
 accepted[id]=rr[0]
def safe_title(s):
 s=s.replace('_',' ').strip()
 if s and len(s.encode())<=240 and re.search(r'\.(jpe?g|png|tiff?|webp)$',s,re.I) and not (set(s)&set('/\\%:;|#?[]{}<>')) and not any(unicodedata.category(c) in ('Cc','Cf') for c in s):return 'File:'+s
 return None
title_ids=defaultdict(set)
for id,row in accepted.items():
 title=safe_title(row['fields']['image'])
 if title:title_ids[title].add(id)
out={}
for id,row in accepted.items():
 f=row['fields'];title=safe_title(f['image'])
 if title and len(title_ids[title])!=1:counts['duplicate_file_title']+=1;title=None
 if not title:counts['category_only_candidate']+=1
 else:counts['safe_file_title_candidate']+=1
 out[id]={'address_key':list(row['key']),'heritage_id':f['knid'],'point':list(row['point']),'file_title':title,'technical_category':'Russian heritage ID '+f['knid'],'source_revision_url':'https://ru.wikivoyage.org/wiki/Special:PermanentLink/'+row['revision'],'source_revision':row['revision'],'source_date':row['timestamp'],'wdid':f['wdid'],'scope':'physical-building candidate; exact visual and license unverified','display_allowed':False,'generation_allowed':False}
assert not set(out).intersection(hold) and all(not v['display_allowed'] and not v['generation_allowed'] for v in out.values())
fileids={id for id,v in out.items() if v['file_title']}
result={'schema':'steria-wlm-nonholdout-candidate-v1-draft','source':'Russian Wikivoyage contributors, WLM Russia lists; CC BY-SA 4.0; normalized candidate metadata only, exact original page revision per row','license_url':'https://creativecommons.org/licenses/by-sa/4.0/','dump_url':'https://dumps.wikimedia.org/ruwikivoyage/20261201/ruwikivoyage-20261201-pages-articles.xml.bz2','dump_sha256':digest('ruwikivoyage-20261201-pages-articles.xml.bz2'),'pack_transport_sha256':SPEC['pack_transport_sha256'],'footprints_sha256':SPEC['footprints_sha256'],'map_license':'ODbL-1.0, © OpenStreetMap contributors, © how-old-is-this.house, 2024','scope':'frozen inner Garden Ring, excluding 70 holdout IDs before matching','frame_population':frame_total,'excluded_holdout':excluded,'nonholdout_population':len(central),'frame_stats':dict(frame_stats),'matched_address_buildings':len(matched_ids),'source_counts':dict(counts),'exact_building_review_candidates':len(out),'exact_file_title_review_candidates':len(fileids),'existing_hoith_pointer_buildings':len(hoithids),'overlap_hoith_all_wlm':len(hoithids.intersection(out)),'overlap_hoith_file_wlm':len(hoithids.intersection(fileids)),'new_wlm_pointer_buildings_over_hoith':len(set(out)-hoithids),'new_wlm_file_pointer_buildings_over_hoith':len(fileids-hoithids),'union_wlm_hoith':len(set(out)|hoithids),'verified_new_photos':0,'records':out}
print(json.dumps(result,ensure_ascii=False,sort_keys=True,indent=2))
