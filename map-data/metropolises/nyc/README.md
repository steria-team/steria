# Manhattan, NYC Open Data v1 (2026-12-31)

The first NYC city pack covers current physical buildings in Manhattan only, not all five boroughs and not a complete inventory of historical facts. The NYC Open Data sources are [OTI Building Footprints](https://data.cityofnewyork.us/d/5zhs-2jue) (revision 2026-12-29), [LPC Individual Landmark and Historic District Building Database](https://data.cityofnewyork.us/d/gpmc-yuvp) (revision 2026-12-03), and [OTI AddressPoint](https://data.cityofnewyork.us/d/uf93-f8nk) (revision 2026-07-07). Cite these agencies, dataset URLs and revision dates under [NYC Open Data Terms of Use](https://data.cityofnewyork.us/stories/s/Terms-of-Use/k9k7-3cje). Changes: independently filter for Manhattan/current physical building codes, join exact identifiers and polygons and normalize street names for search. No implication of agency endorsement. No photos are included.

45,014 physical footprints, 42,178 exact current addressed buildings, and 10,044 LPC matches (68.73% of 14,614 Manhattan records, 22.31% of mapped buildings). The architect/builder field is populated for 8,075 (571 explicitly contain `builder`), date text/period for 9,940 (3,734 exact single years), style for 8,509, original use for 9,985. Missing values stay missing, uncertain dates stay uncertain, and LPC original or secondary use is not a claim about current use. Historical designation addresses are retained separately from the registered address; multiple current aliases are not merged across buildings. Facts are `source_reported`, never independently verified. OTI name may be stale.

## Join and identity audit

Use a unique true BIN on both sides (excluding all-zero unknown and second-digit 9 temporary tax-lot identifiers per [NYC PAD guide p. 8](https://www.nyc.gov/assets/planning/download/pdf/data-maps/open-data/padgui.pdf#page=8)), matching true BBL, polygon IoU ≥ 0.75 and no competing geometry occupying ≥ 15% of LPC footprint. Exclude nonbuilding, materially changed, duplicate/missing BIN, BBL mismatch, ambiguous spatial and changed/invalid records. If LPC BIN is absent or dummy, try exact unique OTI address within both footprints, matching BBL, IoU ≥ 0.90 and no competitor; no extra reliable link in this snapshot. See `import-report.json` for full rejects and source page checksums. The `sample30.csv` preserves the random audit cohort (20261231 seed, sorted by OTI ID before sampling), paired geometry overlap and point containment measurements; the earlier owner report separately records 30/30 identity matches, 27 with address points and 3 independently checked against official documentation and separate contours. This is an identity audit, not proof that every underlying history fact is correct. It is not an independently validated full-catalog accuracy or 80% enrichment metric.

## Reproducible offline build

Using Python 3.12 / Shapely 2.2.0 and Go 1.25+ on a Linux builder, from repository root:

```sh
python -m pip install 'shapely==2.2.0'
python map-data/metropolises/nyc/fetch_nyc.py --out /tmp/nyc-source
python map-data/metropolises/nyc/import_nyc.py --snapshot-dir /tmp/nyc-source \
    --output /tmp/nyc.geojson.gz --report /tmp/nyc-report.json
cmp map-data/metropolises/nyc/import-report.json /tmp/nyc-report.json
go run ./cmd/citypack -city nyc -input /tmp/nyc.geojson.gz -out /tmp/nyc-packs \
    -snapshot 2026-12-31T03:32:00Z
go run ./cmd/architectindex -city nyc -packs /tmp/nyc-packs -out map-data/nyc-architects.json
sh map-data/package_metropolis.sh nyc /tmp/nyc-packs map-data
```

`fetch_nyc.py` stops on revision changes rather than substituting a newer snapshot for the pinned one. The original 25 ordered public JSON pages plus three dataset metadata files are preserved in an external private owner archive `Steria_NYC_Open_Data_2026-12-31_pinned.tar.gz` (SHA-256 `064a1176d55048eaf63ff265fe5915a7ac584b9570fe054d284fb41639ab9841`); extract into the snapshot directory if the portal revision changes. For future snapshots, preserve the original public rows outside Git; `import_nyc.py` verifies both count and SHA-256 for all three concatenated source-page sequences. A changed upstream dataset requires a reviewed replacement import, not silently changing pins. The checked-in transport consists of 1 MiB parts; Docker verifies its archive SHA then the disk pack verifies individual binary files against its manifest. The compressed transport is about 35.1 MB and expanded index about 43.9 MB. The server serves indexed records with bounded viewport size and three concurrent disk query slots rather than reading the catalog into heap. Full test verifies every imported record and all cited source counts, with steady heap delta about 0.58 MB locally. `MAP_NYC_ENABLED=false` hides only NYC; `MAP_NYC_PAID_DRAWINGS_ENABLED` defaults to false. Photo discovery is explicit, Commons-only and exact current building/address; no implicit paid calls. Existing city data and legacy Petersburg API are not changed.
