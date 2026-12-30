#!/usr/bin/env python3
"""Extract and audit Moscow federal-city mask (R102269) from frozen PBF itself."""
import argparse, collections, datetime, hashlib, json, pathlib
import osmium
from shapely import wkb
from shapely.geometry import mapping, Point
p=argparse.ArgumentParser(description=__doc__)
p.add_argument('--pbf',type=pathlib.Path,required=True)
p.add_argument('--out',type=pathlib.Path,required=True)
a=p.parse_args()
R=102269
EXCLUDED={'no','construction','demolished','ruins'}
def building(tags):
    return tags.get('building') not in (None,'',*EXCLUDED) and tags.get('building:part') in (None,'no')
required=collections.defaultdict(set)
all_build_rels=set(); mask_members=set(); rel_meta=None; build_subrel=set()
for r in osmium.FileProcessor(str(a.pbf),osmium.osm.RELATION):
    if r.id==R:
        assert r.tags.get('admin_level')=='4' and r.tags.get('boundary')=='administrative' and r.tags.get('ISO3166-2')=='RU-MOW',(r.id, list(r.tags))
        rel_meta={'id':r.id,'version':r.version,'name':r.tags.get('name'),'admin_level':r.tags.get('admin_level'),'ISO3166-2':r.tags.get('ISO3166-2')}
        mask_members={m.ref for m in r.members if m.type=='w' and m.role in ('outer','inner','')}
    if building(r.tags) and r.tags.get('type') in ('multipolygon','boundary'):
        all_build_rels.add(r.id)
        for m in r.members:
            if m.type=='w' and m.role in ('outer','inner',''):
                required[m.ref].add(r.id)
            if m.type=='r' and m.role in ('outer','inner',''):
                build_subrel.add(r.id)
assert rel_meta and mask_members, 'R102269 absent/incomplete'
factory=osmium.geom.WKBFactory()
counts=collections.Counter(); seen_required=set(); seen_mask=set(); incomplete_rel=set(); assembled=set()
mask=None
class Audit(osmium.SimpleHandler):
    def way(self,w):
        counts['ways_total']+=1
        missing=sum(not n.location.valid() for n in w.nodes)
        if missing:
            counts['ways_missing_refs']+=1;counts['missing_way_node_refs']+=missing
        if w.id in mask_members:
            seen_mask.add(w.id)
            if missing: counts['mask_ways_missing_refs']+=1
        if w.id in required:
            seen_required.add(w.id)
            if missing: incomplete_rel.update(required[w.id])
        if building(w.tags) and w.is_closed():
            counts['building_closed_ways']+=1
            if missing:counts['building_closed_ways_missing_refs']+=1
    def area(self,area):
        global mask
        if not area.from_way() and area.orig_id()==R:
            mask=wkb.loads(factory.create_multipolygon(area),hex=True)
        if not area.from_way() and area.orig_id() in all_build_rels:
            assembled.add(area.orig_id())
            counts['building_relation_areas_assembled']+=1
Audit().apply_file(str(a.pbf),locations=True,idx='flex_mem')
missing_required=set(required)-seen_required
for w in missing_required: incomplete_rel.update(required[w])
counts['building_relations']=len(all_build_rels)
counts['building_relation_members_missing_ways']=len(missing_required)
counts['building_relations_missing_way_refs']=len(incomplete_rel)
counts['building_relations_nested_members']=len(build_subrel)
counts['building_relations_unassembled']=len(all_build_rels-assembled)
counts['mask_members_total']=len(mask_members)
counts['mask_missing_members']=len(mask_members-seen_mask)
assert mask is not None and mask.is_valid and not mask.is_empty and mask.geom_type in ('Polygon','MultiPolygon'),'mask geometry incomplete'
assert not counts['mask_missing_members'] and not counts['mask_ways_missing_refs'],'mask refs incomplete'
points={'Kremlin':[37.6175,55.7520],'Zelenograd':[37.1925,55.9949],'Troitsk':[37.298,55.484],'Kommunarka':[37.482,55.563], 'Podolsk_outside':[37.545,55.432], 'Khimki_outside':[37.445,55.893]}
checks={k:mask.covers(Point(*v)) for k,v in points.items()}
print('boundary check',checks)
for k,val in checks.items():
    assert val != k.endswith('_outside'),(k,val)
r=osmium.io.Reader(str(a.pbf));h=r.header();snapshot=h.get('osmosis_replication_timestamp');r.close()
meta={'source':'OpenStreetMap','source_url':'https://www.openstreetmap.org/relation/102269','snapshot':snapshot,'retrieved_at':datetime.datetime.now(datetime.timezone.utc).isoformat(),'relation':rel_meta,'bbox':list(mask.bounds),'test_points':checks,'source_md5':hashlib.file_digest(a.pbf.open('rb'),'md5').hexdigest(),'counts':dict(counts)}
a.out.mkdir(parents=True,exist_ok=True)
(a.out/'msk-mask.geojson').write_text(json.dumps({'type':'Feature','id':'osm:relation:102269','properties':meta,'geometry':mapping(mask)},ensure_ascii=False,separators=(',',':'))+'\n')
(a.out/'msk-osm-audit.json').write_text(json.dumps(meta,ensure_ascii=False,indent=2)+'\n')
print(json.dumps(meta,ensure_ascii=False,indent=2))
