#!/usr/bin/env python3
"""Offline review candidates only. Never imports facts or contacts a provider.

Run in the directory containing pinned scale_wlm.py, its nonholdout candidate
output, and the pinned WLM XML dump. Exact source role designation is not
evidence of as-built purpose or current use. The immutable 70 holdout IDs
are excluded by the input crosswalk, never queried separately.
"""
import argparse
import bz2
import collections
import hashlib
import json
from pathlib import Path
import re
import unicodedata
import xml.etree.ElementTree as E

MATCHER_SHA = "559de3dd50aeb9f5e2f3aa5aeeaf4400b35b1418a1020af499ad3775733de2f2"
CROSSWALK_SHA = "788cd257b6c781e4469d4806daf4fb6ee84a4db9a83fce943d8b10141ef15048"
DUMP_SHA = "55e6a17c989acec42f4cb0f714232d675e7e011449e4a8649062f570d44c10e9"
INDEX_SHA = "c4e38e1b37caf4ad28f2911fe85a9968d5801f0d48db018a3875fca041f3e2fb"
KNOWN_ORIGINAL = {
    "msk-osm-way-28226980", "msk-osm-way-31251336", "msk-osm-way-474477687",
}  # current immutable free overlay; not dynamic paid jobs
NARROW = [
    ('Доходный дом',r'доходный\s+дом'),('Особняк',r'особняк'),
    ('Гимназия',r'(?:здание\s+)?(?:мужская\s+|женская\s+)?гимназия'),
    ('Училище',r'(?:здание\s+)?(?:реальное\s+|коммерческое\s+|городское\s+|ремесленное\s+)?училище'),
    ('Больница',r'(?:здание\s+)?больница'),('Церковь',r'церковь'),('Храм',r'храм'),
    ('Синагога',r'синагога'),('Мечеть',r'мечеть'),('Театр',r'здание\s+театра'),
    ('Типография',r'(?:здание\s+)?типография'),('Гостиница',r'(?:здание\s+)?гостиница'),
    ('Торговый дом',r'торговый\s+дом'),('Лавка',r'лавка'),('Банк',r'здание\s+банка'),
    ('Почтамт',r'здание\s+почтамта'),('Школа',r'здание\s+школы'),
]
EXPANDED = [
    ('Жилой дом',r'жилой\s+дом'),('Дом-коммуна',r'дом[‐‑–— -]коммуна'),
    ('Богадельня',r'(?:здание\s+)?богадельня'),('Приют',r'здание\s+приюта'),
    ('Пожарное депо',r'пожарное\s+депо'),('Вокзал',r'здание\s+вокзала'),
    ('Магазин',r'здание\s+магазина'),('Фабрика',r'здание\s+фабрики'),('Завод',r'здание\s+завода'),
    ('Больница',r'здание\s+больницы'),('Институт',r'здание\s+института'),
    ('Кинотеатр',r'(?:здание\s+)?кинотеатр'),('Гимназия',r'здание\s+гимназии'),
    ('Училище',r'здание\s+училища'),('Театр',r'театр'),('Клуб',r'здание\s+клуба'),
    ('Аптека',r'здание\s+аптеки'),('Водонапорная башня',r'водонапорная\s+башня'),
]
BAD = re.compile(
    r'\b(?:комплекс|ансамбль|усадьба|усадьбы|флигель|корпус|строения|жилые\s+дома|доходные\s+дома|часть|части|ворота|ограда|территория|главный\s+дом|служебные\s+постройки|торговые\s+ряды|фасад|фасады|фрагмент|остатки|утраченный|снесенный|мемориал|памятник)\b',
    re.I,
)

def role(name, complex_id):
    if complex_id:
        return None, 'complex'
    name = unicodedata.normalize('NFKC', name or '').strip()
    if not name or len(name) > 250 or re.search(r'[\[\]{}<>|\n\r;]', name):
        return None, 'markup_or_invalid'
    text = name.casefold().replace('ё', 'е').strip(' «„"')
    if BAD.search(text):
        return None, 'scope_fragment_or_multi'
    text = re.sub(r'^(?:бывш(?:ий|ая|ее)\s+|историческ(?:ий|ая|ое)\s+)', '', text)
    for tier, rules in [('narrow', NARROW), ('expanded', EXPANDED)]:
        for label, pattern in rules:
            if re.match(r'^' + pattern + r'(?=\b|$)', text, re.I):
                return (label, tier), None
    return None, 'no_explicit_role'

def test_role():
    assert role('Доходный дом купца И.', '')[0] == ('Доходный дом','narrow')
    assert role('Особняк (ценный фасад)', '')[0] is None
    assert role('Главный дом городской усадьбы', '')[0] is None
    assert role('Гимназия', 'c123')[0] is None
    assert role('Жилой дом', '')[0] == ('Жилой дом','expanded')
    assert role('Дом в котором жил художник', '')[0] is None
    assert role('Здание банка', '')[0] == ('Банк','narrow')
    assert role('Доходные дома', '')[0] is None
    assert role('Церковь, часть', '')[0] is None
    assert role('Бывшая гимназия', '')[0] == ('Гимназия','narrow')
    assert role('Дом-коммуна', '')[0] == ('Дом-коммуна','expanded')

def sha(b):
    return hashlib.sha256(b).hexdigest()

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--workdir', type=Path, required=True)
    parser.add_argument('--out', type=Path, help='Optional attributed review-only JSON, not a deployable overlay')
    args = parser.parse_args()
    test_role()
    source = (args.workdir / 'scale_wlm.py').read_text()
    assert sha(source.encode()) == MATCHER_SHA
    ns = {}
    # Reuse only parsing/normalization helpers of this checksum-pinned matcher;
    # the geometry crosswalk is its independently pinned output.
    exec(compile(source[:source.index('SPEC=json.load')], 'scale_wlm.py', 'exec'), ns)
    b = (args.workdir / 'wlm-scale-candidates-draft.json').read_bytes()
    assert sha(b) == CROSSWALK_SHA
    crosswalk = json.loads(b)
    accepted = crosswalk['records']
    assert crosswalk['excluded_holdout'] == 70 and crosswalk['nonholdout_population'] == 9524
    lookup = {(v['source_revision'], v['heritage_id']): (id, v) for id, v in accepted.items()}
    assert len(lookup) == len(accepted) == 1625
    dump = args.workdir / 'ruwikivoyage-20261201-pages-articles.xml.bz2'
    assert ns['digest'](dump) == DUMP_SHA
    rows, duplicate = {}, set()
    for _, el in E.iterparse(bz2.open(dump), events=('end',)):
        if not el.tag.endswith('}page'):
            continue
        title = ns['node_text'](el, 'title')
        if title.startswith('Культурное наследие России/Москва/') and '/Центральный округ/' in title:
            rev = next((x for x in el if x.tag.endswith('}revision')), None)
            rid = ns['node_text'](rev, 'id')
            for f in ns['mon_templates'](ns['node_text'](rev, 'text')):
                key = (rid, f.get('knid', ''))
                if key not in lookup:
                    continue
                id, v = lookup[key]
                assert tuple(v['address_key']) == ns['norm'](f['address'])
                assert v['point'] == [float(f['long']), float(f['lat'])]
                if id in rows:
                    duplicate.add(id)
                rows[id] = f
        el.clear()
    assert len(rows) == 1625 and not duplicate
    cands = {}
    rejects, counts = collections.Counter(), collections.Counter()
    known_hit = 0
    for id, f in rows.items():
        val, why = role(f.get('name'), f.get('complex'))
        if why:
            rejects[why] += 1
            continue
        if id in KNOWN_ORIGINAL:
            known_hit += 1
            continue
        label, tier = val
        counts[(tier, label)] += 1
        v = accepted[id]
        cands[id] = {
            'id': id, 'role': label, 'tier': tier, 'name': f['name'], 'address': f['address'],
            'rev': v['source_revision'], 'heritage_id': v['heritage_id'], 'point': v['point'],
            'wdid': v['wdid'],
        }
    index_sha = sha(json.dumps(cands, sort_keys=True, ensure_ascii=False, separators=(',', ':')).encode())
    assert index_sha == INDEX_SHA
    audit = sorted(cands, key=lambda id: hashlib.sha256(('steria-wlm-role-audit-v2|' + id).encode()).digest())[:30]
    result = {
        'schema': 'steria-wlm-historical-role-review-v1',
        'license': 'CC BY-SA 4.0 (Russian Wikivoyage contributors); map matching ODbL 1.0, OSM contributors and How Old Is This House',
        'license_url': 'https://creativecommons.org/licenses/by-sa/4.0/',
        'source_revision_url_template': 'https://ru.wikivoyage.org/wiki/Special:PermanentLink/{rev}',
        'dump_url': 'https://dumps.wikimedia.org/ruwikivoyage/20261201/ruwikivoyage-20261201-pages-articles.xml.bz2',
        'dump_sha256': DUMP_SHA, 'crosswalk_sha256': CROSSWALK_SHA, 'matcher_sha256': MATCHER_SHA,
        'index_sha256': index_sha,
        'scope': 'historic designation only; NO as-built or current purpose claim; candidates only, not verified',
        'status': 'source_reported_review_candidate',
        'frame': 9594, 'holdout_excluded': 70, 'nonholdout': 9524, 'exact_source_rows': 1625,
        'candidate_count': len(cands), 'rejected': dict(rejects),
        'counts': [[*k, v] for k, v in counts.items()], 'known_already_original': known_hit,
        'audit_ids': audit,
    }
    print(json.dumps(result, ensure_ascii=False, sort_keys=True, indent=2))
    if args.out:
        # Candidate review metadata retains source attribution/license. It must
        # not be merged into existing facts without independent identity/scope
        # review and a separately approved import. Source-derived labels remain
        # distinct from initial-use or present-use claims.
        args.out.write_text(json.dumps({**result, 'records': cands}, ensure_ascii=False, sort_keys=True, indent=2)+'\n')

if __name__ == '__main__':
    main()
