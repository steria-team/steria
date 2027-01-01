#!/usr/bin/env python3
"""Attach the register of Moscow apartment houses to the frozen map.

Offline and repeatable: reads houses.csv.gz and the Moscow map pack from this
repository, writes the overlay that the server embeds. See README.md.
"""
import argparse
import collections
import csv
import gzip
import hashlib
import io
import json
from pathlib import Path
import re
import struct
import tarfile

HERE = Path(__file__).resolve().parent
MAP = HERE.parent
OUT = HERE.parents[1] / "internal/citymap/msk_house_register_v1.json.gz"
SNAPSHOT = "2027-01-01"
COLUMNS = ["id", "formalname_area", "formalname_city", "shortname_street", "formalname_street", "house_number",
           "building", "block", "letter", "built_year", "exploitation_start_year", "project_type",
           "floor_count_max", "floor_count_min"]

KINDS = {"ул": "улица", "пр-д": "проезд", "проезд": "проезд", "пр-кт": "проспект", "пр-к": "проспект",
         "б-р": "бульвар", "пер": "переулок", "ш": "шоссе", "наб": "набережная", "ал": "аллея", "аллея": "аллея",
         "лн": "линия", "линия": "линия", "мкр": "микрорайон", "пл": "площадь", "туп": "тупик",
         "кв-л": "квартал", "просек": "просека"}
LATIN = str.maketrans("ABCEHKMOPTX", "АВСЕНКМОРТХ")
NUMBER = re.compile(r"(\d+[А-Яа-яA-Za-z]?(?:/\d+[А-Яа-яA-Za-z]?)?)(?: [кk](\d+[А-Яа-я]?))?(?: [сc](\d+[А-Яа-я]?))?")
# Houses of one street that are further apart than this (in degrees, about
# 2.5 km) are two streets of the same name in different settlements.
GAP = (.04, .0225)
SERIES = re.compile(r"П-\d|I{1,3}-\d|1605|И-\d|КОПЭ|ПД-\d|ГМС-\d|МГ-\d|1-МГ|Башня Вулых")


def street(name):
    words = re.findall(r"[а-яa-z0-9]+(?:-[а-яa-z0-9]+)*", name.lower().replace("ё", "е"))
    return " ".join(sorted(words))


def number(text):
    return re.sub(r"\s", "", text.upper().translate(LATIN)).replace("Ё", "Е")


def map_key(address):
    name, comma, rest = address.rpartition(", ")
    m = NUMBER.fullmatch(rest)
    return comma and m and (street(name), number(m[1]), number(m[2] or ""), number(m[3] or ""))


def register_key(row):
    kind = KINDS.get(row["shortname_street"].rstrip("."), "")
    name = row["formalname_street"]
    if kind not in name.lower():
        name += " " + kind
    # The register calls a «корпус» block and a «строение» building.
    return street(name), number(row["house_number"] + row["letter"]), number(row["block"]), number(row["building"])


def whole(text):
    return int(text) if text.isdigit() else 0


def year(row):
    built, used, floors = whole(row["built_year"]), whole(row["exploitation_start_year"]), whole(row["floor_count_max"])
    if built and used and abs(built - used) > 5:
        return 0  # a slip or a rebuilt house, unclear which
    value = built or used
    # 1917 stands for «before the revolution» in such registers.
    if not 1700 <= value <= 2026 or value == 1917 or value < 1930 and floors > 12:
        return 0
    return value


def floors(row):
    high, low = whole(row["floor_count_max"]), whole(row["floor_count_min"])
    if not 0 < high <= 100:
        return ""
    # A lower bound of 1 is a filler: ordinary nine-storey blocks have it.
    return f"{low}–{high}" if 1 < low < high else str(high)


def series(row):
    """The usual spelling of a known series, otherwise nothing."""
    text = re.sub(r"\s+", " ", row["project_type"]).strip()
    text = re.sub(r"^[1I]-?(5\d\d)", r"I-\1", text)
    text = re.sub(r"^[1I]-?605", "1605", text)
    text = re.sub(r"^11-(?=\d)", "II-", text)
    text = re.sub(r"^П(?=\d)", "П-", text)
    if len(text) > 20 or not SERIES.match(text) or re.search(r"[а-яё]{3,}", text.removeprefix("Башня Вулых")):
        return ""
    return text


def pack():
    raw = b"".join(f.read_bytes() for f in sorted(MAP.glob("msk.pack.tar.gz.part*")))
    if hashlib.sha256(raw).hexdigest() != (MAP / "msk.pack.tar.gz.sha256").read_text().split()[0]:
        raise ValueError("Moscow pack differs")
    with tarfile.open(fileobj=io.BytesIO(raw), mode="r:gz") as archive:
        read = lambda name: archive.extractfile("msk.pack/" + name).read()
        manifest, entries, shards = json.loads(read("manifest.json")), read("entries.bin"), {}
        houses = collections.defaultdict(list)
        for i in range(0, len(entries), 168):
            row = entries[i:i + 168]
            shard, offset, length = struct.unpack(">IQI", row[120:136])
            if shard not in shards:
                shards[shard] = read(f"data-{shard:03}.bin")
            feature = json.loads(gzip.decompress(shards[shard][offset:offset + length]))
            key = map_key(feature["properties"].get("address") or "")
            if key:
                west, south, east, north = struct.unpack(">4d", row[136:168])
                houses[key].append((feature["id"], (west + east) / 2, (south + north) / 2,
                                    feature["properties"].get("reported") or {}))
    return manifest, houses


def scattered(houses):
    """Names that belong to streets in different places."""
    points = collections.defaultdict(list)
    for key, found in houses.items():
        points[key[0]] += [(x, y) for _, x, y, _ in found]
    out = set()
    for name, rest in points.items():
        group = [rest.pop()]
        while group and rest:
            x, y = group.pop()
            near = [p for p in rest if abs(p[0] - x) < GAP[0] and abs(p[1] - y) < GAP[1]]
            rest = [p for p in rest if p not in near]
            group += near
        if rest:
            out.add(name)
    return out


def build():
    source = (HERE / "houses.csv.gz").read_bytes()
    rows = list(csv.DictReader(io.StringIO(gzip.decompress(source).decode()), delimiter=";"))
    manifest, houses = pack()
    twice = scattered(houses)
    holdout = set((MAP / "wikidata-monuments/holdout.txt").read_text().split())
    register = collections.defaultdict(list)
    for row in rows:
        if row["formalname_street"]:
            register[register_key(row)].append(row)
    records, count = {}, collections.Counter(rows=len(rows))
    for key, found in register.items():
        here = houses.get(key, [])
        if len(found) != 1 or len(here) != 1:
            count["not found" if not here else "ambiguous"] += 1
            continue
        if key[0] in twice:
            count["same street name elsewhere"] += 1
            continue
        feature, _, _, known = here[0]
        if feature in holdout:
            continue
        row, value = found[0], {}
        built = year(row)
        before = known.get("years", {}).get("value", "")
        if built and re.fullmatch(r"\d{4}", before):
            gap = abs(built - int(before))
            count["years compared"] += 1
            count["years equal"] += gap == 0
            count["years within 5"] += gap <= 5
        # An equal year is kept to confirm the one on the map.
        if built and before in ("", str(built)):
            value["years"] = str(built)
        for field, text in (("floors", floors(row)), ("series", series(row))):
            if text:
                value[field] = text
        if value:
            records[feature] = {"id": row["id"], **value}
            count["houses"] += 1
            count.update(value.keys())
    return {"version": 1, "snapshot": SNAPSHOT, "source_sha256": hashlib.sha256(source).hexdigest(),
            "footprints_sha256": manifest["footprints_sha256"], "records": dict(sorted(records.items()))}, count


if __name__ == "__main__":
    args = argparse.ArgumentParser()
    args.add_argument("--check", action="store_true", help="compare with the committed overlay")
    args.add_argument("--export", type=Path, help="make houses.csv.gz from a fresh export-reestrmkd-77 CSV")
    args = args.parse_args()
    if args.export:
        with args.export.open(encoding="utf-8-sig", newline="") as full:
            text = io.StringIO()
            short = csv.DictWriter(text, COLUMNS, extrasaction="ignore", delimiter=";", lineterminator="\n")
            short.writeheader()
            short.writerows(csv.DictReader(full, delimiter=";"))
        (HERE / "houses.csv.gz").write_bytes(gzip.compress(text.getvalue().encode(), 9, mtime=0))
    data, count = build()
    print(dict(count))
    raw = json.dumps(data, ensure_ascii=False, separators=(",", ":")).encode()
    if args.check:
        if gzip.decompress(OUT.read_bytes()) != raw:
            raise SystemExit("overlay differs, run build.py without --check")
    else:
        OUT.write_bytes(gzip.compress(raw, 9, mtime=0))
