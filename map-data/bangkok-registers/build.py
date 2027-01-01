#!/usr/bin/env python3
"""Build reviewed factual overlay, never bulk-copy source prose.
Pass pinned BKKx register, pack directory, current public OSM metadata and
reviewed DOL records. Re-run after source change only with identity review."""
import argparse, datetime, gzip, hashlib, json, pathlib, struct
parser=argparse.ArgumentParser()
parser.add_argument("--inputs",type=pathlib.Path,required=True)
ROOT=parser.parse_args().inputs.resolve()
def digest(b):return hashlib.sha256(b).hexdigest()
raw=(ROOT/'heritage-register.json').read_bytes()
assert digest(raw)=='25fff1e3138a1f14b0dd763ccefc19cf0620e1763573f61db79d73fc712c66c1'
sites={r['id']:r for r in json.loads(raw)['sites']}
p=ROOT/'pack/bangkok.pack'; manifest=json.loads((p/'manifest.json').read_bytes())
assert manifest['snapshot']=='2026-12-26T00:00:00Z' and manifest['footprints_sha256']=='edf8ffe0c066b7ea45f4f01a5afe669d3a82ee74ee88af74d0fa85f2b04ab4f1'
raw=(p/'entries.bin').read_bytes(); sh=[(p/f'data-{i:03}.bin').read_bytes() for i in range(manifest['shards'])]
fs={}
for a in range(0,len(raw),168):
    id=raw[a:a+120].rstrip(b'\x00').decode()
    shard,off,l=struct.unpack('>IQI',raw[a+120:a+136]); f=json.loads(gzip.decompress(sh[shard][off:off+l])); assert f['id']==id;fs[id]=f
osm={f'bangkok-osm-{x["type"]}-{x["id"]}':x for fn in ['osm-way-full.json','osm-relation-full.json','osm-ways.json'] for x in json.load(open(ROOT/fn))['elements']}
# FAD names, statuses and optional atomized construction/use/style (explicit
# physical-building source statement ONLY). "period" means a source-qualified
# epoch, not a precise construction year. Other years in narrative are
# ignored. Read the source row for semantic context before any addition.
# Exact names/IDs and point/name checks are not independent legal verification;
# all displayed observations remain source_reported. Possible matches only
# carry the contextual register status, not unsupported physical attributes.
review=[
 ('fad-138','way-1204519132','probable_id','Wichai Prasit Fort',{}),
 ('fad-5594','way-1004865076','osm_id','Baan Mor Waan',{'style':['Колониальный стиль','source_text'],'original_purpose':['Жилой дом и помещение традиционной аптеки','source_text']}),
 ('fad-65','way-107936513','osm_id','Phra Sumen Fort',{'years':['1783 (строительство городских укреплений)','source_qualified_period'],'original_purpose':['Оборонительное укрепление','source_text']}),
 ('fad-72','relation-16017576','osm_id','Saranrom Palace',{'years':['С 1866 года, завершён после 1868','source_qualified_period'],'architect':['Egon Muller','source_text'],'original_purpose':['Дворец','source_text']}),
 ('fad-42','way-1372588615','probable_id','Ban Mo Palace',{}),
 ('fad-5565','way-1193087460','point_name','Ban Phan Fa',{'years':['Предположительно, эпоха Рамы V (1868–1910)','source_qualified_period'],'original_purpose':['Жилой дом','source_text']}),
 ('fad-12','way-127290889','probable_id','Bangkok City Pillar Shrine',{}),
 ('fad-8889','way-320082376','osm_id','Luang Kocha Itsahak Mosque',{'years':['Эпоха Рамы V (1868–1910)','source_qualified_period'],'style':['Западная архитектура с исламскими элементами','source_text'],'original_purpose':['Мечеть','source_text']}),
 ('fad-150','way-1156218683','osm_id','Patchamit Fort',{'original_purpose':['Оборонительное укрепление','source_text']}),
 ('fad-8868','way-1196018775','probable_point','Мечеть Сайфи (Белый дом)',{}),
 ('fad-10064','way-1197038155','probable_point','Дом Прайя Ануман Раджадхона',{}),
 ('fad-15006','way-231405186','point_name','East Asiatic Company Building',{}),
 ('fad-5487','way-32005418','point_name','Assumption Cathedral',{}),
 ('fad-8880','way-39879811','probable_point','Christ Church',{}),
 ('fad-63','way-207322366','osm_id','Bang Khun Prom Palace',{}),
 ('fad-27','way-208058784','osm_id','Devavesm Palace',{}),
 ('fad-5649','way-305102093','osm_id','Siam Commercial Bank, Talat Noi',{}),
 ('fad-5650','way-245676490','probable_point','Holy Rosary Church',{}),
]
records=[]
def feature(id, kind, source_id, url, match, claims, data_name):
    id='bangkok-osm-'+id; f=fs[id]; p=f['properties']; o=osm[id]; assert o['timestamp']<=manifest['snapshot'];assert o['tags'].get('building')
    g=json.dumps(f['geometry'],separators=(',',':'),ensure_ascii=False).encode()
    return dict(feature_id=id,geometry_sha256=digest(g),map_name=p.get('name',''),map_address=p.get('address',''),source_id=source_id,source_url=url,source_kind=kind,match=match,osm_version=o['version'],osm_name=o['tags'].get('name',''),data_name=data_name,claims=[dict(field=k,value=v[0],precision=v[1]) for k,v in sorted(claims.items())])
for sid,id,method,name,extra in review:
    s=sites[sid]
    assert s['precision']=='building'
    if s['registered']:
        date=datetime.datetime.strptime(s['gazette']['date'],'%d/%m/%Y').strftime('%d.%m.%Y')
        status=f'{name}: в реестре, публикация {date}'
    else:
        status=f'{name}: запись ожидает регистрации'
    if method.startswith('probable'):
        status='Возможная связь — '+status
    claims={'heritage_status':[status,'heritage_register_notice'],**extra}
    assert not method.startswith('probable') or len(claims)==1
    records.append(feature(id,'fad',sid,'https://data.go.th/en/dataset/gis-finearts',method,claims,s['name']))
# Atomic public facts individually retrieved from DOL public project records.
# Three one-building registrations confirmed by DOL listing and exact OSM
# physical apartment names / districts; no owner, applicants, prices or unit
# data retained. No asserted reusable dataset licence.
for id,num,name,reg in [
 ('way-79627137','824545894354522112','Ivy Sathorn','25.12.2009, № 13/2552'),
 ('way-338298845','824545878999175168','Supakarn Condominium','18.06.1987, № 1/2530'),
 ('way-1020471361','824545898964062208','Supalai Elite Surawong','№ 1/2562 (2019, точная дата не указана)'),
]:
 records.append(feature(id,'dol',num,f'https://www.dol.go.th/building/{num}/','condo_name',{'condominium_registered':[f'{name}: {reg}','condominium_registration_notice']},name))
assert len({r['feature_id'] for r in records})==len(records)
data=dict(version=1,checked_at='2027-01-01',fad_snapshot='2026-08-10',fad_sha256='25fff1e3138a1f14b0dd763ccefc19cf0620e1763573f61db79d73fc712c66c1',map_snapshot=manifest['snapshot'],footprints_sha256=manifest['footprints_sha256'],records=sorted(records,key=lambda r:r['feature_id']))
print(json.dumps(data,ensure_ascii=False,indent=2))
