#!/usr/bin/env python3
"""Offline extraction of OSM building areas from a downloaded regional PBF.

Use a validated GeoJSON boundary polygon (island/city), not a district bbox.
The representative point of every included source footprint is inside the
mask. Whole footprints are retained, never reshaped along the boundary.
Only explicit source tags are copied. No residential owner information.
"""
import argparse, collections, datetime as dt, gzip, hashlib, json, pathlib
import osmium
from shapely import wkb, normalize
from shapely.geometry import shape, mapping
from shapely.prepared import prep

PARSER = argparse.ArgumentParser(description=__doc__)
PARSER.add_argument('--region', required=True, choices=['bangkok'])
PARSER.add_argument('--pbf', required=True, type=pathlib.Path)
PARSER.add_argument('--mask', required=True, type=pathlib.Path)
PARSER.add_argument('--output', required=True, type=pathlib.Path)
PARSER.add_argument('--source-url', required=True)
PARSER.add_argument('--snapshot', required=True, help='Date of frozen downloaded file, not realtime')
PARSER.add_argument('--index', default='flex_mem', help='PBF node location index type')
args = PARSER.parse_args()
mask_feature = json.loads(args.mask.read_text())
mask = shape(mask_feature['geometry'])
if mask.geom_type not in ('Polygon','MultiPolygon') or not mask.is_valid or mask.is_empty:
    raise ValueError('Expected valid polygonal land or administrative mask')
if args.region=='samui' and mask_feature.get('id')!='osm:relation:16507025':
    raise ValueError('Samui must be the main physical island: relation 16507025')
if args.region=='spb' and mask_feature.get('id')!='osm:relation:337422':
    raise ValueError('SPb must be the city administrative boundary: relation 337422')
assert mask_feature['id']=='osm:bangkok:historic-river-core'
prepared=prep(mask)
districts=[(f['id'],prep(shape(f['geometry']))) for f in json.loads(args.mask.with_name('bangkok-districts.geojson').read_text())['features']]
PUBLIC_BUILDINGS={'hotel','retail','commercial','supermarket','temple','shrine','school','public','civic','sports_centre','church','mosque','museum','government','train_station','hospital','religious'}
minx,miny,maxx,maxy=mask.bounds
factory=osmium.geom.WKBFactory()
features={}
counts=collections.Counter()
# Restrict output to useful public source labels and architecture attributes.
PASSTHROUGH=('building','building:levels','building:material','height','roof:shape',
             'wikidata',
             'name:th','name:en','name:ru','addr:housenumber','addr:street',
             'addr:place','addr:suburb','addr:city','addr:postcode')
def pack_address(t):
    return ', '.join(dict.fromkeys(t[k] for k in ('addr:housenumber','addr:street','addr:place',
        'addr:suburb','addr:city','addr:postcode') if t.get(k)))
class Buildings(osmium.SimpleHandler):
    def area(self, area):
        b=area.tags.get('building')
        if not b or b in ('no','construction','demolished','ruins') or area.tags.get('building:part') not in (None,'no'):
            return
        counts['country_building_areas_seen']+=1
        # Cheap conservative envelope check before expensive WKB/object creation.
        # If rings have disconnected components their combined envelope is used.
        xs=[]; ys=[]
        for ring in area.outer_rings():
            for n in ring:
                if n.location.valid():
                    xs.append(n.lon);ys.append(n.lat)
        if not xs or max(xs)<minx or min(xs)>maxx or max(ys)<miny or min(ys)>maxy:
            return
        counts['bbox_candidates']+=1
        try:
            g=wkb.loads(factory.create_multipolygon(area),hex=True)
        except (RuntimeError,ValueError):
            counts['bad_wkb']+=1
            return
        if g.is_empty or not g.is_valid or g.geom_type not in ('Polygon','MultiPolygon'):
            counts['invalid_geometry']+=1
            return
        if not prepared.covers(g.representative_point()):
            counts['outside_mask']+=1
            return
        # Simplify the container type only, not the footprint coordinates.
        if g.geom_type=='MultiPolygon' and len(g.geoms)==1:
            g=g.geoms[0]
        if not prepared.covers(g):
            counts['partly_outside_mask']+=1
        typ='way' if area.from_way() else 'relation'
        oid=int(area.orig_id())
        key=f'{args.region}-osm-{typ}-{oid}'
        tags={k:area.tags.get(k) for k in PASSTHROUGH if area.tags.get(k)}
        name=area.tags.get('name') or area.tags.get('name:en') or area.tags.get('name:th') or ''
        if b not in PUBLIC_BUILDINGS:
            tags={k:v for k,v in tags.items() if not k.startswith(('addr:','name:','architect','wiki')) and k!='start_date'}; name=''
        district=[did for did,dg in districts if dg.covers(g.representative_point())]
        assert district, 'footprint outside all districts'
        props={'source':'OpenStreetMap','source_id':f'{typ}/{oid}',
               'source_url':f'https://www.openstreetmap.org/{typ}/{oid}',
               'source_version':int(area.version),'name':name,'address':pack_address(tags),
               'tags':tags,'district_id':district[0]}
        # Some closed, tagged outer ways and building relations describe
        # exactly the same polygon. Prefer the relation, retain both IDs.
        digest=hashlib.sha256(normalize(g).wkb).digest()
        prior=features.get(digest)
        if prior:
            counts['duplicate_geometries']+=1
            sources=prior['properties'].get('duplicate_source_ids',[prior['properties']['source_id']])+[props['source_id']]
            if typ=='relation' and not prior['id'].startswith(args.region+'-osm-relation-'):
                props['duplicate_source_ids']=sources
            else:
                prior['properties']['duplicate_source_ids']=sources
                return
        features[digest]={'type':'Feature','id':key,'geometry':mapping(g),'properties':props}
h=Buildings()
# Area assembly handles closed ways and multipolygon relations; location index
# maintains real OSM topology. No HTTP in the extraction itself.
h.apply_file(str(args.pbf), locations=True, idx=args.index)
out=sorted(features.values(),key=lambda f:f['id'])
counts['features']=len(out)
counts['named']=sum(bool(f['properties']['name']) for f in out)
counts['addressed']=sum(bool(f['properties']['address']) for f in out)
counts['housenumber']=sum('addr:housenumber' in f['properties']['tags'] for f in out)
counts['wikidata']=sum('wikidata' in f['properties']['tags'] for f in out)
counts['architect']=sum('architect' in f['properties']['tags'] for f in out)
counts['start_date']=sum('start_date' in f['properties']['tags'] for f in out)
assert len({f['id'] for f in out})==len(out)
for feat in out:
    g=shape(feat['geometry'])
    assert g.is_valid and prepared.covers(g.representative_point())
fc={'type':'FeatureCollection','features':out}
raw=json.dumps(fc,ensure_ascii=False,separators=(',',':'),allow_nan=False).encode()
args.output.write_bytes(gzip.compress(raw,mtime=0))
reader=osmium.io.Reader(str(args.pbf)); header=reader.header()
replication={key:header.get(key) for key in ('osmosis_replication_timestamp','osmosis_replication_sequence_number','osmosis_replication_base_url')}
reader.close()
with args.pbf.open('rb') as f: source_md5=hashlib.file_digest(f,'md5').hexdigest()
meta={'replication':replication,'source_md5':source_md5,'region':args.region,'snapshot_date':args.snapshot,'download_url':args.source_url,
      'source_bytes':args.pbf.stat().st_size,'attribution':'© OpenStreetMap contributors; source extract processed by BBBike',
      'license':'ODbL-1.0','license_url':'https://opendatacommons.org/licenses/odbl/1-0/',
      'mask_id':mask_feature['id'],'mask_retrieved_at':mask_feature['properties']['retrieved_at'],
      'mask_bbox_wgs84':list(mask.bounds),'filter':'point on source footprint within exact mask; full source shape retained',
      'output_sha256':hashlib.sha256(args.output.read_bytes()).hexdigest(),'uncompressed_sha256':hashlib.sha256(raw).hexdigest(),
      'counts':dict(counts),'output_bytes':args.output.stat().st_size}
args.output.with_name(args.output.name+'.meta.json').write_text(json.dumps(meta,ensure_ascii=False,indent=2)+'\n')
print(json.dumps(meta,ensure_ascii=False,indent=2),flush=True)
