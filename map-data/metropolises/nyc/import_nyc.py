#!/usr/bin/env python3
"""Offline NYC Open Data Manhattan import. No enrichment or external calls during build.

Python 3.12 + Shapely 2.2.0. Use fetch_nyc.py to retrieve a pinned snapshot.
Original public rows stay outside the repository; only attributed building facts
and geometries are emitted. Exact current addresses are a separate OTI source.
"""
import argparse
from collections import Counter, defaultdict
import gzip
import hashlib
import json
from pathlib import Path
import re
import unicodedata

from shapely.geometry import shape
from shapely.strtree import STRtree

CITY = "nyc"
SNAPSHOT = "2026-12-31T03:32:00Z"
LPC = "https://data.cityofnewyork.us/d/gpmc-yuvp"
FOOT = "https://data.cityofnewyork.us/d/5zhs-2jue"
ADDR = "https://data.cityofnewyork.us/d/uf93-f8nk"
TERMS = "https://data.cityofnewyork.us/stories/s/Terms-of-Use/k9k7-3cje"
LICENSE = "NYC Open Data Terms of Use"
REVISIONS = {
    "lpc": "2026-12-03T16:40:24Z",
    "foot": "2026-12-29T00:39:19Z",
    "addr": "2026-07-07T08:10:05Z",
}
PINS = {
    "lpc": (38110, 8, "7d99dab4ddc778bafe7240f21ef62992cf1b9b38d7d6ac9ee1b1e39810c47a1d"),
    "foot": (45169, 10, "f8ce80842d6bc2c5c21f64830de56e01681b4a249f8f86e1259f205db68e5212"),
    "addr": (63245, 7, "7ad3523928b8adc5f1410d4ee269a121452e86bbc925dbf50b305e201941758c"),
}
BUILDING_CODES = {"2100", "5110", "1006"}  # building, garage, cantilevered building
STREET = {
    "AVENUE": "AVE", "STREET": "ST", "PLACE": "PL", "ROAD": "RD", "DRIVE": "DR",
    "BOULEVARD": "BLVD", "LANE": "LN", "COURT": "CT", "TERRACE": "TER", "SQUARE": "SQ",
    "PARKWAY": "PKWY", "WEST": "W", "EAST": "E", "NORTH": "N", "SOUTH": "S",
    "FIRST": "1", "SECOND": "2", "THIRD": "3", "FOURTH": "4", "FIFTH": "5", "SIXTH": "6",
    "SEVENTH": "7", "EIGHTH": "8", "NINTH": "9", "TENTH": "10", "ELEVENTH": "11", "TWELFTH": "12",
}

def pinned_rows(directory, prefix):
    expected_count, expected_pages, expected_hash = PINS[prefix]
    paths = sorted(Path(directory).glob(f"{prefix}-*.json"))
    if len(paths) != expected_pages:
        raise ValueError(f"{prefix}: missing pinned pages")
    digest = hashlib.sha256()
    rows = []
    for path in paths:
        raw = path.read_bytes()
        digest.update(raw)
        data = json.loads(raw)
        if not isinstance(data, list):
            raise ValueError(f"{prefix}: invalid page")
        rows.extend(data)
    if len(rows) != expected_count or digest.hexdigest() != expected_hash:
        raise ValueError(f"{prefix}: snapshot checksum or row count changed")
    return rows

def value(raw):
    if not isinstance(raw, str):
        return ""
    # Only whitespace normalization, exact repeated lines collapsed. Never
    # remove role/uncertainty terms or translate historical values into facts.
    lines = [x.strip() for x in raw.splitlines() if x.strip()]
    text = " ".join(dict.fromkeys(lines))
    text = " ".join(text.split())
    lower = text.lower()
    if (not text or lower in {"0", "not determined", "none", "n/a", "unknown",
                             "not known", "other", "-", "?"}
            or lower.startswith("not determined") or len(text) > 300
            or any(c in text for c in "<>@")
            or any(unicodedata.category(c) in {"Cf", "Cc"} for c in text)):
        return ""
    return text

def true_bin(x):
    return bool(x and re.fullmatch(r"1[0-8][0-9]{5}", x) and x != "1000000")

def true_bbl(x):
    return bool(x and re.fullmatch(r"1[0-9]{9}", x) and x != "1000000000")

def nonbuilding(row):
    t = row.get("build_type", "").lower()
    return bool(re.search(r"vacant lot|monument|statue|fountain|bridge|plaza|park |site$|wall$|gate$|fence|street light|lamp post|pavement|sidewalk|flagpole|bollard|memorial|tunnel", t)) or bool(re.search(r"new construction post.designation|demolished|destroyed|replaced by|vacant lot", row.get("notes", ""), re.I))

def norm_street(text):
    return " ".join(STREET.get(w, re.sub(r"^(\d+)(ST|ND|RD|TH)$", r"\1", w))
                    for w in text.upper().replace(".", "").split())

def point_key(a):
    if a.get("hyphen_type") != "N" or a.get("house_number_range") or a.get("house_number_range_suffix"):
        return ""
    number = (a.get("house_number", "") + (a.get("house_number_suffix") or "")).strip().upper()
    street = norm_street(a.get("full_street_name", ""))
    return number + " " + street if re.fullmatch(r"\d+[A-Z]?", number) and street else ""

def designation_key(row):
    match = re.fullmatch(r"(\d+[A-Z]?) ([A-Z0-9. ]+)", row.get("des_addres", "").strip().upper())
    return match.group(1) + " " + norm_street(match.group(2)) if match else ""

def valid_geometry(row):
    try:
        g = shape(row["the_geom"])
        if g.geom_type not in {"Polygon", "MultiPolygon"} or not g.is_valid or g.is_empty or g.area <= 0:
            return None
        return g
    except (ValueError, TypeError, KeyError):
        return None

def geometry_index(foot):
    rows, geom = [], []
    seen = set()
    for f in foot:
        fid = f.get("doitt_id", "")
        if not re.fullmatch(r"[0-9]+", fid):
            continue
        if fid in seen:
            raise ValueError("duplicate DOITT_ID")
        seen.add(fid)
        g = valid_geometry(f)
        if g is not None:
            rows.append(f)
            geom.append(g)
    return rows, geom

def by_bin(rows):
    idx = defaultdict(list)
    for i, f in enumerate(rows):
        if true_bin(f.get("bin")):
            idx[f["bin"]].append(i)
    return idx

def address_index(rows, geom, points):
    tree = STRtree(geom)
    bins = by_bin(rows)
    aliases = defaultdict(set)
    sources = defaultdict(list)
    stats = Counter()
    for a in points:
        if a.get("boroughcode") != "1":
            continue
        indexes = bins.get(a.get("bin"), [])
        if len(indexes) != 1:
            stats["no_unique_bin"] += 1
            continue
        i = indexes[0]
        p = shape(a["the_geom"])
        # Point must be strictly inside exactly one current building, not on
        # shared edge, in a hole or on a different same-address building.
        hit = tree.query(p, predicate="within")
        if len(hit) != 1 or int(hit[0]) != i:
            stats["not_unique_within_matching_footprint"] += 1
            continue
        key = point_key(a)
        if not key:
            stats["range_or_unsupported_label"] += 1
            continue
        if not re.fullmatch(r"[0-9]+", a.get("addresspointid", "")):
            stats["invalid_addresspoint_id"] += 1
            continue
        aliases[key].add(i)
        sources[i].append((key, a, p))
        stats["exact_address_point"] += 1
    unique = {k: next(iter(v)) for k, v in aliases.items() if len(v) == 1}
    # Exact address duplicated across buildings must not create alias.
    out = {}
    for i, entries in sources.items():
        kept = [(key, a, p) for key, a, p in entries if unique.get(key) == i]
        if kept:
            out[i] = sorted(kept, key=lambda v: (v[0], v[1]["addresspointid"]))
    stats["unique_aliases"] = len(unique)
    stats["ambiguous_aliases"] = len(aliases) - len(unique)
    stats["buildings_with_exact_address"] = len(out)
    return unique, out, stats

def unique_match(row, i, rows, geom, tree, minimum):
    g = valid_geometry(row)
    if g is None:
        return "bad_geometry", 0
    f, fg = rows[i], geom[i]
    if not true_bbl(row.get("bbl")) or row["bbl"] not in {f.get("base_bbl"), f.get("mappluto_bbl")}:
        return "bbl_mismatch", 0
    intersection = g.intersection(fg).area
    iou = intersection / (g.area + fg.area - intersection)
    if iou < minimum:
        return "low_overlap", iou
    if any(g.intersection(geom[int(k)]).area / g.area >= .15
           for k in tree.query(g, predicate="intersects") if int(k) != i):
        return "spatial_ambiguity", iou
    return "", iou

def match_lpc(lpc, all_rows, all_geom, actual_rows, actual_geom, addresses, by_address):
    mn = [r for r in lpc if r.get("borough", "").upper() == "MN"]
    all_tree = STRtree(all_geom)
    all_bins = by_bin(all_rows)
    actual_ids = {r["doitt_id"]: i for i, r in enumerate(actual_rows)}
    counts = Counter(r.get("bin") for r in mn)
    rejected = Counter()
    proposals = []
    for row in mn:
        if not true_bin(row.get("bin")):
            continue
        if nonbuilding(row):
            rejected["nonbuilding_or_changed"] += 1
            continue
        if counts[row["bin"]] != 1:
            rejected["duplicate_lpc_bin"] += 1
            continue
        opts = all_bins[row["bin"]]
        if len(opts) != 1:
            rejected["missing_or_duplicate_bin"] += 1
            continue
        i = opts[0]
        reason, overlap = unique_match(row, i, all_rows, all_geom, all_tree, .75)
        if reason:
            rejected[reason] += 1
            continue
        if all_rows[i]["doitt_id"] not in actual_ids:
            rejected["not_current_physical_building"] += 1
            continue
        proposals.append((actual_ids[all_rows[i]["doitt_id"]], row, overlap, "bin_bbl_geometry"))
    # Address+geometry fallback is permitted only if historical BIN is absent
    # or dummy. Never override a contradictory or ambiguous known BIN.
    tree = STRtree(actual_geom)
    for row in mn:
        if true_bin(row.get("bin")):
            continue
        if nonbuilding(row):
            rejected["nonbuilding_or_changed"] += 1
            continue
        if not true_bbl(row.get("bbl")):
            rejected["invalid_bbl"] += 1
            continue
        label = designation_key(row)
        if label not in by_address:
            rejected["no_exact_address"] += 1
            continue
        i = by_address[label]
        reason, overlap = unique_match(row, i, actual_rows, actual_geom, tree, .90)
        if reason:
            rejected["fallback_" + reason] += 1
            continue
        old = valid_geometry(row)
        if not any(k == label and old.covers(p) for k, _, p in addresses[i]):
            rejected["address_outside_old_footprint"] += 1
            continue
        proposals.append((i, row, overlap, "exact_address_bbl_geometry"))
    duplicate = Counter(i for i, _, _, _ in proposals)
    result = {}
    for i, row, overlap, method in proposals:
        if duplicate[i] > 1:
            rejected["duplicate_lpc_claim"] += 1
            continue
        result[i] = (row, overlap, method)
    return result, rejected, len(mn)

def source(url, title, id_, revision, match):
    return {"url": url, "title": title, "source_id": id_, "match": match,
            "license": LICENSE, "license_url": TERMS, "snapshot": revision}

def fact(text, src, precision=""):
    f = {"value": text, "source": src, "checked_at": SNAPSHOT, "confidence": "source_reported",
         "verified": False, "evidence": "source_dataset"}
    if precision:
        f["precision"] = precision
    return f

def year_precision(row):
    text = value(row.get("date_combo"))
    lo, hi = row.get("date_low", ""), row.get("date_high", "")
    if row.get("circa") != "0":
        return "approximate"
    if lo == hi == text and re.fullmatch(r"\d{4}", text):
        return "exact_year"
    if re.fullmatch(r"\d{4}", lo) and re.fullmatch(r"\d{4}", hi) and lo < hi:
        return "construction_year_range"
    return "source_text"

def address_text(key):
    # Case/whitespace display only. The exact source ID and original source
    # field are retained; no expansion of a numbered range.
    return key.title() + ", Manhattan"

def transform(lpc, foot, addr):
    all_rows, all_geom = geometry_index(foot)
    actual_rows, actual_geom = [], []
    for f, g in zip(all_rows, all_geom):
        if f.get("feature_code") in BUILDING_CODES:
            actual_rows.append(f)
            actual_geom.append(g)
    aliases, address_rows, addr_stats = address_index(actual_rows, actual_geom, addr)
    matched, rejects, mn_count = match_lpc(lpc, all_rows, all_geom, actual_rows, actual_geom, address_rows, aliases)
    output = []
    counts = Counter()
    for i, f in enumerate(actual_rows):
        fid = f["doitt_id"]
        facts = {}
        label = ""
        if i in matched:
            row, _, method = matched[i]
            if method == "bin_bbl_geometry":
                sid = "BIN:" + row["bin"] + ";BBL:" + row["bbl"]
            else:
                # A missing/dummy BIN is not an identifier; keep an exact
                # hash of the original LPC record plus its BBL instead.
                digest = hashlib.sha256(json.dumps(row, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
                sid = "ROW:" + digest + ";BBL:" + row["bbl"]
            src = source(LPC, "NYC Landmarks Preservation Commission (LPC)",
                         sid, REVISIONS["lpc"], method)
            fields = {
                "name": ("build_nme", "historical_source_name"),
                "architect": ("arch_build", "architect_or_builder"),
                "years": ("date_combo", year_precision(row)),
                "style": ("style_prim", "source_style"),
                "original_purpose": ("use_orig", "original_use_at_designation"),
                # Secondary use recorded in a designation report is not a
                # claim about current use, even if both labels match.
                "historical_secondary_use": ("use_other", "secondary_use_at_designation"),
                "historical_address": ("des_addres", "designation_address"),
            }
            for k, (field, precision) in fields.items():
                txt = value(row.get(field))
                if txt:
                    facts[k] = fact(txt, src, precision)
                    counts[k] += 1
            counts["exact_year"] += int("years" in facts and facts["years"]["precision"] == "exact_year")
            counts["architect_builder_label"] += int("architect" in facts and bool(re.search(r"\bbuilder\b", facts["architect"]["value"], re.I)))
            if "name" in facts:
                label = facts["name"]["value"]
        if not label and value(f.get("name")):
            # OTI geometry name field is not actively maintained: preserve
            # the reported label, not proof of current operator or history.
            label = value(f["name"])
            facts["name"] = fact(label, source(FOOT, "NYC Office of Technology and Innovation (OTI)", fid,
                                            REVISIONS["foot"], "building_footprint"), "source_name_not_maintained")
        keys = []
        address = ""
        if i in address_rows:
            entries = address_rows[i]
            keys = sorted({key for key, _, _ in entries})
            # Prefer the exact designated address when it is currently
            # corroborated, otherwise use a deterministic registered address.
            preferred = designation_key(matched[i][0]) if i in matched else ""
            best = preferred if preferred in keys else keys[0]
            _, a, _ = next(t for t in entries if t[0] == best)
            address = address_text(best)
            facts["address"] = fact(address, source(ADDR, "NYC OTI AddressPoint", a["addresspointid"],
                                                     REVISIONS["addr"], "unique_bin_and_containment"), "registered_address")
        elif "historical_address" in facts:
            address = facts["historical_address"]["value"]
            facts["address"] = facts["historical_address"]
        props = {"source": "NYC Open Data · OTI", "source_url": FOOT, "has_info": i in matched}
        if label: props["name"] = label
        if address: props["address"] = address
        if keys: props["aliases"] = keys
        if facts: props["reported"] = facts
        output.append({"type": "Feature", "id": "nyc-oti-" + fid, "geometry": f["the_geom"], "properties": props})
    output.sort(key=lambda f: f["id"])
    stats = {
        "snapshot": SNAPSHOT, "raw_lpc_count": len(lpc), "manhattan_lpc_count": mn_count,
        "raw_footprint_count": len(foot), "footprints": len(output), "raw_addresspoint_count": len(addr),
        "linked_lpc": len(matched), "links": dict(Counter(method for _, _, method in matched.values())),
        "fact_counts": dict(counts), "rejected_lpc": dict(rejects), "address_stats": dict(addr_stats),
        "source_revisions": REVISIONS, "source_page_sha256": {k:v[2] for k,v in PINS.items()},
    }
    return {"type": "FeatureCollection", "features": output}, stats

def main():
    p = argparse.ArgumentParser()
    p.add_argument("--snapshot-dir", type=Path, required=True)
    p.add_argument("--output", type=Path, required=True)
    p.add_argument("--report", type=Path, required=True)
    args = p.parse_args()
    catalog, stats = transform(*(pinned_rows(args.snapshot_dir, pref) for pref in ("lpc", "foot", "addr")))
    if (stats["footprints"], stats["linked_lpc"], stats["address_stats"]["unique_aliases"]) != (45014,10044,59406):
        raise ValueError(f"unexpected pinned import metrics: {stats}")
    raw = json.dumps(catalog, ensure_ascii=False, separators=(",", ":")).encode()
    args.output.write_bytes(gzip.compress(raw, mtime=0))
    stats["geojson_sha256"] = hashlib.sha256(raw).hexdigest()
    args.report.write_text(json.dumps(stats, ensure_ascii=False, sort_keys=True, indent=2) + "\n")
    print(json.dumps(stats, ensure_ascii=False))

if __name__ == "__main__":
    main()
