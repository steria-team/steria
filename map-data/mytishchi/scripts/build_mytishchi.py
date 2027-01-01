#!/usr/bin/env python3
"""Build compact Moscow GeoJSON and local SQLite spatial index from frozen OSM PBF.

Geometry is never inferred/simplified/clipped to a cadastral parcel. Whole
source building footprints with representative point inside R376977 are kept.
No HTTP. Output sorted by stable element ID and gzip mtime=0 for reproducibility.
"""
import argparse, collections, datetime as dt, gzip, hashlib, json, pathlib, re, sqlite3
import osmium
from shapely import wkb, normalize
from shapely.geometry import shape, mapping
from shapely.prepared import prep

p=argparse.ArgumentParser(description=__doc__)
p.add_argument('--pbf',type=pathlib.Path,required=True)
p.add_argument('--mask',type=pathlib.Path,required=True)
p.add_argument('--source-url',required=True)
p.add_argument('--output',type=pathlib.Path,required=True)
p.add_argument('--index',type=pathlib.Path,required=True)
p.add_argument('--locations',default='flex_mem')
p.add_argument('--allow-incomplete-audited',action='store_true',help='Allow audited incomplete extract, omit every affected building explicitly')
p.add_argument('--extract-provider',default='Geofabrik')
a=p.parse_args()
mask_obj=json.loads(a.mask.read_text())
assert mask_obj['id']=='osm:relation:376977'
mask=shape(mask_obj['geometry'])
assert mask.is_valid and not mask.is_empty
prepared=prep(mask); west,south,east,north=mask.bounds
factory=osmium.geom.WKBFactory()
c=collections.Counter()
tags_keep=('building','building:use','building:levels','building:material','height','roof:shape','start_date','architect','architect:wikidata','wikidata','wikipedia','name:ru','name:en','addr:housenumber','addr:street','addr:place','addr:suburb','addr:city','addr:postcode')
def safe(v,limit=300):
    s=' '.join((v or '').split())
    return s if len(s)<=limit and not re.search(r'[@<>\x00-\x1f\x7f\u200b-\u200f\u202a-\u202e\u2060-\u206f]|https?://',s) else ''
def address(t):
    # A postal code, city or street alone is not a building address.
    number=t.get('addr:housenumber','')
    street=t.get('addr:street') or t.get('addr:place','')
    if not number or not re.search(r'\d',number) or not street:return ''
    locality=t.get('addr:city','')
    if locality and locality.casefold() not in ('мытищи','mytishchi'): return ''
    locality='Мытищи'
    place=t.get('addr:place','')
    return ', '.join(dict.fromkeys(x for x in (locality,place if place!=street else '',street,number) if x))
def packed(x):return json.dumps(x,ensure_ascii=False,separators=(',',':'),sort_keys=True,allow_nan=False)
def building(t):
    return t.get('building') not in (None,'','no','construction','demolished','ruins') and t.get('building:part') in (None,'no')
def envelope(nodes):
    loX=loY=float('inf');hiX=hiY=-float('inf');missing=0
    for n in nodes:
        if n.location.valid():
            x,y=n.lon,n.lat
            loX=min(loX,x);hiX=max(hiX,x);loY=min(loY,y);hiY=max(hiY,y)
        else:missing+=1
    return loX,loY,hiX,hiY,missing
def near(b):return b[0]<=east and b[1]<=north and b[2]>=west and b[3]>=south

# Relation refs for candidate buildings. All missing memberships are counted;
# near-boundary intersections determine Moscow candidates. Outer district
# extract can legitimately omit ways well outside Moscow.
required=collections.defaultdict(set); relations=set(); mask_version=None
for r in osmium.FileProcessor(str(a.pbf),osmium.osm.RELATION):
    if r.id==376977:
        assert r.tags.get('place')=='city' and r.tags.get('name')=='Мытищи' and r.tags.get('wikidata')=='Q23185'
        mask_version=r.version
    if building(r.tags) and r.tags.get('type') in ('boundary','multipolygon'):
        relations.add(r.id)
        for mem in r.members:
            if mem.type=='w' and mem.role in ('outer','inner',''):
                required[mem.ref].add(r.id)
assert mask_version==mask_obj['properties']['relation']['version'], 'mask does not match PBF version'

assert not a.index.exists() and not a.output.exists(), 'refuse overwriting existing immutable outputs'
db=sqlite3.connect(a.index)
db.executescript("""
PRAGMA journal_mode=OFF;
PRAGMA synchronous=OFF;
PRAGMA temp_store=FILE;
PRAGMA cache_size=-64000;
CREATE TABLE buildings(rowid INTEGER PRIMARY KEY,id TEXT UNIQUE NOT NULL,digest BLOB UNIQUE NOT NULL,geom BLOB NOT NULL,props TEXT NOT NULL);
CREATE VIRTUAL TABLE spatial USING rtree(id,minx,maxx,miny,maxy);
""")
db.execute('BEGIN')
seen_members=set(); incomplete=set(); near_rels=set(); assembled=set(); incomplete_ways=set(); mask_equal=False
class Buildings(osmium.SimpleHandler):
    def way(self,w):
        is_build=building(w.tags) and w.is_closed()
        membership=required.get(w.id)
        if not is_build and membership is None:return
        b=envelope(w.nodes)
        if membership:
            seen_members.add(w.id)
            if near(b):near_rels.update(membership)
            if b[4]:incomplete.update(membership)
        if is_build and near(b):
            c['near_closed_building_ways']+=1
            if b[4]:c['near_closed_building_ways_missing_refs']+=1;incomplete_ways.add(w.id)
        elif is_build and b[0]==float('inf'):
            c['closed_building_ways_all_refs_missing_global']+=1
    def area(self,ar):
        global mask_equal
        if not ar.from_way() and ar.orig_id()==376977:
            g=wkb.loads(factory.create_multipolygon(ar),hex=True)
            mask_equal=g.is_valid and g.equals(mask)
        if not building(ar.tags):return
        c['building_areas_global']+=1
        typ='way' if ar.from_way() else 'relation';oid=int(ar.orig_id())
        if typ=='relation':assembled.add(oid)
        ring_bounds=[envelope(r) for r in ar.outer_rings()]
        if not ring_bounds:return
        b=(min(r[0] for r in ring_bounds),min(r[1] for r in ring_bounds),max(r[2] for r in ring_bounds),max(r[3] for r in ring_bounds))
        if not near(b):return
        c['bbox_candidates']+=1
        try:g=wkb.loads(factory.create_multipolygon(ar),hex=True)
        except (ValueError,RuntimeError):c['bad_wkb']+=1;return
        if g.is_empty or not g.is_valid or g.geom_type not in ('Polygon','MultiPolygon'):
            c['invalid_geometry']+=1;return
        if not prepared.covers(g.representative_point()):
            c['outside_mask']+=1;return
        if g.geom_type=='MultiPolygon' and len(g.geoms)==1:g=g.geoms[0]
        if not prepared.covers(g): c['partly_outside_mask']+=1
        tags={k:s for k in tags_keep if (s:=safe(ar.tags.get(k),300))}
        name=safe(ar.tags.get('name:ru') or ar.tags.get('name') or ar.tags.get('name:en'))
        id=f'msk-osm-{typ}-{oid}'
        props={'source':'OpenStreetMap','source_id':f'{typ}/{oid}','source_url':f'https://www.openstreetmap.org/{typ}/{oid}','source_version':int(ar.version),'name':name,'address':address(tags),'tags':tags}
        digest=hashlib.sha256(normalize(g).wkb).digest()
        prev=db.execute('SELECT rowid,id,props FROM buildings WHERE digest=?',(digest,)).fetchone()
        if prev:
            c['duplicate_geometries']+=1
            rid,old_id,old_raw=prev;old=json.loads(old_raw)
            ids=sorted(set(old.get('duplicate_source_ids',[old['source_id']])+[props['source_id']]))
            if old['address']!=props['address'] or old['name']!=props['name']:c['duplicate_identity_differences']+=1
            oldtyp,oldoid=old['source_id'].split('/')
            if (0 if typ=='relation' else 1,oid) < (0 if oldtyp=='relation' else 1,int(oldoid)):
                props['duplicate_source_ids']=ids
                db.execute('UPDATE buildings SET id=?,props=? WHERE rowid=?',(id,packed(props),rid))
            else:
                old['duplicate_source_ids']=ids
                db.execute('UPDATE buildings SET props=? WHERE rowid=?',(packed(old),rid))
            return
        cur=db.execute('INSERT INTO buildings(id,digest,geom,props) VALUES(?,?,?,?)',(id,digest,g.wkb,packed(props)))
        x1,y1,x2,y2=g.bounds
        db.execute('INSERT INTO spatial VALUES(?,?,?,?,?)',(cur.lastrowid,x1,x2,y1,y2))
        c['inserted']+=1
        if c['inserted']%50000==0:print('OSM inserted',c['inserted'],flush=True)
Buildings().apply_file(str(a.pbf),locations=True,idx=a.locations)
assert mask_equal,'PBF mask geometry differs from audited source'
for wid in set(required)-seen_members:incomplete.update(required[wid])
c['near_building_relations']=len(near_rels)
c['near_building_relations_missing_refs']=len(near_rels&incomplete)
c['near_building_relations_unassembled']=len(near_rels-assembled)
c['building_relation_members_missing_globally']=len(set(required)-seen_members)
# For an audited regional extract, fail closed per affected element rather
# than guessing missing nodes/members. A malformed but assembled partial
# relation must not survive merely because the emitted polygon was valid.
for id in sorted([f'msk-osm-way-{w}' for w in incomplete_ways]+[f'msk-osm-relation-{r}' for r in near_rels&incomplete]):
    row=db.execute('SELECT rowid FROM buildings WHERE id=?',(id,)).fetchone()
    if row:
        db.execute('DELETE FROM spatial WHERE id=?',(row[0],))
        db.execute('DELETE FROM buildings WHERE rowid=?',(row[0],))
        c['removed_incomplete_assembled_features']+=1
db.commit()
assert db.execute('PRAGMA integrity_check').fetchone()[0]=='ok'
# Strong requirement for primary final extract, no knowingly corrupt/incomplete
# candidate area within Moscow's enclosing bbox.
if not a.allow_incomplete_audited:
    assert not c['near_closed_building_ways_missing_refs'],dict(c)
    assert not c['near_building_relations_missing_refs'],dict(c)
else:
    c['audited_incomplete_near_elements']=c['near_closed_building_ways_missing_refs']+c['near_building_relations_missing_refs']
if c['near_building_relations_unassembled']:
    print('Warning: near relations not assembled (topology invalid/missing non-way geometry); omitted',c['near_building_relations_unassembled'],flush=True)

sha=hashlib.sha256();raw_size=0
with a.output.open('wb') as raw:
    with gzip.GzipFile(fileobj=raw,mode='wb',filename='',mtime=0,compresslevel=6) as out:
        def write(b):
            global raw_size
            raw_size+=len(b);sha.update(b);out.write(b)
        write(b'{"type":"FeatureCollection","features":[')
        for i,(id,blob,prop) in enumerate(db.execute('SELECT id,geom,props FROM buildings ORDER BY id')):
            g=wkb.loads(blob);d=json.loads(prop)
            if i:write(b',')
            feat={'type':'Feature','id':id,'geometry':mapping(g),'properties':d}
            write(packed(feat).encode())
            c['features']+=1
            c['named']+=bool(d['name']);c['addressed']+=bool(d['address'])
            c['housenumber_tag']+=bool(d['tags'].get('addr:housenumber'))
            c['architect_tag']+=bool(d['tags'].get('architect'))
            c['start_date_tag']+=bool(d['tags'].get('start_date'))
            c['wikidata_tag']+=bool(d['tags'].get('wikidata'))
            c['building_use_tag']+=bool(d['tags'].get('building:use'))
        write(b']}\n')
reader=osmium.io.Reader(str(a.pbf));head=reader.header();snapshot=head.get('osmosis_replication_timestamp');reader.close()
meta={'city':'msk','source':'OpenStreetMap','source_url':a.source_url,'snapshot':snapshot,'source_md5':hashlib.file_digest(a.pbf.open('rb'),'md5').hexdigest(),'license':'ODbL-1.0','license_url':'https://opendatacommons.org/licenses/odbl/1-0/','attribution':'© OpenStreetMap contributors; extract by '+a.extract_provider,'mask_id':'osm:relation:376977','mask_version':mask_version,'mask_bbox_wgs84':list(mask.bounds),'policy':'Representative point inside R376977; retain whole valid source footprint. Excludes building parts, construction, ruins, invalid/incomplete geometries. Only explicit OSM tags and complete numbered street/place address.', 'audited_incomplete_extract':a.allow_incomplete_audited,'uncompressed_sha256':sha.hexdigest(),'uncompressed_bytes':raw_size,'gzip_sha256':hashlib.file_digest(a.output.open('rb'),'sha256').hexdigest(),'gzip_bytes':a.output.stat().st_size,'counts':dict(c),'generated_at':dt.datetime.now(dt.timezone.utc).isoformat()}
a.output.with_name(a.output.name.removesuffix('.gz')+'.meta.json').write_text(json.dumps(meta,ensure_ascii=False,indent=2)+'\n')
print(json.dumps(meta,ensure_ascii=False,indent=2),flush=True)
db.close()
