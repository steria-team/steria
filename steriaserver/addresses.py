"""Разбор адресов: приводит запрос и адрес из базы к одному виду."""
import re
from typing import FrozenSet, NamedTuple, Optional

STREET_TYPES = {
    'улица': 'улица', 'ул': 'улица',
    'проспект': 'проспект', 'просп': 'проспект', 'пр-т': 'проспект',
    'пр-кт': 'проспект', 'пр': 'проспект',
    'переулок': 'переулок', 'пер': 'переулок',
    'набережная': 'набережная', 'наб': 'набережная',
    'площадь': 'площадь', 'пл': 'площадь',
    'шоссе': 'шоссе', 'ш': 'шоссе',
    'бульвар': 'бульвар', 'бул': 'бульвар', 'б-р': 'бульвар',
    'линия': 'линия', 'лин': 'линия',
    'проезд': 'проезд', 'аллея': 'аллея', 'дорога': 'дорога',
}
HOUSE_WORDS = {
    'дом': 'house', 'д': 'house',
    'корпус': 'building', 'корп': 'building', 'к': 'building',
    'строение': 'section', 'стр': 'section', 'с': 'section',
    'литера': 'letter', 'литер': 'letter', 'лит': 'letter',
}
IGNORED = {'г', 'город', 'поселок', 'пос', 'п'}

NUMBER = r'\d+(?:[-/]\d+)*[а-я]?(?:/\d+)*'
_CITY = re.compile(r'(?:\bг\.?\s*)?\b(?:санкт-?\s?петербург|спб|россия)\b')
_ORDINAL = re.compile(r'\b(\d+)\s?-?(?:ая|ый|ой|ий|я|й)\b')
_HOUSE_NUMBER = re.compile(rf'^{NUMBER}$')


class Address(NamedTuple):
    street: FrozenSet[str]
    street_type: Optional[str]
    house: Optional[str]
    building: Optional[str]
    section: Optional[str]
    letter: Optional[str]


def _tokens(text: str):
    # В базе встречаются слитные адреса: «проспект Медиков10 к2».
    text = re.sub(r'(?<=[а-яё])(?=[А-ЯЁ][а-яё])', ' ', text)
    text = text.lower().replace('ё', 'е').replace('\\', '/')
    text = re.sub(r'\b\d{6}\b', ' ', text)
    text = re.sub(r'\bв\.\s?о\b\.?|\bвасильевского острова\b', ' во ', text)
    text = re.sub(r'\bп\.\s?с\b\.?|\bпетроградской стороны\b', ' пс ', text)
    text = _CITY.sub(' ', text)
    text = re.sub(r'(?<=\d)\s*([-/])\s*(?=\d)', r'\1', text)
    text = _ORDINAL.sub(r'\1# ', text)
    text = re.sub(
        r'(?<=\d)(?=(?:корпус|корп|к|строение|стр|с|литера|лит)\.?\s?\d)',
        ' ', text
    )
    text = re.sub(r'(?<=[а-я])(?=\d)', ' ', text)
    return re.findall(r'[а-яa-z0-9#/-]+', text)


def parse(text: str) -> Address:
    tokens = _tokens(text)
    parts = {'house': None, 'building': None, 'section': None, 'letter': None}
    street = set()
    street_type = None
    # Последнее слово улицы: число до него относится к названию,
    # например «10 линия 23» или «улица 8 Марта 5».
    last_word = max(
        (i for i, t in enumerate(tokens)
         if t[0].isalpha() and t not in HOUSE_WORDS
         and (i == 0 or HOUSE_WORDS.get(tokens[i - 1]) != 'letter')
         and not (len(t) == 1 and tokens[i - 1][0].isdigit())),
        default=-1
    )
    kind = None
    for i, token in enumerate(tokens):
        if kind == 'letter' or (kind and token[0].isdigit()):
            parts[kind] = token
            kind = None
        elif token in HOUSE_WORDS:
            kind = HOUSE_WORDS[token]
        elif token in STREET_TYPES:
            street_type = STREET_TYPES[token]
        elif token in IGNORED or not token.strip('-/#'):
            continue
        elif _HOUSE_NUMBER.match(token) and i > last_word:
            if parts['house'] is None:
                parts['house'] = token
        elif len(token) == 1 and token.isalpha() and parts['house']:
            # «28 А» то же, что «28А».
            parts['house'] += token
        else:
            street.add(token.rstrip('#'))
    return Address(frozenset(street), street_type, **parts)
