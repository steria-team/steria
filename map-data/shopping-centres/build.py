#!/usr/bin/env python3
"""Attach the opening years of shopping centres to buildings of the map.

Offline and repeatable: reads centres.csv and the map packs of Moscow and
Mytishchi from this repository, writes the overlay that the server embeds.
See README.md.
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
OUT = HERE.parents[1] / "internal/citymap/shopping_centres_v1.json"
SNAPSHOT = "2027-01-01"
TYPES = {"ул": "улица", "пр-т": "проспект", "просп": "проспект", "пр-кт": "проспект", "ш": "шоссе", "пл": "площадь",
         "пер": "переулок", "б-р": "бульвар", "наб": "набережная"}
LATIN = str.maketrans("ABCEHKMOPTXabcehkmoptx", "АВСЕНКМОРТХавсенкмортх")
NUMBER = re.compile(r"(вл)?(\d+[а-я]?(?:/\d+[а-я]?)?)(?:к(\d+[а-я]?))?(?:с(\d+[а-я]?))?")
REGISTER = json.loads(gzip.decompress((HERE.parents[1] / "internal/citymap/msk_house_register_v1.json.gz").read_bytes()))["records"]
LETTERS = str.maketrans({**dict(zip("abcdefghijklmnoprstuvyz", "абкдефгхижклмнопрстувиз")), "w": "в", "x": "кс", "q": "к"})
# Malls inside another building, a stadium here.
INSIDE = {"Арена Плаза"}
COMMON = {"тц", "трц", "трк", "торговый", "торгово", "центр", "развлекательный", "комплекс", "место", "встречи", "молл",
          "мол", "плаза", "парк", "галерея", "на", "рц", "районный", "бизнес", "арена", "сити", "город"}


def key(address):
    """(street, number) or None. Every word and every part of the number counts."""
    text = address.lower().replace("ё", "е").replace("‚", ",").translate(LATIN)
    text = re.sub(r"^(?:г\. )?(?:москва|мытищи), ", "", text)
    m = re.fullmatch(r"(.*?[а-я.])(?:\s*,\s*|\s*(?=(?:д\.|дом)\s*\d)|\s+)((?:д\.?|дом|вл\.?|владение)?\s*\d.*)", text)
    if not m:
        return None
    number = re.sub(r"владение|вл\.?", "вл", m[2])
    number = re.sub(r"^(?:дом|д\.?)\s*", "", number)
    number = re.sub(r"[, ]*(?:корпус|корп\.?|кор\.?|к\.?)\s*(?=\d)", "к", number)
    number = re.sub(r"[, ]*(?:строение|стр\.?|с\.?)\s*(?=\d)", "с", number)
    number = re.sub(r"(?<=\d) (?=[а-я]$)|(?<=вл) ", "", number.strip())
    n = NUMBER.fullmatch(number)
    words = [TYPES.get(w.rstrip("."), w.rstrip(".")) for w in re.sub(r"\.(?=\S)", ". ", m[1]).split()]
    if not n or not words or not set(words) & (set(TYPES.values()) | {"проезд", "аллея", "тупик", "линия"}):
        return None
    return " ".join(sorted("большая" if w == "б" else w for w in words)), "".join(
        mark + (part or "") for mark, part in zip(("", "|", "|к", "|с"), n.groups()))


def words(name):
    return {w[:5] for w in re.findall(r"[а-я0-9]+", name.lower().replace("ё", "е").translate(LETTERS))}


def same_name(centre, house):
    """The map names nothing, or the same centre. A stadium is not its mall."""
    a, b = words(centre), words(house)
    rest = {w[:5] for w in COMMON}
    return not b - rest or bool((a - rest or a) & b)


def opened(text):
    """The year in which the centre had opened by the day of the snapshot."""
    years = set(re.findall(r"(?<!\d)(?:19|20)\d\d(?!\d)", text))
    if len(years) != 1 or re.search(r"проект|план|заморож|рекон", text.lower()):
        return ""
    year = years.pop()
    return year if "1900" <= year < SNAPSHOT[:4] else ""


def pack(folder):
    raw = b"".join(f.read_bytes() for f in sorted(folder.glob("msk.pack.tar.gz.part*")))
    if hashlib.sha256(raw).hexdigest() != (folder / "msk.pack.tar.gz.sha256").read_text().split()[0]:
        raise ValueError("the map pack differs")
    with tarfile.open(fileobj=io.BytesIO(raw), mode="r:gz") as archive:
        read = lambda name: archive.extractfile("msk.pack/" + name).read()
        entries, shards = read("entries.bin"), {}
        for i in range(0, len(entries), 168):
            shard, offset, length = struct.unpack(">IQI", entries[i + 120:i + 136])
            if shard not in shards:
                shards[shard] = read(f"data-{shard:03}.bin")
            yield json.loads(gzip.decompress(shards[shard][offset:offset + length]))


def build():
    homes, count, records = collections.defaultdict(list), collections.Counter(), {}
    for city, folder in (("Москва", MAP), ("Мытищи", MAP / "mytishchi")):
        for feature in pack(folder):
            k = key(feature["properties"].get("address") or "")
            if k:
                homes[city, k].append(feature)
    with (HERE / "centres.csv").open(encoding="utf-8", newline="") as file:
        rows = list(csv.DictReader(file, delimiter=";"))
    wanted = collections.defaultdict(list)
    for row in rows:
        k, year = key(row["address"]), opened(row["opened"])
        count["pages"] += 1
        if not year:
            count["no opening year"] += 1
        elif not k:
            count["address not read"] += 1
        else:
            wanted[row["city"], k].append((row, year))
    for place, found in wanted.items():
        here = homes.get(place, [])
        if len(here) > 1:  # two outlines: only the one that is named the centre
            here = [f for f in here if f["properties"].get("name") and same_name(found[0][0]["name"], f["properties"]["name"])]
        # One page for one house: two centres or two outlines are unclear.
        if len({r["url"].split("/")[2] for r, _ in found}) != len(found) or len(here) != 1:
            count["not on the map" if not here else "ambiguous"] += 1
            continue
        p = here[0]["properties"]
        # Flats above the shops: the centre is a part of such a house.
        if here[0]["id"] in REGISTER or (p.get("tags") or {}).get("building") in ("apartments", "residential"):
            count["block of flats"] += 1
            continue
        if p.get("name") and found[0][0]["name"] in INSIDE or not same_name(found[0][0]["name"], p.get("name") or ""):
            count["another name on the map"] += 1
            print("another name:", found[0][0]["name"], "|", p["name"], "|", p["address"])
            continue
        records[here[0]["id"]] = {"address": p["address"], "opened": [
            {"year": year, "url": row["url"]} for row, year in found]}
        count["buildings"] += 1
    return {"version": 1, "snapshot": SNAPSHOT, "records": dict(sorted(records.items()))}, count


if __name__ == "__main__":
    args = argparse.ArgumentParser()
    args.add_argument("--check", action="store_true", help="compare with the committed overlay")
    args = args.parse_args()
    data, count = build()
    print(dict(count))
    raw = json.dumps(data, ensure_ascii=False, indent=1) + "\n"
    if args.check:
        if OUT.read_text(encoding="utf-8") != raw:
            raise SystemExit("overlay differs, run build.py without --check")
    else:
        OUT.write_text(raw, encoding="utf-8")
