#!/usr/bin/env python3
"""Link frozen 2023 HOITH to current Moscow footprints, conservatively.

A match only identifies the catalog row, NOT independent verification of its
historical assertions. Exact normalized address or distinctive exact name +
strong unique overlap; no nearest-centre matching. Geometry-only candidates
are counted but excluded. No Internet, no invented years/architects.
"""
import argparse, collections, datetime as dt, gzip, hashlib, json, math, pathlib, re, sqlite3, struct
import numpy as np
from shapely import wkb, transform
from shapely.errors import GEOSException
from shapely.geometry import shape
from shapely.prepared import prep

p=argparse.ArgumentParser(description=__doc__)
p.add_argument('--gpkg',type=pathlib.Path,required=True)
p.add_argument('--osm-index',type=pathlib.Path,required=True)
p.add_argument('--osm-meta',type=pathlib.Path,required=True)
p.add_argument('--mask',type=pathlib.Path,required=True)
p.add_argument('--output',type=pathlib.Path,required=True)
p.add_argument('--work',type=pathlib.Path,required=True)
a=p.parse_args()
assert not a.output.exists() and not a.work.exists()
osm_meta=json.loads(a.osm_meta.read_text())
mask=shape(json.loads(a.mask.read_text())['geometry']);prepared=prep(mask)
SOURCE_SHA='460eb74f35bb9be43ad095ca61738fd3402fad976949639e94563839e91f0fc8'
assert hashlib.file_digest(a.gpkg.open('rb'),'sha256').hexdigest()==SOURCE_SHA
src=sqlite3.connect(f'file:{a.gpkg}?mode=ro&immutable=1',uri=True);src.row_factory=sqlite3.Row
osm=sqlite3.connect(f'file:{a.osm_index}?mode=ro',uri=True)
work=sqlite3.connect(a.work)
work.executescript('''
 PRAGMA journal_mode=OFF;PRAGMA synchronous=OFF;PRAGMA temp_store=FILE;PRAGMA cache_size=-32000;
 CREATE TABLE claims(feature_id TEXT NOT NULL,source_fid INTEGER NOT NULL,PRIMARY KEY(feature_id,source_fid));
 CREATE TABLE accepted(feature_id TEXT NOT NULL,source_fid INTEGER PRIMARY KEY,payload TEXT NOT NULL,zone TEXT NOT NULL);
 CREATE INDEX accepted_feature ON accepted(feature_id);
''')
counts=collections.Counter(); byzone=collections.defaultdict(collections.Counter)
def packed(x):return json.dumps(x,ensure_ascii=False,separators=(',',':'),sort_keys=True,allow_nan=False)
from address_match import safe, words, historical_address, osm_address, distinctive
from geometry_match import choose_overlap
def gpkg_geom(blob):
    assert len(blob)>=8 and blob[:2]==b'GP' and blob[2]==0
    flags=blob[3]
    if flags&0x10:return None
    endian='<' if flags&1 else '>'
    assert struct.unpack(endian+'i',blob[4:8])[0]==3857
    envelope={0:0,1:32,2:48,3:48,4:64}[(flags>>1)&7]
    g=wkb.loads(blob[8+envelope:])
    if g.is_empty or not g.is_valid or g.geom_type not in ('Polygon','MultiPolygon'):return None
    # The only source CRS in this pinned GPKG is EPSG:3857. Exact spherical
    # inverse Web Mercator; preserves ring topology, discards optional Z only.
    def inverse(xy):
        return np.column_stack((xy[:,0]*180/(math.pi*6378137), np.degrees(2*np.arctan(np.exp(xy[:,1]/6378137))-math.pi/2)))
    g=transform(g,inverse,include_z=False)
    return g if g.is_valid and not g.is_empty else None
def candidates(g):
    x1,y1,x2,y2=g.bounds
    return osm.execute('SELECT b.id,b.geom,b.props FROM spatial s JOIN buildings b ON b.rowid=s.id WHERE s.minx<=? AND s.maxx>=? AND s.miny<=? AND s.maxy>=?',(x2,x1,y2,y1))
def year_num(x):
    return int(x) if isinstance(x,(float,int)) and math.isfinite(x) and x==int(x) and 1000<=x<=2023 else None
def source_year_text(s):
    # Keep original phrases, including approximate dates. Never extrapolate
    # r_year_int to a missing text field.
    v=safe(s,120)
    return v if v and not re.fullmatch(r'(?:0|00|0000|9999)',v) else ''
def fact_fields(row,props,key):
    d={}
    for k,lim in [('r_name',240),('r_adress',400),('r_architect',240),('r_style',180)]:
        if v:=safe(row[k],lim):d[k]=v
    if 'r_name' in d:
        n=distinctive(d['r_name'])
        if not n or (props.get('name') and words(props['name'])!=n):
            d.pop('r_name');counts['historical_name_omitted_generic_or_conflict']+=1
    if 'r_adress' in d and historical_address(d['r_adress']) is None:
        d.pop('r_adress');counts['historical_address_omitted_unparsed']+=1
    t=props.get('tags',{})
    if 'r_architect' in d and t.get('architect') and words(d['r_architect'])!=words(t['architect']):
        d.pop('r_architect');counts['historical_architect_conflict']+=1
    v=source_year_text(row['r_years_str'])
    y=year_num(row['r_year_int'])
    if v and v.isdigit() and (int(v)<1000 or int(v)>2023):v='';counts['historical_year_out_of_range']+=1
    if v:
        ov=t.get('start_date','')
        if re.fullmatch(r'\d{4}',ov) and re.fullmatch(r'\d{4}',v) and ov!=v:
            counts['historical_year_osm_conflict']+=1
        else:
            d['r_years_string']=v
            if y is not None:d['r_year_int']=y
            d['year_precision']='approximate_or_sentinel' if y==1917 or not re.fullmatch(r'\d{4}',v) else 'source_text'
    return d

schema=src.execute("select table_name,srs_id from gpkg_contents where table_name='all_cities_181123'").fetchone()
assert schema and schema['srs_id']==3857
fields=['r_adress','r_name','r_architect','r_style','r_years_str']
rows=src.execute("select fid,geom,city,r_adress,r_name,r_architect,r_style,r_years_str,r_year_int from all_cities_181123 where city in ('old moscow','new moscow') order by fid")
for row in rows:
    zone=row['city'];counts['source_rows']+=1;z=byzone[zone];z['source_rows']+=1
    for f in fields:
        if row[f] is not None and str(row[f]).strip():z['source_nonempty_'+f]+=1
    if row['r_year_int'] is not None:z['source_nonempty_r_year_int']+=1
    if row['r_year_int']==1917:z['source_year_int_1917']+=1
    if counts['source_rows']%25000==0:
        print('HOITH rows',counts['source_rows'],'accepted before dedup',counts['accepted_before_reverse_dedup'],flush=True)
    try:g=gpkg_geom(row['geom']) if row['geom'] else None
    except (ValueError,AssertionError,KeyError,TypeError,struct.error,GEOSException):g=None
    if g is None:counts['source_invalid_geometry']+=1;continue
    if not prepared.covers(g.representative_point()):counts['source_outside_mask']+=1;continue
    if g.area<=0:counts['source_invalid_geometry']+=1;continue
    overlap=[]
    for id,blob,pr in candidates(g):
        h=wkb.loads(blob)
        if not g.intersects(h):continue
        try:i=g.intersection(h).area
        except Exception:counts['intersection_failed']+=1;continue
        if i<=0 or h.area<=0:continue
        iou=i/(g.area+h.area-i)
        old_cover=i/g.area;new_cover=i/h.area
        if old_cover>=.05 or new_cover>=.4:
            overlap.append((iou,old_cover,new_cover,id,pr))
    selected,rejection=choose_overlap(overlap)
    if selected is None:
        counts[rejection]+=1;continue
    iou,old_cover,new_cover,id,pr=selected
    work.execute('INSERT INTO claims VALUES(?,?)',(id,row['fid']))
    props=json.loads(pr);haddr=historical_address(safe(row['r_adress'],400));oaddr=osm_address(props)
    hname=distinctive(safe(row['r_name'],240));oname=distinctive(props.get('name',''))
    if haddr and oaddr and haddr!=oaddr:counts['explicit_address_conflict']+=1;continue
    if haddr and oaddr and haddr==oaddr:
        key='exact_address_geometry'
    elif hname and oname and hname==oname and iou>=.85 and old_cover>=.85 and new_cover>=.85 and not (props.get('address') and row['r_adress'] and (haddr is None or oaddr is None)):
        key='exact_name_geometry'
    else:
        counts['no_confirming_identity']+=1
        if iou>=.90 and old_cover>=.90 and new_cover>=.90:counts['geometry_only_strong_candidates']+=1
        continue
    d=fact_fields(row,props,key)
    if not any(k in d for k in ('r_adress','r_name','r_architect','r_style','r_years_string')):
        counts['no_usable_facts']+=1;continue
    payload={'feature_id':id,'source_fid':row['fid'],'match':key,'iou':round(iou,6),**d}
    work.execute('INSERT INTO accepted VALUES(?,?,?,?)',(id,row['fid'],packed(payload),zone))
    counts['accepted_before_reverse_dedup']+=1
work.commit()
header={'version':1,'city':'msk','source':'how-old-is-this.house','source_url':'https://kontikimaps.ru/how-old/cities250/datasets/','dataset_snapshot':'2023-11-18','dataset_sha256':SOURCE_SHA,'license':'ODbL-1.0','license_url':'https://opendatacommons.org/licenses/odbl/1-0/','attribution':'© how-old-is-this.house, 2024','footprints_sha256':osm_meta['uncompressed_sha256'],'confidence':'source_reported','verified':False}
counts['reverse_ambiguous_source_claims']=work.execute('SELECT count(*) FROM accepted a WHERE (SELECT count(*) FROM claims c WHERE c.feature_id=a.feature_id)>1').fetchone()[0]
query='SELECT a.payload,a.zone FROM accepted a WHERE (SELECT count(*) FROM claims c WHERE c.feature_id=a.feature_id)=1 ORDER BY a.feature_id'
hashraw=hashlib.sha256();raw_size=0
with a.output.open('wb') as raw:
    with gzip.GzipFile(fileobj=raw,mode='wb',filename='',mtime=0,compresslevel=6) as out:
        def write(b):
            global raw_size
            raw_size+=len(b);hashraw.update(b);out.write(b)
        write(packed(header).encode()[:-1]+b',"records":[')
        for i,(payload,zone) in enumerate(work.execute(query)):
            if i:write(b',')
            write(payload.encode())
            d=json.loads(payload);counts['matched_features']+=1;z=byzone[zone];z['matched_features']+=1
            counts[d['match']]+=1
            for k in ('r_adress','r_name','r_architect','r_style','r_years_string','r_year_int'):
                if k in d:counts['matched_'+k]+=1;z['matched_'+k]+=1
            if d.get('year_precision')=='approximate_or_sentinel':counts['matched_approximate_or_sentinel_year']+=1
        write(b']}\n')
meta={**header,'counts':dict(counts),'zones':{k:dict(v) for k,v in byzone.items()},'criteria':'Unique mutual source/footprint claim, IoU >=0.65 and both cover >=0.75 plus exact numbered address; distinctive exact name requires IoU and both cover >=0.85 and no explicit conflicting/unparsed addresses. No nearest point/no geometry-only accepted. More than one strong overlapping candidate rejected. Historical facts are source-reported NOT verified current facts; 1917/nonliteral year marked approximate or sentinel, year_int for indexing only.','gzip_bytes':a.output.stat().st_size,'gzip_sha256':hashlib.file_digest(a.output.open('rb'),'sha256').hexdigest(),'uncompressed_bytes':raw_size,'uncompressed_sha256':hashraw.hexdigest(),'generated_at':dt.datetime.now(dt.timezone.utc).isoformat()}
a.output.with_name(a.output.name.removesuffix('.gz')+'.meta.json').write_text(json.dumps(meta,ensure_ascii=False,indent=2)+'\n')
print(json.dumps(meta,ensure_ascii=False,indent=2),flush=True)
src.close();osm.close();work.close()
