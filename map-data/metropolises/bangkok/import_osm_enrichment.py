#!/usr/bin/env python3
"""Reproducible, offline public POI index for historic Bangkok. No network."""
import argparse, collections, gzip, hashlib, json, pathlib, re
import osmium
from shapely.geometry import Point, shape
from shapely.prepared import prep
from shapely.strtree import STRtree

p = argparse.ArgumentParser(description=__doc__)
p.add_argument('--pbf', required=True, type=pathlib.Path)
p.add_argument('--mask', required=True, type=pathlib.Path)
p.add_argument('--buildings', required=True, type=pathlib.Path)
p.add_argument('--output', required=True, type=pathlib.Path)
a = p.parse_args()
boundary = json.loads(a.mask.read_text())
assert boundary['id'] == 'osm:bangkok:historic-river-core'
mask = shape(boundary['geometry'])
assert mask.is_valid and mask.geom_type in ('Polygon','MultiPolygon')
districts=[(f['id'],prep(shape(f['geometry']))) for f in json.loads(a.mask.with_name('bangkok-districts.geojson').read_text())['features']]
land = prep(mask)
west, south, east, north = mask.bounds

# Explicit public establishments only. Omit offices and private villas,
# addresses of residential buildings, all phone/email/operator/contact tags.
PUBLIC = {
    'amenity': {'restaurant', 'cafe', 'bar', 'fast_food', 'pub', 'place_of_worship',
                'school', 'library', 'hospital', 'clinic', 'pharmacy', 'bank',
                'marketplace', 'post_office', 'community_centre', 'fuel'},
    'tourism': {'hotel', 'guest_house', 'hostel', 'museum', 'attraction',
                'gallery', 'information'},
    'shop': {'convenience', 'supermarket', 'bakery', 'clothes', 'books',
             'mall', 'department_store', 'gift', 'coffee', 'florist',
             'chemist', 'beauty', 'hairdresser', 'sports', 'bicycle'},
    'historic': {'monument', 'memorial', 'castle', 'ruins'},
}
PUBLIC_BUILDINGS = {'hotel', 'retail', 'commercial', 'supermarket', 'temple',
                    'shrine', 'school', 'public', 'civic', 'sports_centre','church','mosque','museum','government','train_station','hospital','religious'}
PRIVATE_BUILDINGS = {'house','residential','apartments','bungalow','detached',
                     'semidetached_house','terrace','dormitory','hut','cabin'}
def clean(s):
    return ' '.join((s or '').split())
def safe(s, limit=160):
    v=clean(s)
    return v if len(v)<=limit and not re.search(r'[@<>\x00-\x1f\x7f\u200b-\u200f\u202a-\u202e\u2060-\u206f]|https?://',v) else ''
def permitted(t):
    for key, values in PUBLIC.items():
        if t.get(key) in values:
            return key+':'+t[key]
    return ''
def aliases(t, name):
    return sorted(set(x for k in ('name:en','name:th') if (x:=safe(t.get(k))) and x!=name))
def address(t):
    # Logged only for public establishments; house number and narrow locality,
    # no unit/resident details. A postcode alone is not a street address.
    number=safe(t.get('addr:housenumber'),40)
    if not number or not re.search(r'\d',number):
        return ''
    return ', '.join(dict.fromkeys(x for k in ('addr:housenumber','addr:street','addr:place','addr:subdistrict','addr:suburb','addr:city','addr:postcode') if (x:=safe(t.get(k),80))))
def locality(t):
    return ', '.join(dict.fromkeys(x for k in ('addr:subdistrict','addr:suburb','addr:city','addr:postcode') if (x:=safe(t.get(k),80))))
raw=(gzip.open(a.buildings,'rb') if a.buildings.suffix=='.gz' else a.buildings.open('rb')).read()
features=json.loads(raw)['features']
building_types={}
building_metadata={}
for f in features:
    prop=f['properties']; tags=prop['tags']; typ=tags.get('building','yes')
    if typ!='yes':
        building_types[f['id']]=typ
    if typ in PUBLIC_BUILDINGS and (name:=safe(prop.get('name'))):
        d={'name':name, 'source_id':prop['source_id'], 'source_version':prop['source_version']}
        d['district_id']=prop['district_id']
        for lang in ('th','en'):
            if val:=safe(tags.get('name:'+lang)): d['name_'+lang]=val
        if aa:=aliases(tags,name): d['aliases']=aa
        if ad:=address(tags): d['address']=ad
        if lo:=locality(tags): d['locality']=lo
        building_metadata[f['id']]=d
pois=[]
counts=collections.Counter()
# Other named POIs are ambiguity signals only; never retain their metadata.
keys=tuple(PUBLIC)+('office','leisure')
tree=STRtree([shape(f['geometry']) for f in features])
blocked=set()
# Filtering in libosmium avoids Python calls for every untagged node.
proc=osmium.FileProcessor(str(a.pbf), osmium.osm.NODE).with_filter(osmium.filter.KeyFilter(*keys))
for node in proc:
    if not node.location.valid() or not (west<=node.lon<=east and south<=node.lat<=north):
        continue
    kind=permitted(node.tags)
    name=safe(node.tags.get('name') or node.tags.get('name:en') or node.tags.get('name:th'))
    point=Point(node.lon,node.lat)
    if not name or not land.covers(point):
        continue
    if not kind:
        if any(node.tags.get(key) not in (None,'no','yes') for key in keys):
            for i in tree.query(point,predicate='within'):
                blocked.add(features[int(i)]['id'])
        continue
    d={'source_id':f'node/{node.id}','source_version':node.version,
       'lat':node.lat,'lon':node.lon,'name':name,'kind':kind}
    d['district_id']=next(did for did,dg in districts if dg.covers(point))
    for lang in ('th','en'):
        if val:=safe(node.tags.get('name:'+lang)): d['name_'+lang]=val
    if aa:=aliases(node.tags,name): d['aliases']=aa
    if ad:=address(node.tags): d['address']=ad
    if lo:=locality(node.tags): d['locality']=lo
    pois.append(d); counts[kind]+=1
reader=osmium.io.Reader(str(a.pbf))
snapshot=reader.header().get('osmosis_replication_timestamp')
reader.close()
if not snapshot: raise ValueError('PBF must contain frozen snapshot timestamp')
out={'version':1,'city':'bangkok','mask_id':boundary['id'],
     'snapshot':snapshot,'buildings_sha256':hashlib.sha256(raw).hexdigest(),
     'building_count':len(features),'license':'ODbL-1.0',
     'building_types':building_types,'building_metadata':building_metadata,'blocked_footprints':sorted(blocked),'pois':sorted(pois,key=lambda x:x['source_id'])}
a.output.write_text(json.dumps(out,ensure_ascii=False,sort_keys=True,separators=(',',':'))+'\n')
print('public named POI nodes',len(pois),'building types',len(building_types),'blocked footprints',len(blocked),'snapshot',snapshot, 'categories',counts)
