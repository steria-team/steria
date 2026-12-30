"""Поиск здания по адресу в локальной базе."""
from collections import defaultdict, namedtuple
import csv
from functools import lru_cache
import gzip
import io
import os
from typing import Dict, List, Optional, Set, Tuple

from steriaserver.addresses import Address, parse

DATASET = os.path.join(os.path.dirname(__file__), 'dataset',
                       'spb_houses.csv.gz')
COLUMNS = ('r_adress', 'r_name', 'r_architect', 'r_style', 'r_years_string',
           'lat', 'lon')

House = namedtuple('House', COLUMNS)
Row = Tuple[Address, House]


class HouseNotFound(Exception):
    """Здание не найдено, или адресу соответствуют разные улицы."""


class HouseIndex:

    def __init__(self, path: str = DATASET):
        self.rows: List[Row] = []
        self.by_word: Dict[str, Set[int]] = defaultdict(set)
        with gzip.open(path, 'rb') as raw:
            text = io.TextIOWrapper(raw, encoding='utf-8', newline='')
            reader = csv.reader(text)
            if tuple(next(reader)) != COLUMNS:
                raise ValueError(f'Unexpected columns in {path}')
            for values in reader:
                # Кортежи занимают заметно меньше памяти, чем словари.
                row = House(*values)
                address = parse(row.r_adress)
                if not address.house or not address.street:
                    continue
                for word in address.street:
                    self.by_word[word].add(len(self.rows))
                self.rows.append((address, row))

    def find(self, text: str) -> Dict[str, str]:
        query = parse(text)
        if not query.street or not query.house:
            raise HouseNotFound(text)

        found = self._match(query)
        if not found and query.house[-1].isalpha() and not query.letter:
            # «28А» часто означает «дом 28, литера А».
            found = self._match(query._replace(house=query.house[:-1],
                                               letter=query.house[-1]))
        if not found:
            raise HouseNotFound(text)

        # Сначала улица, название которой совпало точнее всего.
        extra = min(len(a.street) for a, _ in found)
        found = [f for f in found if len(f[0].street) == extra]
        if len({(a.street, a.street_type) for a, _ in found}) > 1:
            raise HouseNotFound(text)
        return min(found, key=self._rank)[1]._asdict()

    def _match(self, query: Address) -> List[Row]:
        ids = set.intersection(
            *(self.by_word.get(word, set()) for word in query.street)
        )
        rows = [self.rows[i] for i in ids]
        rows = [
            (a, row) for a, row in rows
            if (not query.street_type or a.street_type == query.street_type)
            and all(not wanted or wanted == actual
                    for wanted, actual in zip(query[3:], a[3:]))
        ]
        exact = [r for r in rows if r[0].house == query.house]
        # «дом 28/21» находится и по первому номеру.
        return exact or [r for r in rows
                         if r[0].house.split('/')[0] == query.house]

    @staticmethod
    def _rank(found: Row):
        address, row = found
        return (
            address.building or '', address.section or '',
            not row.r_architect, not row.r_name,
            address.letter or '', row.r_adress
        )


@lru_cache(maxsize=1)
def get_index() -> HouseIndex:
    return HouseIndex()


class HouseData:

    def __init__(self,
                 r_adress: str, r_name: str,
                 r_architect: Optional[str], r_style: Optional[str],
                 r_years_string: Optional[str], **kwargs):
        self.r_adress = r_adress
        self.r_name = r_name
        self.r_architect = r_architect or None
        self.r_style = r_style or None
        self.r_years_string = r_years_string or None

    @staticmethod
    def from_address(address: str) -> 'HouseData':
        return HouseData(**get_index().find(address))

    def get_dict(self) -> Dict[str, str]:
        return dict(self.__dict__)
