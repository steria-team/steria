#!/usr/bin/env python3
"""Build exact MVP administrative mask from a frozen OSM PBF."""
import argparse, json, pathlib
import osmium
from shapely import wkb, union_all
from shapely.geometry import mapping
p=argparse.ArgumentParser();p.add_argument('pbf',type=pathlib.Path);p.add_argument('out',type=pathlib.Path);a=p.parse_args()
IDS={92053:'Phra Nakhon District',92056:'Samphanthawong District',92061:'Bang Rak District',3147280:'Khlong San District',2939953:'Bangkok Yai District'}
f=osmium.geom.WKBFactory(); districts={}
class H(osmium.SimpleHandler):
 def area(self,o):
  if o.from_way() or o.orig_id() not in IDS: return
  t=o.tags; oid=o.orig_id()
  assert t.get('admin_level')=='6' and t.get('boundary')=='administrative' and t.get('name:en')==IDS[oid]
  g=wkb.loads(f.create_multipolygon(o),hex=True);assert g.is_valid and not g.is_empty
  districts[oid]=(g,{'source_id':f'relation/{oid}','source_version':o.version,'name_en':t.get('name:en'),'name_th':t.get('name:th'),'wikidata':t.get('wikidata')})
h=H();h.apply_file(str(a.pbf),locations=True,idx='flex_mem')
assert set(districts)==set(IDS),set(districts)
mask=union_all([districts[i][0] for i in sorted(districts)])
assert mask.is_valid and not mask.is_empty
assert abs(sum(g.area for g,_ in districts.values())-mask.area)<1e-10, 'district interiors overlap'
reader=osmium.io.Reader(str(a.pbf)); header=reader.header(); snapshot=header.get('osmosis_replication_timestamp'); box=header.box();reader.close()
assert snapshot
assert box.bottom_left.lon<mask.bounds[0]<mask.bounds[2]<box.top_right.lon and box.bottom_left.lat<mask.bounds[1]<mask.bounds[3]<box.top_right.lat
meta={'source':'OpenStreetMap','license':'ODbL-1.0','retrieved_at':snapshot,'district_relation_ids':sorted(IDS),'districts':[districts[i][1] for i in sorted(districts)]}
a.out.write_text(json.dumps({'type':'Feature','id':'osm:bangkok:historic-river-core','properties':meta,'geometry':mapping(mask)},ensure_ascii=False,separators=(',',':'))+'\n')
a.out.with_name('bangkok-districts.geojson').write_text(json.dumps({'type':'FeatureCollection','features':[{'type':'Feature','id':f'osm:relation:{i}','properties':districts[i][1],'geometry':mapping(districts[i][0])} for i in sorted(districts)]},ensure_ascii=False,separators=(',',':'))+'\n')
print('mask',mask.geom_type,mask.bounds,'snapshot',snapshot)
