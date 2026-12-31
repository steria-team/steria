import argparse, csv, gzip, hashlib, json, struct, tarfile, subprocess, pathlib, io
parser=argparse.ArgumentParser(description='Regenerate the frozen cohort from the exact pinned data packs. No network access.')
parser.add_argument('--root',type=pathlib.Path,default=pathlib.Path(__file__).resolve().parents[2])
parser.add_argument('--out',type=pathlib.Path,required=True,help='Separate directory for validation output; never overwrite the frozen cohort.')
args=parser.parse_args()
ROOT=args.root.resolve()
SEED='steria-building-research-2026-12-31-v1'
FIELDS=('years','architect','style','purpose')
def rank(city,key): return hashlib.sha256(f'{SEED}:{city}:{key}'.encode()).hexdigest()
def sha(p):
 h=hashlib.sha256()
 with p.open('rb') as f:
  for b in iter(lambda:f.read(1<<20),b''):h.update(b)
 return h.hexdigest()
def frozen(city,items):
 # all physical rows before examining facts; no post-selection based on outcome
 unique={v[0]:v for v in items}
 return sorted(unique.values(),key=lambda v:rank(city,v[0]))[:20]
def prop_row(city,key,props):
 f=props.get('reported') or {}; t=props.get('tags') or {}
 def value(k):
  x=f.get(k)
  return x.get('value','') if isinstance(x,dict) else ''
 return dict(city=city,subject_id=key,name=props.get('name',''),address=props.get('address',''),
  years=value('years'),architect=value('architect'),style=value('style'),purpose=value('purpose'),original_purpose=value('original_purpose'),
  identity_hint='address_or_name' if props.get('name') or props.get('address') else 'no_name_or_address_in_snapshot',
  physical_scope='review_required',baseline_scope='pinned_static_data_only',review='pending',search_state='unrun')
def stream_pack(city,fn):
 parts=sorted((ROOT/'map-data').glob(f'{city}.pack.tar.gz.part*')); p=subprocess.Popen(['cat',*map(str,parts)],stdout=subprocess.PIPE)
 try:
  with tarfile.open(fileobj=p.stdout,mode='r|gz') as tar:
   fn(tar)
 finally:
  p.stdout.close(); p.wait()
def metro(city):
 entries=[]
 def read_index(t):
  for m in t:
   if m.name.endswith('/entries.bin'):
    b=t.extractfile(m).read()
    for i in range(0,len(b),168):
     e=b[i:i+168];key=e[:120].rstrip(b'\0').decode(); shard,off,n=struct.unpack('>IQI',e[120:136]);entries.append((key,shard,off,n))
 stream_pack(city,read_index)
 sample=frozen(city,entries); by_shard={}
 for key,s,o,n in sample:by_shard.setdefault(s,[]).append((key,o,n))
 result={}
 def read_rows(t):
  for m in t:
   name=pathlib.PurePosixPath(m.name).name
   if name.startswith('data-') and name.endswith('.bin'):
    s=int(name[5:-4])
    if s in by_shard:
     b=t.extractfile(m).read()
     for key,o,n in by_shard[s]:
      feat=json.loads(gzip.decompress(b[o:o+n]));assert feat['id']==key
      result[key]=prop_row(city,key,feat['properties'])
 stream_pack(city,read_rows)
 assert len(result)==20
 return [result[v[0]] for v in sample],len(entries)
rows=[]; source={}
for city in ('msk','bangkok','nyc'):
 r,n=metro(city);rows+=r
 source[city]={'frame_count':n,'transport_sha256':(ROOT/'map-data'/f'{city}.pack.tar.gz.sha256').read_text().split()[0]}
city='samui';p=ROOT/'map-data/samui.geojson.gz'
data=json.load(gzip.open(p));items=[(x['id'],x['properties']) for x in data['features']]
rows += [prop_row(city,key,props) for key,props in frozen(city,items)]
source[city]={'frame_count':len(items),'sha256':sha(p)}
city='spb';p=ROOT/'internal/houses/dataset/spb_houses.csv.gz'
items=[]
with gzip.open(p,'rt') as f:
 for x in csv.DictReader(f):
  address=x['r_adress'];coords=''
  if x['lat'] and x['lon']:
   try: coords=f"|{float(x['lat']):.6f}|{float(x['lon']):.6f}"
   except ValueError: pass
  key=hashlib.sha256((address+coords).encode()).hexdigest()[:16]
  items.append((key,x))
for key,x in frozen(city,items):
 rows.append(dict(city=city,subject_id=key,name=x['r_name'],address=x['r_adress'],years=x['r_years_string'],architect=x['r_architect'],style=x['r_style'],purpose='',original_purpose='',identity_hint='address_or_name' if x['r_adress'] else 'no_name_or_address_in_snapshot',physical_scope='review_required',baseline_scope='pinned_static_data_only',review='pending',search_state='unrun'))
source[city]={'frame_count':len(set(v[0] for v in items)),'sha256':sha(p)}
assert len(rows)==100
out=args.out.resolve()
if out == pathlib.Path(__file__).parent.resolve():
 raise SystemExit('Use a separate output directory; keep the original cohort frozen.')
out.mkdir(parents=True,exist_ok=True)
with (out/'cohort.json').open('w') as f:json.dump({'seed':SEED,'sources':source,'rows':rows},f,ensure_ascii=False,indent=2);f.write('\n')
with (out/'cohort.csv').open('w') as f:w=csv.DictWriter(f,fieldnames=rows[0].keys());w.writeheader();w.writerows(rows)
print('sha256',sha(out/'cohort.json'))
for city in source:
 r=[x for x in rows if x['city']==city];print(city,source[city]['frame_count'],sum(x['identity_hint']=='address_or_name' for x in r),sum(any(x[k] for k in FIELDS+('original_purpose',)) for x in r),{k:sum(bool(x[k]) for x in r) for k in FIELDS+('original_purpose',)})
