import collections,gzip,hashlib,json,pathlib,re
from shapely.geometry import shape,Point
from shapely.prepared import prep
p=pathlib.Path('out')
data=gzip.open(p/'bangkok.geojson.gz','rb').read()
f=json.loads(data)['features']
d=json.loads((p/'bangkok-districts.geojson').read_text())['features']
mask=prep(shape(json.loads((p/'bangkok-mask.geojson').read_text())['geometry']))
districts={x['id']:prep(shape(x['geometry'])) for x in d}
s=json.loads((p/'bangkok-osm-enrichment.json').read_text())
m=json.loads((p/'bangkok.geojson.gz.meta.json').read_text())
ids={x['id'] for x in f}
assert len(ids)==len(f)==s['building_count']==m['counts']['features']
assert hashlib.sha256(data).hexdigest()==s['buildings_sha256']==m['uncompressed_sha256']
assert hashlib.sha256((p/'bangkok.geojson.gz').read_bytes()).hexdigest()==m['output_sha256']
private={'house','residential','apartments','bungalow','detached','semidetached_house','terrace','dormitory','hut','cabin'}
c=collections.Counter()
for x in f:
 prop=x['properties'];g=shape(x['geometry']);point=g.representative_point()
 assert g.is_valid and not g.is_empty and mask.covers(point) and districts[prop['district_id']].covers(point)
 assert not set(prop['tags'])&{'start_date','architect','architect:wikidata','phone','email'}
 if prop['tags']['building'] in private: assert not prop['name'] and not prop['address'] and not any(k.startswith(('name:','addr:')) for k in prop['tags'])
 c[prop['district_id']]+=1
assert set(s['building_metadata'])|set(s['building_types'])|set(s['blocked_footprints']) <= ids
pc=collections.Counter()
for q in s['pois']:
 pt=Point(q['lon'],q['lat']);assert districts[q['district_id']].covers(pt) and mask.covers(pt)
 assert not set(q)&{'phone','email','operator','contact','website'}
 pc[q['district_id']]+=1
assert len({q['source_id'] for q in s['pois']})==len(s['pois'])
cards=json.loads((p/'bangkok-landmark-cards.json').read_text())['cards']
for q in cards:
 assert q['related_footprint_id'] in ids
 assert all(v['source_url'].startswith('https://') for v in q['claims'].values())
 if q['scope']!='building': assert not any(k.startswith('construction') or k=='architect' for k in q['claims'])
print(json.dumps({'footprints_by_district':c,'poi_by_district':pc,'named_building_metadata':len(s['building_metadata']),'poi_th':sum('name_th' in q for q in s['pois']),'poi_en':sum('name_en' in q for q in s['pois']),'cards':len(cards),'result':'PASS'},indent=2))
