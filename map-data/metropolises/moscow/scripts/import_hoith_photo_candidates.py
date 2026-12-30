#!/usr/bin/env python3
"""Offline, candidate-only import. No network, no photo or license verification."""
import argparse
import collections
import gzip
import hashlib
import json
import pathlib
import re
import sqlite3
import unicodedata
import urllib.parse

GPKG_SHA = '460eb74f35bb9be43ad095ca61738fd3402fad976949639e94563839e91f0fc8'
CROSSWALK_SHA = '4145c0d2d9f0826af7b9ef227021b09734252e313a3032027f52207feee0c7c7'
FOOTPRINTS_SHA = '731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade'
SAMPLE_SHA = '874475e6dd29bc816226d3cabb1a85fbe94c7714255bcda9f955f37cb7d44c84'
SOURCE_URL = 'https://kontikimaps.ru/how-old/cities250/datasets/'
HOSTS = {'commons.wikimedia.org', 'upload.wikimedia.org'}
ID = re.compile(r'msk-osm-(?:way|relation)-[1-9][0-9]*\Z')
PHOTO_EXTENSION = re.compile(r'\.(?:jpe?g|png|tiff?|webp)\Z', re.I)
HEX = re.compile(r'[0-9a-f]{2}\Z')


def sha256(path):
    with open(path, 'rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def decode_title(part):
    if re.search(r'%(?![0-9A-Fa-f]{2})', part):
        raise ValueError('invalid_percent_encoding')
    try:
        title = urllib.parse.unquote(part, encoding='utf-8', errors='strict')
    except UnicodeDecodeError:
        raise ValueError('invalid_utf8')
    if not title or len(title.encode('utf-8')) > 240 or any(x in title for x in ('/', '\\', '%', ';', '|', '#', '?', ':', '[', ']', '{', '}', '<', '>')):
        raise ValueError('unsafe_or_multiple_title')
    if any(unicodedata.category(ch) in ('Cc', 'Cf', 'Cs', 'Zl', 'Zp') for ch in title):
        raise ValueError('unsafe_title_characters')
    if not PHOTO_EXTENSION.search(title):
        raise ValueError('non_photo_extension')
    return title


def canonical_title(raw):
    """Accept only a single direct Commons photo file or validated upload path."""
    if not isinstance(raw, str) or not raw or len(raw) > 4096 or raw != raw.strip():
        raise ValueError('invalid_raw_url')
    if any(ch.isspace() or unicodedata.category(ch) in ('Cc', 'Cf', 'Cs') for ch in raw):
        raise ValueError('unsafe_raw_url')
    try:
        u = urllib.parse.urlsplit(raw)
    except ValueError:
        raise ValueError('invalid_url')
    if u.scheme not in ('http', 'https') or u.netloc not in HOSTS or u.query or u.fragment:
        raise ValueError('invalid_commons_url')
    if u.netloc == 'commons.wikimedia.org':
        # Only canonical special filepath or file page, not categories or arbitrary redirects.
        if u.path.startswith('/wiki/Special:FilePath/'):
            part = u.path.removeprefix('/wiki/Special:FilePath/')
        elif u.path.startswith('/wiki/File:'):
            part = u.path.removeprefix('/wiki/File:')
        else:
            raise ValueError('unsupported_commons_path')
        title = decode_title(part)
        kind = 'commons_filepath' if '/Special:FilePath/' in u.path else 'commons_file_page'
    else:
        parts = u.path.split('/')
        if parts[:3] != ['', 'wikipedia', 'commons']:
            raise ValueError('unsupported_upload_path')
        thumb = len(parts) == 8 and parts[3] == 'thumb'
        if thumb:
            _, _, _, _, d1, d2, part, suffix = parts
        elif len(parts) == 6:
            _, _, _, d1, d2, part = parts
        else:
            raise ValueError('unsupported_upload_path')
        title = decode_title(part)
        # Hash prefix uses the exact MediaWiki storage filename (spaces become
        # underscores). Validate before alias normalization. A hash prefix
        # does not prove file availability, rights, or building identity.
        storage = title.replace(' ', '_')
        md5 = hashlib.md5(storage.encode('utf-8'), usedforsecurity=False).hexdigest()
        if not HEX.fullmatch(d2) or d1 != d2[0] or d2 != md5[:2]:
            raise ValueError('upload_hash_path_mismatch')
        if thumb:
            try:
                size, sep, basename = urllib.parse.unquote(suffix, encoding='utf-8', errors='strict').partition('px-')
            except UnicodeDecodeError:
                raise ValueError('invalid_thumbnail_suffix')
            if not sep or not size.isascii() or not size.isdecimal() or not 1 <= int(size) <= 10000 or basename not in (storage, 'thumbnail.jpg'):
                raise ValueError('invalid_thumbnail_suffix')
        kind = 'commons_upload_thumbnail' if thumb else 'commons_upload_original'
    title = unicodedata.normalize('NFC', title.replace('_', ' '))
    title = ' '.join(title.split())
    if not title or not PHOTO_EXTENSION.search(title):
        raise ValueError('invalid_normalized_title')
    # Commons first-letter canonicalization is safe only for one-character
    # uppercase mapping; no whole-title casefold that can merge distinct files.
    first = title[0].upper()
    if len(first) == 1:
        title = first + title[1:]
    return 'File:' + title, kind


def file_page(title):
    assert title.startswith('File:')
    return 'https://commons.wikimedia.org/wiki/' + urllib.parse.quote(title.replace(' ', '_'), safe=':')


def write_json(path, obj):
    with open(path, 'x', encoding='utf-8', newline='\n') as f:
        json.dump(obj, f, ensure_ascii=False, sort_keys=True, indent=2, allow_nan=False)
        f.write('\n')


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--gpkg', type=pathlib.Path, required=True)
    ap.add_argument('--crosswalk', type=pathlib.Path, required=True)
    ap.add_argument('--sample', type=pathlib.Path, required=True)
    ap.add_argument('--output', type=pathlib.Path, required=True)
    ap.add_argument('--audit', type=pathlib.Path, required=True)
    a = ap.parse_args()
    # Hash-bound inputs; the large original source is not copied.
    for path, expected in ((a.gpkg, GPKG_SHA), (a.crosswalk, CROSSWALK_SHA), (a.sample, SAMPLE_SHA)):
        if sha256(path) != expected:
            raise ValueError(f'frozen source digest mismatch: {path.name}')
    with gzip.open(a.crosswalk, 'rt', encoding='utf-8') as f:
        crosswalk = json.load(f)
    if (crosswalk['dataset_sha256'], crosswalk['footprints_sha256'], crosswalk['dataset_snapshot'], crosswalk['city'], crosswalk['source_url']) != (GPKG_SHA, FOOTPRINTS_SHA, '2023-11-18', 'msk', SOURCE_URL):
        raise ValueError('wrong source metadata')
    rows = crosswalk['records']
    if len(rows) != 41248 or len({r['feature_id'] for r in rows}) != len(rows) or len({r['source_fid'] for r in rows}) != len(rows):
        raise ValueError('crosswalk uniqueness mismatch')
    db = sqlite3.connect(a.gpkg.resolve().as_uri() + '?mode=ro&immutable=1', uri=True)
    db.execute('PRAGMA query_only=ON')
    counts = collections.Counter({'populated_copyright_fields': 0})
    rejects = collections.Counter()
    invalid_details = []
    duplicates = collections.defaultdict(list)
    for r in sorted(rows, key=lambda r: r['feature_id']):
        fid, feature_id, match, iou = (r[k] for k in ('source_fid', 'feature_id', 'match', 'iou'))
        if not ID.fullmatch(feature_id) or type(fid) is not int or fid <= 0 or match not in ('exact_address_geometry', 'exact_name_geometry') or not (0.65 if match == 'exact_address_geometry' else 0.85) <= iou <= 1:
            raise ValueError('invalid frozen crosswalk row')
        source = db.execute('SELECT city,r_photo_url,r_copyrights FROM all_cities_181123 WHERE fid=?', (fid,)).fetchone()
        if not source or source[0] not in ('old moscow', 'new moscow'):
            raise ValueError('source row city mismatch')
        counts['crosswalk_records'] += 1
        raw, rights = source[1:]
        if not raw or not str(raw).strip():
            continue
        counts['all_photo_pointers'] += 1
        if rights and str(rights).strip():
            counts['populated_copyright_fields'] += 1
        try:
            host = urllib.parse.urlsplit(raw).hostname
        except ValueError:
            host = None
        if host == 'photos.wikimapia.org':
            counts['wikimapia_excluded_display_only'] += 1
        if host not in HOSTS:
            continue
        counts['commons_raw_pointers'] += 1
        try:
            title, kind = canonical_title(raw)
        except ValueError as exc:
            reason = str(exc)
            rejects[reason] += 1
            invalid_details.append({'feature_id': feature_id, 'source_fid': fid, 'reason': reason})
            continue
        counts['structurally_valid_commons_pointers'] += 1
        duplicates[title].append({'feature_id': feature_id, 'source_fid': fid, 'match': match, 'iou': iou,
                                  'raw_url': raw, 'file_title': title, 'url': file_page(title),
                                  'pointer_kind': kind, 'eligibility': 'unverified_candidate'})
    db.close()
    records = {}
    duplicate_groups = []
    for title, candidates in sorted(duplicates.items()):
        if len(candidates) != 1:
            counts['duplicate_title_groups'] += 1
            counts['duplicate_title_records_excluded'] += len(candidates)
            duplicate_groups.append({'file_title': title, 'feature_ids': [x['feature_id'] for x in candidates]})
            continue
        rec = candidates[0]
        feature_id = rec.pop('feature_id')
        records[feature_id] = rec
        counts['retained_'+rec['pointer_kind']] += 1
        counts['retained_'+rec['match']] += 1
    counts['retained_candidates'] = len(records)
    if counts['commons_raw_pointers'] != counts['retained_candidates'] + counts['duplicate_title_records_excluded'] + sum(rejects.values()):
        raise ValueError('candidate accounting mismatch')
    if counts['commons_raw_pointers'] != 707 or counts['wikimapia_excluded_display_only'] != 11156:
        raise ValueError('unexpected frozen input counts')
    artifact = {'version': 1, 'city': 'msk', 'source': 'how-old-is-this.house', 'source_url': SOURCE_URL,
                'dataset_snapshot': '2023-11-18', 'dataset_sha256': GPKG_SHA,
                'crosswalk_sha256': CROSSWALK_SHA, 'crosswalk_digest_format': 'gzip_file_sha256',
                'footprints_sha256': FOOTPRINTS_SHA, 'data_license': 'ODbL-1.0',
                'data_license_url': 'https://opendatacommons.org/licenses/odbl/1-0/',
                'attribution': '© how-old-is-this.house, 2024',
                'photo_rights': 'unverified', 'verified': False, 'records': records}
    sample = json.loads(a.sample.read_text(encoding='utf-8'))
    sample_rows = sample['rows']
    if len(sample_rows) != 96 or len({r['id'] for r in sample_rows}) != 96:
        raise ValueError('sample not frozen')
    sample_ids = {r['id']: r for r in sample_rows}
    overlap = [{'id': i, 'stratum': sample_ids[i]['stratum'], 'file_title': records[i]['file_title']} for i in sorted(set(sample_ids) & set(records))]
    sample_scanned = [r for r in sample_rows if r['id'] in records]
    audit = {'counts': dict(counts), 'rejections': dict(rejects), 'invalid_pointers': invalid_details,
             'duplicate_groups': duplicate_groups, 'sample_sha256': SAMPLE_SHA,
             'sample_size': len(sample_rows), 'candidate_overlap_count': len(overlap), 'candidate_overlap': overlap,
             'candidate_overlap_by_stratum': dict(collections.Counter(r['stratum'] for r in sample_scanned)),
             'sample_note': 'Pointer discovery only; no image retrieval or eligibility, visual identity, or recall measurement.'}
    write_json(a.output, artifact)
    write_json(a.audit, audit)
    print(json.dumps(audit, ensure_ascii=False, sort_keys=True))


if __name__ == '__main__':
    main()
