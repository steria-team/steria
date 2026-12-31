#!/usr/bin/env python3
"""Deterministic, offline, narrowly reviewed free-building overlay from pinned inputs.

No network. Source statements/shape metadata are stored separately from the
immutable map and legacy CSV. A new candidate must be individually reviewed,
then replay all identity, geometry, source and missing-field gates here.
"""
import argparse
import csv
import gzip
import hashlib
import io
import json
from pathlib import Path
import re
import struct
import tarfile

from shapely.geometry import Point, Polygon, shape

ROOT = Path(__file__).resolve().parents[2]
MAP = ROOT / "map-data"
HERE = Path(__file__).resolve().parent
VERSION = "free-building-overlay-v1-2026-12-31-batch3"
WD = "https://www.wikidata.org/wiki/"
OSM = "https://www.openstreetmap.org/"
LEGAL = {
    "wikidata": ("CC0-1.0", "https://creativecommons.org/publicdomain/zero/1.0/"),
    "osm": ("ODbL-1.0", "https://opendatacommons.org/licenses/odbl/1-0/"),
}
PHYSICAL = {"Q16560", "Q2977", "Q16970", "Q41176"}  # deliberately not complexes or organizations
PROPERTY_FIELDS = {"P149": "style", "P84": "architect", "P366": "purpose"}
LEGACY_FIELDS = {"style": "r_style", "architect": "r_architect", "years": "r_years_string"}


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def compact(v):
    return json.dumps(v, ensure_ascii=False, separators=(",", ":"), allow_nan=False).encode()


def verify(raw, expected, label):
    if sha(raw) != expected:
        raise ValueError("snapshot SHA256 mismatch: " + label)


def source_statements(entity, prop):
    return [s for s in entity.get("claims", {}).get(prop, [])
            if s.get("rank") != "deprecated" and not s.get("qualifiers")
            and s.get("mainsnak", {}).get("snaktype") == "value"
            and "datavalue" in s["mainsnak"]]


def value(statement):
    return statement["mainsnak"]["datavalue"]["value"]


def exact_point(geometry, item):
    coords = source_statements(item, "P625")
    if len(coords) != 1:
        raise ValueError("no unique unqualified Wikidata coordinate")
    point = value(coords[0])
    if not point["globe"].endswith("/Q2") or not (0 < point["precision"] <= .00005):
        raise ValueError("non-earth or coarse coordinate")
    x, y = point["longitude"], point["latitude"]
    # Precision interval must also be inside, not just a point on the boundary.
    p = point["precision"]
    if not all(geometry.contains(Point(x+dx, y+dy)) for dx in (-p, 0, p) for dy in (-p, 0, p)):
        raise ValueError("coordinate precision envelope not wholly within building")
    return {"lon": x, "lat": y, "precision": p, "statement_id": coords[0]["id"]}


def open_metro(city, wanted):
    raw = b"".join(f.read_bytes() for f in sorted(MAP.glob(city + ".pack.tar.gz.part*")))
    verify(raw, (MAP / (city + ".pack.tar.gz.sha256")).read_text().split()[0], city)
    with tarfile.open(fileobj=io.BytesIO(raw), mode="r:gz") as archive:
        prefix = city + ".pack/"
        manifest = json.loads(archive.extractfile(prefix + "manifest.json").read())
        if manifest["city"] != city or manifest["version"] != 1:
            raise ValueError("unexpected map pack")
        entries = archive.extractfile(prefix + "entries.bin").read()
        verify(entries, manifest["files"]["entries.bin"]["sha256"], city + " index")
        if len(entries) != manifest["building_count"] * 168:
            raise ValueError("bad entry lengths")
        selected = {}
        for i in range(0, len(entries), 168):
            key = entries[i:i+120].split(b"\x00", 1)[0].decode()
            if key in wanted:
                if key in selected:
                    raise ValueError("duplicate pack ID")
                selected[key] = struct.unpack(">IQI", entries[i+120:i+136])
        if set(selected) != set(wanted):
            raise ValueError("missing reviewed footprint")
        result, shards = {}, {}
        for key, (shard, offset, length) in selected.items():
            fname = f"data-{shard:03}.bin"
            if fname not in shards:
                shards[fname] = archive.extractfile(prefix + fname).read()
                verify(shards[fname], manifest["files"][fname]["sha256"], city + " shard")
            result[key] = json.loads(gzip.decompress(shards[fname][offset:offset+length]))
        return result, manifest["snapshot"], manifest["footprints_sha256"], sha(raw)


def open_spb(wanted):
    raw = b"".join(f.read_bytes() for f in sorted(MAP.glob("spb.geojson.gz.part*")))
    checks = dict(reversed(line.split()) for line in (MAP / "SHA256SUMS").read_text().splitlines())
    verify(raw, checks["spb.geojson.gz"], "spb")
    features = json.loads(gzip.decompress(raw))["features"]
    selected = {f["id"]: f for f in features if f["id"] in wanted}
    if len(selected) != len(wanted):
        raise ValueError("missing reviewed SPb geometry")
    snapshot = json.loads((MAP / "spb.geojson.meta.json").read_text())["replication"]["osmosis_replication_timestamp"]
    return selected, snapshot, sha(raw), features


def legacy_binding(candidate, geom, features, legacy_rows, osm_point):
    matches = [r for r in legacy_rows if r.get("lat") and r.get("lon")
               and geom.contains(Point(float(r["lon"]), float(r["lat"])))]
    if len(matches) != 1 or matches[0]["r_adress"] != candidate["legacy_address"] or matches[0]["r_name"] != candidate["legacy_name"]:
        raise ValueError("ambiguous or mismatched legacy house")
    row = matches[0]
    if row.get(LEGACY_FIELDS[candidate["field"]]):
        raise ValueError("legacy field already known")
    # Manually reviewed palace crosswalk: exact physical legacy and Wikidata
    # points must not be inside any neighboring footprint.
    points = [Point(float(row["lon"]), float(row["lat"])), Point(osm_point["lon"], osm_point["lat"])]
    for p in points:
        hits = [f["id"] for f in features if shape(f["geometry"]).contains(p)]
        if hits != [candidate["feature_id"]]:
            raise ValueError("neighbor/duplicate footprints at exact point")
    addr = row["r_adress"]
    text = addr + f"|{float(row['lat']):.6f}|{float(row['lon']):.6f}"
    return {"id": sha(text.encode())[:16], "address": addr, "name": row["r_name"],
            "lat": float(row["lat"]), "lon": float(row["lon"])}


def reviewed_way(evidence, feature, geom):
    fid = feature["id"]
    if "-way-" not in fid:
        raise ValueError("only exact complete reviewed OSM ways")
    wid = fid.split("-way-")[-1]
    w = evidence["osm_ways"][wid]
    if str(w["id"]) != wid or w["version"] <= 0:
        raise ValueError("wrong source way")
    ring = [w["nodes_geometry"][str(n)][:2] for n in w["nodes"]]
    current = Polygon(ring)
    if not current.is_valid or not current.equals(geom):
        raise ValueError("source way/frozen polygon differs")
    if w["tags"].get("building") in (None, "no", "construction", "ruins"):
        raise ValueError("not a complete mapped building")
    return w


def reviewed_public_record(evidence, c, f, osm_version, tags, snapshot, footprint_sha, maps_sha):
    props = f["properties"]
    exact_address = tags.get("addr:street", "") + ", " + tags.get("addr:housenumber", "")
    if (c["city"] != "msk" or not tags.get("addr:street") or not tags.get("addr:housenumber") or
            props["address"] != exact_address or c["public_anchor_address"] != exact_address or
            props.get("name", "") != tags.get("name", "")):
        raise ValueError("reviewed public exact address/name mismatch")
    documents = evidence["public_fact_documents"]
    def doc(key):
        d = documents[key]
        if (d["licence"] is not None or d["retrieved_at"] != evidence["retrieved_at"] or
                not re.fullmatch(r"[0-9a-f]{64}", d["sha256"]) or not d["url"].startswith("https://") or
                not d["locator"] or not d["review"] or not d["title"]):
            raise ValueError("invalid exact public document provenance")
        return d
    for key in c.get("review_sources", []):
        doc(key)
    claims, seen = [], set()
    precisions = {"architect": "source_architect_label", "purpose": "source_current_building_use",
                  "original_purpose": "source_original_building_use"}
    for entry in c["public_claims"]:
        field, value, precision = entry["field"], entry["value"], entry["precision"]
        if (field not in precisions or precision != precisions[field] or field in seen or not value or
                len(value) > 300 or props.get("reported", {}).get(field, {}).get("value") or props.get(field)):
            raise ValueError("already known or unsupported public fact (including commissioning as construction)")
        seen.add(field)
        d = doc(entry["document"])
        claims.append({"field": field, "value": value, "raw_value": value, "precision": precision,
                       "source": {"title": d["title"], "url": d["url"],
                                  "source_id": f"reviewed-msk/{entry['document']}/{d['sha256']}/{field}",
                                  "match": "mapped physical building", "snapshot": d["retrieved_at"]}})
    if not claims:
        raise ValueError("no independently reviewed observations")
    sid = f["id"].split("-osm-")[-1].replace("-", "/", 1)
    return {"city": "msk", "feature_id": f["id"], "lookup_id": f["id"], "scope": "building",
            "source_id": sid, "source_url": props["source_url"], "source_version": osm_version,
            "osm_name": props.get("name", ""), "osm_address": props["address"], "map_snapshot": snapshot,
            "map_transport_sha256": maps_sha, "footprints_sha256": footprint_sha,
            "geometry_sha256": sha(compact(f["geometry"])), "qid": "", "wikidata_point": None,
            "legacy": None, "identity_review": c["identity_review"], "claims": claims}


def build(evidence_raw):
    evidence = json.loads(evidence_raw)
    if evidence["version"] != 1 or evidence["retrieved_at"] != "2026-12-31":
        raise ValueError("unsupported source evidence")
    records = []
    groups = {}
    candidates = evidence["reviewed_candidates"]
    for c in candidates:
        groups.setdefault(c["city"], []).append(c["feature_id"])
    legacy_raw = (ROOT / "internal/houses/dataset/spb_houses.csv.gz").read_bytes()
    legacy_rows = list(csv.DictReader(io.StringIO(gzip.decompress(legacy_raw).decode())))
    for city, wanted in sorted(groups.items()):
        if city == "spb":
            fs, snapshot, maps_sha, raw_spb = open_spb(wanted)
            footprint_sha = maps_sha
        else:
            fs, snapshot, footprint_sha, maps_sha = open_metro(city, wanted)
        for c in [x for x in candidates if x["city"] == city]:
            f = fs[c["feature_id"]]
            props = f["properties"]
            geom = shape(f["geometry"])
            if not geom.is_valid or geom.geom_type not in ("Polygon", "MultiPolygon") or props["source"] != "OpenStreetMap" or any(props.get(k) for k in ("site_scope", "site_identity", "site_reported")):
                raise ValueError("not a physical building contour")
            source_id = c["feature_id"].split("-osm-")[-1].replace("-", "/", 1)
            if props["source_url"] != OSM + source_id:
                raise ValueError("source ID mismatch")
            field = c["field"]
            if props.get("reported", {}).get(field, {}).get("value"):
                raise ValueError("pack field already known")
            provider = c["provider"]
            osm_version, qid, wd_point = 0, "", None
            if city == "spb":
                if props["source_id"] != source_id:
                    raise ValueError("frozen source ID differs")
                osm_version = props["source_version"]
                tags = props["tags"]
            else:
                way = reviewed_way(evidence, f, geom)
                osm_version, tags = way["version"], way["tags"]
            if osm_version <= 0 or not tags.get("building"):
                raise ValueError("missing version or building tag")
            if provider == "reviewed_public":
                records.append(reviewed_public_record(evidence, c, f, osm_version, tags, snapshot, footprint_sha, maps_sha))
                continue
            lic, lic_url = LEGAL[provider]
            if provider == "wikidata":
                qid = c["qid"]
                item = evidence["wiki_entities"][qid]
                if tags.get("wikidata") != qid or item["id"] != qid or c["source_physical_class"] not in PHYSICAL:
                    raise ValueError("missing direct source identity")
                classes = {value(s).get("id") for s in source_statements(item, "P31")}
                if c["source_physical_class"] not in classes:
                    raise ValueError("not explicit physical Wikidata type")
                wd_point = exact_point(geom, item)
                prop = c["property"]
                if PROPERTY_FIELDS.get(prop) != field:
                    raise ValueError("P571/inception or unsupported property")
                statements = source_statements(item, prop)
                if (len(statements) != 1 or value(statements[0]).get("id") != c["target_qid"] or
                        (c.get("review_sources") and statements[0]["id"].split("$")[0].lower() != qid.lower())):
                    raise ValueError("ambiguous or wrong source claim")
                target = evidence["wiki_entities"][c["target_qid"]]
                text = target["labels"].get("ru", target["labels"].get("en"))["value"]
                revision = item["lastrevid"]
                url, title = WD + qid, "Wikidata"
                claim_id = f"{qid}/rev-{revision}/{prop}/{statements[0]['id']}"
                raw_value = c["target_qid"]
                precision = "source_architectural_style_label" if prop == "P149" else "source_property_label"
            elif provider == "osm" and c["property"] == "start_date" and field == "years":
                # The OSM building-specific key explicitly reports a start or
                # completion date. Do not turn a period or a POI opening into
                # an exact construction year. These two interpretations were
                # individually reviewed against the exact physical contour.
                raw_value = tags["start_date"]
                if re.fullmatch(r"(?:1[0-9]{3}|20[0-2][0-9])", raw_value) and tags["building"] == "apartments":
                    text, precision = raw_value, "source_building_start_year"
                elif raw_value == "late C17" and tags["name"] == "Казначейские палаты":
                    text, precision = "конец XVII в.", "source_building_start_period"
                else:
                    raise ValueError("unreviewed source start-date meaning")
                if (text, precision) != (c["reviewed_value"], c["precision"]):
                    raise ValueError("source date interpretation changed")
                expected_address = tags["addr:street"] + ", " + tags["addr:housenumber"]
                if expected_address != props["address"] or props.get("name", "") != tags.get("name", ""):
                    raise ValueError("exact numbered address/source name mismatch")
                revision = osm_version
                url, title = props["source_url"], "OpenStreetMap"
                claim_id = f"{source_id}/rev-{revision}/start_date"
            else:
                raise ValueError("unsupported source")
            if not text or len(text) > 300:
                raise ValueError("invalid fact value")
            legacy = legacy_binding(c, geom, raw_spb, legacy_rows, wd_point) if city == "spb" else None
            if city == "spb" and (tags.get("addr:housenumber") != "21" or tags.get("addr:street") != "набережная реки Фонтанки"):
                raise ValueError("legacy crosswalk no longer has reviewed exact street/number")
            # Emit only claims tied to the original immutable geometry. Python
            # compact JSON preserves ordinary coordinate lexemes in these
            # inputs; Go's actual map-data regression test checks the digest.
            claim = {"field": field, "value": text, "precision": precision, "raw_value": raw_value,
                     "source":{"title": title,"url":url,"source_id":claim_id,"match":"mapped physical building",
                               "license":lic,"license_url":lic_url,"snapshot":evidence["retrieved_at"]}}
            record = {"city":city,"feature_id":f["id"],"lookup_id":legacy["id"] if legacy else f["id"],
                      "scope":"building","source_id":source_id,"source_url":props["source_url"],"source_version":osm_version,
                      "osm_name":props.get("name",""),"osm_address":props.get("address",""),
                      "map_snapshot":snapshot,"map_transport_sha256":maps_sha,"footprints_sha256":footprint_sha,
                      "geometry_sha256":sha(compact(f["geometry"])),"qid":qid,
                      "wikidata_point":wd_point,"legacy":legacy,"identity_review":c["identity_review"],"claims":[claim]}
            # Additional structured claims use the same exact physical
            # subject and pinned unqualified Wikidata statements. Batch 2
            # also requires the frozen name and complete numbered address
            # to equal current OSM tags, plus independent reviewed sources.
            if city == "msk" and provider == "wikidata":
                if (not c.get("review_sources") or
                        not props.get("name") or props["name"] != tags.get("name") or
                        not tags.get("addr:street") or not tags.get("addr:housenumber") or
                        props.get("address") != tags["addr:street"] + ", " + tags["addr:housenumber"] or
                        not all(u.startswith("https://") for u in c["review_sources"])):
                    raise ValueError("batch 2 exact named/numbered address and review required")
            for extra in c.get("additional_wikidata_claims", []):
                ef, ep, eq = extra["field"], extra["property"], extra["target_qid"]
                if (provider != "wikidata" or city != "msk" or not c.get("review_sources") or
                        PROPERTY_FIELDS.get(ep) != ef or ef in {x["field"] for x in record["claims"]} or
                        props.get("reported", {}).get(ef, {}).get("value") or props.get(ef)):
                    raise ValueError("invalid or already known extra Wikidata field")
                statements = source_statements(item, ep)
                if (len(statements) != 1 or value(statements[0]).get("id") != eq or
                        statements[0]["id"].split("$")[0].lower() != qid.lower()):
                    raise ValueError("extra Wikidata claim not exact subject")
                target = evidence["wiki_entities"][eq]
                et = target["labels"].get("ru", target["labels"].get("en"))["value"]
                if not et or len(et) > 300:
                    raise ValueError("invalid extra Wikidata label")
                record["claims"].append({"field":ef,"value":et,
                    "precision":"source_architectural_style_label" if ep == "P149" else "source_property_label",
                    "raw_value":eq,"source":{"title":"Wikidata","url":WD+qid,
                    "source_id":f"{qid}/rev-{item['lastrevid']}/{ep}/{statements[0]['id']}",
                    "match":"mapped physical building","license":lic,"license_url":lic_url,
                    "snapshot":evidence["retrieved_at"]}})
            # Manually checked, atomized public source observations are
            # appended separately. Their source-licence is intentionally
            # unknown; do not treat an entire public page as open data.
            for ctx in c.get("reviewed_context_claims", []):
                cf = ctx["field"]
                if cf not in ("style", "years", "architect", "purpose") or ctx["licence"] is not None or ctx["retrieved_at"] != evidence["retrieved_at"] or not ctx["review"]:
                    raise ValueError("invalid reviewed contextual observation")
                if props.get("reported", {}).get(cf, {}).get("value"):
                    raise ValueError("context subject field already known in pack")
                if legacy and cf in LEGACY_FIELDS and next(r for r in legacy_rows if r["r_adress"] == legacy["address"] and r["r_name"] == legacy["name"])[LEGACY_FIELDS[cf]]:
                    raise ValueError("context subject legacy field already known")
                record["claims"].append({"field":cf,"value":ctx["value"],"precision":ctx["precision"],"raw_value":ctx["value"],
                    "source":{"title":ctx["title"],"url":ctx["url"],"source_id":ctx["source_id"],
                              "match":"mapped physical building","snapshot":ctx["retrieved_at"]}})
            records.append(record)
    keys=[(r["city"],r["lookup_id"]) for r in records]
    if len(keys)!=len(set(keys)):
        raise ValueError("duplicate lookup identity")
    return {"version":VERSION,"checked_at":evidence["retrieved_at"],"input_sha256":sha(evidence_raw),
            "legacy_csv_gzip_sha256":sha(legacy_raw), "records":sorted(records,key=lambda r:(r["city"],r["lookup_id"]))}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output",type=Path,default=ROOT/"internal/citymap/free_building_overlay_v1.json")
    parser.add_argument("--check",action="store_true",help="byte-compare output without modifying anything")
    args=parser.parse_args()
    data=(HERE/"evidence-v1.json").read_bytes()
    verify(data,(HERE/"SHA256SUMS").read_text().split()[0],"source evidence")
    result=json.dumps(build(data),ensure_ascii=False,indent=2,sort_keys=True)+"\n"
    if args.check:
        if args.output.read_bytes()!=result.encode():
            raise ValueError("overlay does not match replayed inputs")
    else:
        args.output.write_text(result)
    print("reproducible exact overlay",len(json.loads(result)["records"]),"records",sha(result.encode()))


if __name__ == "__main__":
    main()
