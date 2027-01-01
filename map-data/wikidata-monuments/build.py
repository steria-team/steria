#!/usr/bin/env python3
"""Attach Moscow monuments of Wikidata to buildings of the frozen map.

Offline and repeatable: reads msk-items.json.gz (CC0) and the Moscow map pack
from this repository, writes the overlay that the server embeds. See README.md
for the rules.
"""
import argparse
import collections
import gzip
import hashlib
import io
import json
from pathlib import Path
import re
import struct
import tarfile
from urllib.parse import unquote

from shapely import STRtree
from shapely.geometry import Point, box, shape

HERE = Path(__file__).resolve().parent
MAP = HERE.parent
OUT = HERE.parents[1] / "internal/citymap/msk_wikidata_monuments_v1.json.gz"

# Not one building: a complex, a lost building, archaeology, a park, a nature
# reserve, a monastery, metro stations and their entrances.
NOT_BUILDING = {"Q1497364", "Q19860854", "Q839954", "Q22698", "Q1959314", "Q11784935",
                "Q928830", "Q22808403", "Q2921357"}
NEVER = re.compile(r"комплекс|ансамбл|застройк|ограда|ворота|в котор|\bгде\b|мозаик|рельеф|панно|на фасад|интерьер|пристройк|^зал\b", re.I)
PART = re.compile(r"\bпарк\b|\bсад\b|некропол|кладбищ|могил|надгроб|станци|вестибюл|стен[аы]\b|башн|мост\b|колодец|"
                  r"фонтан|памятник|скульптур|доска|территори|фундамент|остатк|руин|квартира\b|усадьб", re.I)
# «Главный дом усадьбы» is a house although its name mentions an estate.
HOUSE = re.compile(r"^(главный|западный|восточный|северный|южный|жилой|левый|правый|доходный|хозяйственный|"
                   r"служебный|людской|каретный)[^,]*(дом|флигель|корпус)|^флигел|^особняк|^дом\b", re.I)
# What the house was built for, only when its name begins with it.
PURPOSES = [(value, re.compile("^(?:здани[ея] |бывш\\S+ )?(?:" + rule + ")", re.I)) for value, rule in [
    ("Доходный дом", r"доходн\S+ дом"),
    ("Дом причта", r"дом\S* причта"),
    ("Главный дом усадьбы", r"главный дом.*усадьб"),
    ("Рабочая казарма", r"рабоч\S+ казарм|спальн\S+ корпус для рабочих"),
    ("Казарма", r"казарм"),
    ("Общежитие", r"общежити"),
    ("Кельи", r"кель|келейн\S+ корпус|братск\S+ корпус"),
    ("Жилой дом", r"жил(?:ой|ые) (?:дом|флигел|корпус)|квартирн\S+ корпус"),
    ("Особняк", r"особняк"),
    ("Часовня", r"часовн"),
    ("Колокольня", r"колокольн"),
    ("Церковь", r"церковь|храм\b"),
    ("Богадельня", r"богадельн"),
    ("Больница", r"больниц|больничн\S+ корпус|хирургическ\S+ корпус|терапевтическ\S+ корпус"),
    ("Гимназия", r"(?:\S+ )?гимнази"),
    ("Школа", r"школ[аы]\b"),
    ("Училище", r"(?:\S+ )?училищ"),
    ("Гостиница", r"гостиниц"),
    ("Кинотеатр", r"кинотеатр"),
    ("Театр", r"театр"),
    ("Банк", r"(?:\S+ )?банк[аи]?\b"),
    ("Магазин", r"магазин|торгов\S+ (?:дом|корпус|лавк)"),
    ("Баня", r"бан[ия]\b"),
    ("Типография", r"типографи"),
    ("Склад", r"склад|кладов"),
    ("Конюшня", r"конюшн"),
    ("Каретный сарай", r"каретн\S+ сара"),
    ("Сторожка", r"сторожк"),
    ("Котельная", r"котельн"),
    ("Оранжерея", r"оранжере"),
    ("Фабричный корпус", r"фабричн\S+ (?:корпус|строени|здани)|производственн\S+ корпус|фабрик"),
    ("Административное здание", r"административн\S+ (?:здание|корпус)"),
]]
# The same names as the server accepts.
PHOTO_FILE = re.compile(r"[^/\\\\%:;|#?\[\]{}<>\x00-\x1f]{1,120}\.(?:jpe?g|png)", re.I)
ROMAN = {15: "XV", 16: "XVI", 17: "XVII", 18: "XVIII", 19: "XIX", 20: "XX", 21: "XXI"}


def house_digest(geometry):
    raw = json.dumps({"type": geometry["type"], "coordinates": geometry["coordinates"]},
                     separators=(",", ":"), ensure_ascii=False)
    return hashlib.sha256(raw.encode()).hexdigest()


def one_building(item):
    label = (item.get("label") or [""])[0]
    if len(item["point"]) != 1 or item["point"][0][2] > .00005 or NOT_BUILDING & set(item.get("type", [])):
        return False
    if NEVER.search(label):
        return False
    return not PART.search(label) or bool(HOUSE.search(label))


def statements(item, prop):
    """Statements about the whole building: no qualifiers, the best rank."""
    rows = [r for r in item.get(prop, []) if r[1] != "DeprecatedRank"]
    rows = [r for r in rows if r[1] == "PreferredRank"] or rows
    return [] if any(r[-1] for r in rows) else rows


def years(item):
    rows = statements(item, "P571")
    if len(rows) != 1 or not re.match(r"\d{4}-", rows[0][2]):
        return None
    year, precision = int(rows[0][2][:4]), rows[0][3]
    if not 1450 <= year <= 2026:
        return None
    text = {9: str(year), 8: f"{year // 10 * 10}-е", 7: f"{ROMAN.get((year + 99) // 100)} век"}.get(precision)
    return text and [text, rows[0][0]]


def labels(item, prop):
    rows = statements(item, prop)
    # A combined value keeps the whole answer of the source: several
    # architects or styles of one house are not a disagreement.
    values = sorted({r[3] for r in rows})
    if not values or "" in values or len(values) > 3:
        return None
    if prop == "P84":
        values = [" ".join(reversed(v.split(", "))) if v.count(", ") == 1 else v for v in values]
    return [", ".join(values), rows[0][0]]


def purpose(item):
    label = (item.get("label") or [""])[0]
    return next((value for value, rule in PURPOSES if rule.search(label)), None)


def buildings(points):
    raw = b"".join(f.read_bytes() for f in sorted(MAP.glob("msk.pack.tar.gz.part*")))
    if hashlib.sha256(raw).hexdigest() != (MAP / "msk.pack.tar.gz.sha256").read_text().split()[0]:
        raise ValueError("Moscow pack differs")
    tree = STRtree(points)
    with tarfile.open(fileobj=io.BytesIO(raw), mode="r:gz") as archive:
        read = lambda name: archive.extractfile("msk.pack/" + name).read()
        manifest, entries, shards = json.loads(read("manifest.json")), read("entries.bin"), {}
        found = []
        for i in range(0, len(entries), 168):
            row = entries[i:i + 168]
            near = tree.query(box(*struct.unpack(">4d", row[136:168])))
            if not len(near):
                continue
            shard, offset, length = struct.unpack(">IQI", row[120:136])
            if shard not in shards:
                shards[shard] = read(f"data-{shard:03}.bin")
            feature = json.loads(gzip.decompress(shards[shard][offset:offset + length]))
            outline = shape(feature["geometry"])
            inside = [int(j) for j in near if outline.contains(points[j])]
            if inside:
                found.append((feature, inside))
    return manifest, found


def build():
    source = (HERE / "msk-items.json.gz").read_bytes()
    snapshot = json.loads(gzip.decompress(source))
    items = {k: v for k, v in snapshot["items"].items() if one_building(v)}
    keys = list(items)
    points = [Point(*items[k]["point"][0][:2]) for k in keys]
    manifest, found = buildings(points)
    owners = collections.Counter(j for _, inside in found for j in inside)
    # These houses already have a candidate from the lists of monuments.
    queued = json.loads((MAP / "msk-wlm-photo-review-v1.json").read_text())["records"]
    used = {r["file_title"].removeprefix("File:").replace("_", " ").lower() for r in queued.values()}
    photos = {}
    holdout = set((HERE / "holdout.txt").read_text().split())
    records, count = {}, collections.Counter()
    for feature, inside in found:
        # Exactly one monument in one outline, otherwise it is unclear whose
        # year and purpose these are.
        if len(inside) != 1 or owners[inside[0]] != 1 or feature["id"] in holdout:
            continue
        key = keys[inside[0]]
        item, known = items[key], feature["properties"].get("reported") or {}
        address = feature["properties"].get("address") or ""
        files = [f for f in (unquote(x).replace("_", " ") for x in item.get("image", []))
                 if PHOTO_FILE.fullmatch(f) and f.lower() not in used]
        if files and address and feature["id"] not in queued:
            photos[feature["id"]] = {"qid": key, "address": address, "point": item["point"][0][:2],
                                     "file": files[0]}
            used.add(files[0].lower())
            count["photo candidates"] += 1
        row = {"qid": key, "rev": item["rev"], "geometry_sha256": house_digest(feature["geometry"])}
        for field, value in (("years", years(item)), ("architect", labels(item, "P84")),
                             ("style", labels(item, "P149")), ("original_purpose", purpose(item))):
            if value and field not in known:
                row[field] = value
                count[field] += 1
        if len(row) > 3:
            records[feature["id"]] = row
            count["buildings"] += 1
            count["buildings without facts before"] += not any(
                f in known for f in ("years", "architect", "style", "purpose", "original_purpose"))
    return {"version": 1, "snapshot": snapshot["snapshot"], "source_sha256": hashlib.sha256(source).hexdigest(),
            "footprints_sha256": manifest["footprints_sha256"], "records": dict(sorted(records.items())),
            "photos": dict(sorted(photos.items()))}, count


if __name__ == "__main__":
    args = argparse.ArgumentParser()
    args.add_argument("--check", action="store_true", help="compare with the committed overlay")
    args = args.parse_args()
    data, count = build()
    print(dict(count))
    raw = json.dumps(data, ensure_ascii=False, separators=(",", ":")).encode()
    if args.check:
        if gzip.decompress(OUT.read_bytes()) != raw:
            raise SystemExit("overlay differs, run build.py without --check")
    else:
        OUT.write_bytes(gzip.compress(raw, 9, mtime=0))
