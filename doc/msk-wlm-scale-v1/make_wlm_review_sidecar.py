import contextlib,sys,hashlib,json,re
# Executes the exact frozen nonholdout matcher in-process; no network, no holdout match.
assert hashlib.sha256(open('scale_wlm.py','rb').read()).hexdigest()=='559de3dd50aeb9f5e2f3aa5aeeaf4400b35b1418a1020af499ad3775733de2f2'
with open('/dev/null','w') as sink,contextlib.redirect_stdout(sink):
 exec(compile(open('scale_wlm.py').read(),'scale_wlm.py','exec'),globals())
assert result['exact_building_review_candidates']==1625 and len(central)==9524
# Preserve baseline. Additional explicit scope gate for production review:
# part/fragment/facade, interior, apartment, gate/wall, room, structural element alone.
partial=re.compile(r'^\s*(?:фрагмент\w*|часть\b|части\b|фасад\w*|интерьер\w*|квартир\w*|комнат\w*|стен\w*|крыльц\w*|лестниц\w*|портик\w*|портал\w*|арка\b|двор\b|подвал\w*|погреб\w*|парадн\w*\s+вход\w*)',re.I)
def digest_str(*fields):return hashlib.sha256('\n'.join(fields).encode()).hexdigest()
records={};rejected=[]
for id,v in sorted(out.items()):
 source=accepted[id];name=source['fields']['name']
 if partial.search(name) or (id=='msk-osm-way-47705400' and source['fields']['knid']=='7741204000' and '(ценный фасад)' in name.lower()):
  rejected.append({'id':id,'name':name,'had_file':bool(v['file_title'])})
  continue
 if not v['file_title']:continue
 address=central[id][0]
 assert list(norm(address))==v['address_key']
 title=v['file_title'];heritage=v['heritage_id'];rev=v['source_revision'];url=v['source_revision_url']
 assert re.fullmatch(r'\d+',rev) and url=='https://ru.wikivoyage.org/wiki/Special:PermanentLink/'+rev
 cid=hashlib.sha256(('msk-wlm-review-v1/'+id+'/'+heritage+'/'+title).encode()).hexdigest()[:32]
 records[id]={'candidate_id':cid,'heritage_id':heritage,'point':v['point'],'address_key':v['address_key'],'address':address,'file_title':title,'source_revision_url':url,'source_revision':rev,'source_date':v['source_date'],'record_digest':digest_str(cid,id,heritage,address,title,url,rev),'scope':'building','display_allowed':False,'generation_allowed':False}
assert len({x['candidate_id'] for x in records.values()})==len(records)
assert len({x['file_title'] for x in records.values()})==len(records) and not set(records).intersection(hold)
sidecar={'version':1,'city':'msk','source':'Wikimedia Commons WLM','source_license':'CC BY-SA 4.0','source_license_url':'https://creativecommons.org/licenses/by-sa/4.0/','source_snapshot':'ruwikivoyage-20261201','source_dataset_sha256':'55e6a17c989acec42f4cb0f714232d675e7e011449e4a8649062f570d44c10e9','footprints_sha256':SPEC['footprints_sha256'],'frame_count':len(central),'pointer_count':len(records),'category_only_count':sum(not v['file_title'] for id,v in out.items() if not any(z['id']==id for z in rejected)),'records':records}
print(json.dumps(sidecar,ensure_ascii=False,separators=(',',':'),sort_keys=True))
print(json.dumps({'file_count':len(records),'category_only_count':sidecar['category_only_count'],'scope_rejected':rejected},ensure_ascii=False),file=sys.stderr)
