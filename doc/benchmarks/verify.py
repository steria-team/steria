from pathlib import Path
import hashlib, json, collections, re

base = Path(__file__).resolve().parent
files = {
    "moscow-photo-frozen96.json": "874475e6dd29bc816226d3cabb1a85fbe94c7714255bcda9f955f37cb7d44c84",
    "../samui-benchmark-candidates.json": "1ff3590871c3ed1052f8c050f5022770f4dfd25f915871226df92fdab57b1994",
    "moscow-photo-next-sources.md": "6e822b8688ffc48e2c6c75479e684110bba3e5a8fba423d40d390f8a0124ae18",
}
for f, want in files.items():
    raw = (base / f).read_bytes()
    assert hashlib.sha256(raw).hexdigest() == want, f
m = json.loads((base / "moscow-photo-frozen96.json").read_bytes())
s = json.loads((base / "../samui-benchmark-candidates.json").read_bytes())
rows = m["rows"]
assert len(rows) == len({r["id"] for r in rows}) == 96
assert len(s) == len({r["feature_id"] for r in s}) == 80
assert sum(m["stratum_population"].values()) == 290204
assert collections.Counter(r["stratum"] for r in rows) == collections.Counter(m["quota"])
for group in m["quota"]:
    ranks = [r["rank"] for r in rows if r["stratum"] == group]
    assert ranks == sorted(ranks)
assert all(
    re.fullmatch(r"msk-osm-(way|relation)-[0-9]+", r["id"])
    and r["rank"] == hashlib.sha256((m["sample_version"] + "|" + r["id"]).encode()).hexdigest()
    and r["geometry"]["type"] in ("Polygon", "MultiPolygon")
    for r in rows
)
assert collections.Counter(r["stratum"] for r in s) == {
    "hotel": 15, "temple": 10, "food": 12, "shops": 10, "other_public": 8,
    "rejected_control": 12, "unidentified_control": 12, "reported_regression": 1,
}
assert collections.Counter(r["current_osm_decision"] for r in s) == {
    "accepted": 55, "rejected": 12, "none": 12, "review_reported": 1,
}
assert all(
    re.fullmatch(r"samui-osm-(way|relation)-[0-9]+", r["feature_id"])
    and (not r.get("osm_source_url") or r["osm_source_url"].startswith("https://www.openstreetmap.org/"))
    for r in s
)
print("Frozen benchmark integrity OK: Moscow96, Samui80, source protocol hash; no search performed.")
