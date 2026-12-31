import json,re,unicodedata,hashlib
def clean(s):return unicodedata.normalize('NFKC',s).lower().replace('ё','е').replace('_',' ').replace('–','-').replace('—','-')
def number_pattern(house,kind,unit):
 h=re.escape(house).replace('/','\\s*/\\s*').replace(r'\-',r'\s*-\s*')
 # exact numeric tokens; optional type prefix, no adjacent composite number
 h=r'(?:дом\s*|д\.\s*)?'+h+r'(?![0-9а-яa-z/-])'
 if kind:
  k=r'(?:строение|стр\.?|с\.?|str\.?|bldg\.?)' if kind=='с' else r'(?:корпус|корп\.?|к\.?|korp\.?)'
  # compact '3с1' allowed: prior negative suffix does not allow type, so substitute lookahead for typed
  h=h.replace(r'(?![0-9а-яa-z/-])',r'(?![0-9/-])')
  h+=r'[\s,.-]*'+k+r'\s*'+re.escape(unit)+r'(?![0-9а-яa-z/-])'
 else:
  h+=r'(?![\s,.-]*(?:строение|стр\.?|с\.?|корпус|корп\.?|к\.?|str\.?|bldg\.?)\s*\d)'
 return h
def match(row):
 if not row['file_title']:return 'no_file'
 s=clean(row['file_title'][5:]);street,house,kind,unit=row['address_key']
 name,stype=street.rsplit(' ',1)
 patterns=[re.escape(street),re.escape(stype+' '+name)]
 sep=r'[\s,._-]+'
 h=number_pattern(house,kind,unit)
 for p in patterns:
  if re.search(r'(?<![а-яa-z])'+p+sep+h,s):return 'exact_streettype_house_corpus_ru'
 if re.search(r'(?<![а-яa-z])'+re.escape(name)+sep+h,s):return 'streetname_house_corpus_ru_type_missing'
 return 'no_exact_filename_ru'

with open("msk-wlm-photo-review-v1.json") as f:sidecar=json.load(f)
assert hashlib.sha256(open("msk-wlm-photo-review-v1.json","rb").read()).hexdigest()=="bd5b49ea79785f9ecee7f09e34f6a9b511abced8b47d9478aa1dcbba44e4e0f9"
from collections import Counter
counts=Counter()
for r in sidecar["records"].values():
 r["priority"]="exact_filename_address" if match(r)=="exact_streettype_house_corpus_ru" else "exact_wlm_address_point"
 counts[r["priority"]]+=1
assert len(sidecar["records"])==1214 and sum(counts.values())==1214
print(json.dumps(sidecar,ensure_ascii=False,separators=(",",":"),sort_keys=True))
import sys;print(dict(counts),file=sys.stderr)
