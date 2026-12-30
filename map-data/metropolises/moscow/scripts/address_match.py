"""Exact conservative address/name normalization for Moscow crosswalk."""
import re

def safe(s,limit=300):
    v=' '.join((s or '').split()) if isinstance(s,str) else ''
    if not v or v.casefold() in ('-','–','—','?','неизвестно','нет данных','не установлен','не указан','null','unknown','nan'):return ''
    if len(v)>limit or re.search(r'[@<>\x00-\x1f\x7f\u200b-\u200f\u202a-\u202e\u2060-\u206f]|https?://',v):return ''
    return v
def words(s):
    return ' '.join(re.findall(r'[\w]+',s.casefold().replace('ё','е'),flags=re.UNICODE))
def street_key(s):
    s=s.casefold().replace('ё','е').replace('–','-').replace('—','-')
    s=re.sub(r'\bпр\s*[-.]\s*т\b','проспект',s)
    s=re.sub(r'\bпросп\.(?=\s|$)','проспект',s)
    s=re.sub(r'\bул\.(?=\s|$)','улица',s)
    s=re.sub(r'\bпер\.(?=\s|$)','переулок',s)
    s=re.sub(r'\bнаб\.(?=\s|$)','набережная',s)
    s=re.sub(r'\bбул\.(?=\s|$)','бульвар',s)
    s=re.sub(r'\bпл\.(?=\s|$)','площадь',s)
    s=re.sub(r'\bш\.(?=\s|$)','шоссе',s)
    s=words(s)
    s=re.sub(r'\b(\d+)\s+(й|я|ой|ый|ая|ий)\b',r'\1\2',s)
    parts=s.split()
    kinds={'улица','переулок','проспект','набережная','бульвар','площадь','проезд','шоссе','тупик','аллея','линия','просека','квартал','микрорайон','деревня','село','поселок','поселение','вал'}
    # Accept type at either edge, but preserve all name words and ordinals.
    if len(parts)>1 and parts[0] in kinds:return ' '.join(parts[1:]+parts[:1])
    return s
def house_key(s):
    v=s.casefold().replace('ё','е').replace('–','-').replace('—','-')
    v=re.sub(r'^\s*(дом|д\.)\s*','',v)
    v=re.sub(r'\b(корпус|корп\.?|к\.)\s*','к',v)
    v=re.sub(r'\b(строение|строен\.?|стр\.?)\s*','с',v)
    v=re.sub(r'\b(сооружение|соор\.?)\s*','соор',v)
    v=re.sub(r'\b(литера|лит\.)\s*','лит',v)
    v=re.sub(r'\b(владение|вл\.)\s*','вл',v)
    v=re.sub(r'[,\s]+','',v)
    # Latin letters often occur where visually identical Cyrillic suffixes match.
    v=v.translate(str.maketrans({'a':'а','b':'в','c':'с','e':'е','h':'н','k':'к','m':'м','o':'о','p':'р','t':'т','x':'х','y':'у'}))
    if re.fullmatch(r'(?:вл)?\d+[а-я]?(?:[-/]\d+[а-я]?)*(?:(?:к|с|соор|лит)\d+[а-я]?|лит[а-я])+',v):
        return v
    if re.fullmatch(r'(?:вл)?\d+[а-я]?(?:[-/]\d+[а-я]?)*',v):return v
    return ''
def historical_address(s):
    parts=[x.strip() for x in s.split(',') if x.strip()]
    # Only explicitly numbered, street/place-level source addresses; never
    # infer a house from the first integer in street or district names.
    idx=next((i for i,x in enumerate(parts) if re.match(r'^(?:дом\s+|д\.\s*|владение\s+|вл\.\s*)\d',x,re.I)),None)
    if idx is None:
        # Some WikiMapia-derived rows have a plain terminal number.
        if len(parts)>=2 and house_key(parts[-1]):idx=len(parts)-1
        else:return None
    if idx<1:return None
    tail=parts[idx:]
    if any(re.search(r'\b(?:квартира|кв\.|офис|помещение|комната)\b',x,re.I) for x in tail):return None
    n=house_key(' '.join(tail));skey=street_key(parts[idx-1])
    if not n or not skey or skey.isdigit():return None
    return skey,n
def osm_address(props):
    t=props.get('tags',{})
    s=t.get('addr:street') or t.get('addr:place','')
    n=t.get('addr:housenumber','')
    a,b=street_key(s),house_key(n)
    return (a,b) if a and b else None
GENERIC={'здание','жилой дом','многоквартирный дом','многоквартирный жилой дом','административно офисное здание','административное здание','офисное здание','офис','гараж','сарай','хозпостройка','хозяйственная постройка','трансформаторная подстанция','дом','школа','магазин','нежилое здание','особняк','доходный дом','производственное здание','торговый центр','гостинично жилой комплекс','жилой комплекс'}
def distinctive(s):
    v=words(s)
    return v if len(v)>=8 and v not in GENERIC and not re.fullmatch(r'(?:дом|здание|корпус|строение|гараж|школа)\s*(?:номер|\d+)?',v) else ''
