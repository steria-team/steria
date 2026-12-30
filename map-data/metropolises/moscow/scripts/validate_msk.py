#!/usr/bin/env python3
"""Independent streaming integrity/coverage audit of emitted Moscow artifacts."""
import argparse, collections, gzip, hashlib, json, pathlib, sqlite3
from shapely.geometry import shape
from shapely.prepared import prep
p=argparse.ArgumentParser(description=__doc__)
p.add_argument('--dir',required=True,type=pathlib.Path)
p.add_argument('--index',required=True,type=pathlib.Path)
a=p.parse_args()
mask=shape(json.loads((a.dir/'msk-mask.geojson').read_text())['geometry']);prepared=prep(mask)
meta=json.loads((a.dir/'msk.geojson.meta.json').read_text())
histmeta=json.loads((a.dir/'msk-hoith-enrichment.json.meta.json').read_text())
def stream_features(file):
    # Input is deterministic compact FeatureCollection with no unbounded line
    # read; max buffering one feature plus a 256KiB block.
    decoder=json.JSONDecoder()
    with gzip.open(file,'rt',encoding='utf-8') as f:
        buf=f.read(256*1024);prefix='{"type":"FeatureCollection","features":['
        assert buf.startswith(prefix)
        buf=buf[len(prefix):]
        while True:
            if not buf:buf=f.read(256*1024)
            buf=buf.lstrip()
            if buf.startswith(']}'):assert not (buf[2:]+f.read()).strip();return
            if buf.startswith(','):buf=buf[1:]
            while True:
                try:obj,end=decoder.raw_decode(buf);break
                except json.JSONDecodeError:
                    s=f.read(256*1024)
                    if not s or len(buf)>10*1024*1024:raise
                    buf+=s
            yield obj
            buf=buf[end:]
def streamhash(file):
    with gzip.open(file,'rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()
foot=a.dir/'msk.geojson.gz';hist=a.dir/'msk-hoith-enrichment.json.gz'
assert streamhash(foot)==meta['uncompressed_sha256']
assert streamhash(hist)==histmeta['uncompressed_sha256']
assert hashlib.file_digest(foot.open('rb'),'sha256').hexdigest()==meta['gzip_sha256']
assert hashlib.file_digest(hist.open('rb'),'sha256').hexdigest()==histmeta['gzip_sha256']
db=sqlite3.connect(f'file:{a.index}?mode=ro&immutable=1',uri=True)
seen=set();count=collections.Counter();examples=[]
for f in stream_features(foot):
    id=f['id'];prop=f['properties']
    assert id not in seen and id.startswith('msk-osm-') and f['type']=='Feature'
    seen.add(id)
    assert prop['source']=='OpenStreetMap' and prop['source_id'] == id.replace('msk-osm-','').replace('-','/')
    assert prop['source_url']=='https://www.openstreetmap.org/'+prop['source_id']
    g=shape(f['geometry'])
    assert g.is_valid and not g.is_empty and g.geom_type in ('Polygon','MultiPolygon')
    assert prepared.covers(g.representative_point())
    count['features']+=1;count['named']+=bool(prop['name']);count['addressed']+=bool(prop['address'])
assert count['features']==meta['counts']['features']==db.execute('SELECT count(*) FROM buildings').fetchone()[0]
assert count['named']==meta['counts']['named'] and count['addressed']==meta['counts']['addressed']
# Sidecar is much smaller than geometry, bounded by selected city only.
with gzip.open(hist,'rt',encoding='utf-8') as f:h=json.load(f)
assert h['city']=='msk' and h['version']==1 and h['verified'] is False and h['confidence']=='source_reported'
assert h['footprints_sha256']==meta['uncompressed_sha256']
assert h['license']=='ODbL-1.0' and h['dataset_snapshot']=='2023-11-18'
historical_ids=set();source_ids=set()
for record in h['records']:
    assert record['feature_id'] in seen and record['feature_id'] not in historical_ids
    assert record['source_fid'] not in source_ids
    historical_ids.add(record['feature_id']);source_ids.add(record['source_fid'])
    assert record['match'] in ('exact_address_geometry','exact_name_geometry')
    assert record['iou']>=.65 if record['match']=='exact_address_geometry' else record['iou']>=.85
    if 'r_years_string' in record:assert record.get('year_precision') in ('source_text','approximate_or_sentinel')
    if len(examples)<8 and record.get('r_architect') and record.get('r_years_string'):
        examples.append(record)
assert len(historical_ids)==histmeta['counts']['matched_features']
print(json.dumps({'geometry':dict(count),'historical_matched':len(historical_ids),'historical_ids_unique':True,'source_ids_unique':True,'valid_mask':True,'geometry_validated':True,'examples':examples},ensure_ascii=False,indent=2))
