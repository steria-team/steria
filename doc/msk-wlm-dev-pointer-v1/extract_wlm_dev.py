import bz2,xml.etree.ElementTree as E,re,json,math,unicodedata,hashlib,sys
from collections import Counter,defaultdict
dev=json.load(open('dev30.json')); assert [d['rank'] for d in dev]==list(range(1,31))
assert len({d['id'] for d in dev})==30
assert hashlib.file_digest(open('ruwikivoyage-20261201-pages-articles.xml.bz2','rb'),'sha256').hexdigest()=='55e6a17c989acec42f4cb0f714232d675e7e011449e4a8649062f570d44c10e9'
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
matched=defaultdict(list);pages=rows=0;licensed=set()
norms={d['rank']:norm(d['address']) for d in dev if d['address'] and norm(d['address']) is not None}
for _,el in E.iterparse(bz2.open('ruwikivoyage-20261201-pages-articles.xml.bz2'),events=('end',)):
 if not el.tag.endswith('}page'):continue
 t=node_text(el,'title')
 if t.startswith('Культурное наследие России/Москва/') and '/Центральный округ/' in t:
  r=next((x for x in el if x.tag.endswith('}revision')),None);tx=node_text(r,'text');rev=node_text(r,'id')
  pages+=1
  for f in mon_templates(tx):
   rows+=1
   address=f.get('address','');ad=norm(address)
   try:p=[float(f['long']),float(f['lat'])]
   except (ValueError,KeyError):p=None
   for d in dev:
    if d['rank'] not in norms:continue
    exact=(ad==norms[d['rank']])
    if not exact:continue
    inside,dist=geometry_check(p,d['geometry']) if p else (False,None)
    matched[d['rank']].append({'rank':d['rank'],'id':d['id'],'address':d['address'],'row_address':address,'knid':f.get('knid',''),'knid-new':f.get('knid-new',''),'complex':f.get('complex',''),'status':f.get('status',''),'type':f.get('type',''),'name':f.get('name',''),'image':f.get('image',''),'commonscat':f.get('commonscat',''),'wdid':f.get('wdid',''),'point':p,'precise':f.get('precise',''),'inside':inside,'boundary_m':dist,'page':t,'revision':rev,'timestamp':node_text(r,'timestamp')})
 el.clear()
print(json.dumps({'pages':pages,'rows':rows,'dev_addressed':len(norms),'matched_devs':len(matched),'matches':matched},ensure_ascii=False,indent=2))
