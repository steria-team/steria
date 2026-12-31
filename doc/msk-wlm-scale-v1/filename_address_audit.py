import json,re,unicodedata
j=json.load(open('wlm-scale-candidates-draft.json'))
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
from collections import Counter
c=Counter(match(v) for v in j['records'].values());print(dict(c))
