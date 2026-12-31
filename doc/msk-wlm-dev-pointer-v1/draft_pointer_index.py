import json, re, pathlib, hashlib
data=json.load(open('dev-match-strict.json'))
dev=json.load(open('dev30.json'))
assert [r['rank'] for r in dev]==list(range(1,31))
root={
 'schema':'steria-wlm-dev-photo-pointer-v1-draft',
 'purpose':'offline dev photo discovery pointers only; no photo display, generation, or inherited architectural facts',
 'source':{
 'url':'https://dumps.wikimedia.org/ruwikivoyage/20261201/ruwikivoyage-20261201-pages-articles.xml.bz2',
 'date':'2026-12-01','bytes':31159184,'sha1':'2621a0f8396db092a9f8f4b39a1ccc45fde42011','sha256':'55e6a17c989acec42f4cb0f714232d675e7e011449e4a8649062f570d44c10e9',
 'attribution':'Russian Wikivoyage contributors, source page revisions and Wikimedia WLM Russia monument lists. Normalized structured metadata, no copied narrative, changes: dev address/geometry matching, scope and trust gates.',
 'license':'CC-BY-SA-4.0','license_url':'https://creativecommons.org/licenses/by-sa/4.0/',
 'terms_url':'https://foundation.wikimedia.org/wiki/Legal:Wikimedia_Developer_App_Guidelines'
 },
 'frame':{'manifest_commit':'8a1db7b8d4976b90ff45a0a99725b589cd1cac1a','manifest_path':'doc/msk-garden-ring-cohort-100-v1.json','split':'development ranks 1–30 only','footprint_snapshot_sha256':'731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade','geometry_attribution':'© OpenStreetMap contributors, © how-old-is-this.house, 2024; ODbL-1.0; no redistributed polygons here'},
 'extractor_sha256':hashlib.sha256(open('extract_wlm_dev.py','rb').read()).hexdigest(),
 'known_conditions':{'source_pages':data['pages'],'monument_templates':data['rows'],'dev_total':30,'dev_addressed':24,'exact_address_matched':7,'exact_address_rows':9},
 'notes':['No live Commons requests after HTTP429; candidate is not photo verification.', 'All entries remain pending global distinct-physical-footprint validation unless full frozen-pack check supplied. Exact address+coordinate alone cannot authorize display or generation.', 'A missing match is not absence of an image. All dev addressless remain denominator.'],
 'buildings':[]}
manual={
 17:'existing file subject is monastery territory; do not display. Technical ID gallery may contain exact building image; no generic ensemble category acceptance.',
 19:'file previously reviewed; partial obstruction/fence and source scope ambiguity, no display.',
 20:'existing 2025 reviewed display-only photo is separate; older WLM file pointer is not a new coverage gain.',
 22:'existing independently reviewed 2018 display-only main-house pin; same-address fence and park excluded.',
 23:'new exact-title file candidate; another heritage entity on same outline, no automatic facts; pending license, visual and exact separate subject review.',
 24:'exact address but monument point 35.34m outside intended footprint; reject pointer assignment.',
 28:'point 0.62m outside intended footprint; exact official separate s3 identity, dated license metadata previously seen, visual blocked429; never automatic.'
}
nonbuilding=re.compile(r'\b(?:ограда|ворота|парк|ансамбль|сквер|фонтан|памятник|скульптура|мемориал|надгробие|бюст|территория|сад)\b',re.I)
for d in dev:
 entries=[]
 for r in data['matches'].get(str(d['rank']),[]):
  state='coordinate_outside' if not r['inside'] else 'exact_address_inside_review_required'
  if nonbuilding.search(r['name']):state='nonbuilding_scope'
  elif r['precise']!='yes':state='unverified_point_precision'
  elif not re.fullmatch(r'\d{10}',r['knid']):state='invalid_id'
  elif r['status']:state='noncurrent_or_unspecified_status_review_required'
  entries.append({k:r[k] for k in ('knid','knid-new','complex','wdid','row_address','point','precise','inside','boundary_m','image','page','revision','timestamp')}|{'scope_name':r['name'],'state':state,'technical_category':'Russian heritage ID '+r['knid'],'file_pointer':r['image'] or None,'source_revision_url':'https://ru.wikivoyage.org/wiki/Special:PermanentLink/'+r['revision'],'named_category_not_exact':r['commonscat'] or None,'rights_verified_for_display':False,'actual_exterior_verified':False,'display_allowed':False,'generation_allowed':False})
 eligible=[e for e in entries if e['state']=='exact_address_inside_review_required']
 if len(eligible)>1:
  for e in eligible:e['state']='ambiguous_multiple_exact_inside'
 root['buildings'].append({'rank':d['rank'],'id':d['id'],'address':d['address'],'status':'pointer_review' if len(eligible)==1 else ('manual_review_or_rejected' if entries else ('no_exact_address_match' if d['address'] else 'no_stable_address')),'notes':manual.get(d['rank'],'none'),'entries':entries})
root['known_conditions']['unique_building_rows_inside_intended_dev_polygon']=sum(b['status']=='pointer_review' for b in root['buildings'])
root['known_conditions']['new_verified_photos']=0
assert root['known_conditions']['unique_building_rows_inside_intended_dev_polygon']==5
assert all(not e['display_allowed'] and not e['generation_allowed'] for b in root['buildings'] for e in b['entries'])
print(json.dumps(root,ensure_ascii=False,sort_keys=True,indent=2))
