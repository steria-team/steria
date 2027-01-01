# Samui: public-place address evidence (2027-01-01)

No publicly downloadable building-address register was found. The [municipal
report](https://data.go.th/dataset/abda087c-cdbe-4e93-9be7-1ffb2e64dcca/resource/9bfa0f0d-9700-4628-a46e-051b88ca26dd/download/66.pdf)
reports 88,656 registered objects/house numbers (March 2023), not 88,656
verified buildings or accessible address records. Its linked private tables
returned 401; no bypass attempted. The Overture addresses theme returned 0
rows intersecting the island bounds.

The [Overture Maps Places 2026-12-16.0 release](https://docs.overturemaps.org/blog/2026/12/16/release-notes/)
(S3 public bucket overturemaps-us-west-2/release/2026-12-16.0/theme=places/type=place/part-00012-f053aff0-1e3d-5802-b17e-c77ff8b7145b-c000.zstd.parquet
row groups 124,125; select only ID, names, addresses, geometry, source IDs,
confidence and category) had 11,594 points within island mask. Review used
frozen OSM data 2026-12-29T21:22:51Z, footprints SHA256
4452a5371bfffea15ec6fa7dc4c4dcdf2cf1497e3d41d43bafb1b702b10e27f2.
There were 4,120 numbered address candidates, 1,517 after confidence,
address-quality and duplicate gates; 229 unique point-inside-polygon and
15 near/name matches. Screen same public place name against named contour
or unique OSM POI anchor inside contour, maximum location separation 35m
and near contour distance 25m. Require one match per footprint; discard
already known raw addresses. Of 22 proposals, 13 accepted after reviewing
actual OSMDetail decisions (6 inside, 7 near, 6 named contour, 7 named POI).
Five ambiguous public POI attachments, one conflicting Le Fournil number,
one chain/near fuel-site 7-Eleven, one uncertain McDonald's and one malformed
Seventy Fahrenheit address excluded. Exact row IDs, OSM versions, geometry
hash, source GERS, and literal source addresses are in samui_site_addresses_data.go.
The dataset-derived candidate export SHA256 is
11c46588114f7b409711b7bea6f5bac6bf5d6de33f95aa438d960bf2f11bb878.

Attribution: Overture Maps Foundation Places, CDLA-Permissive-2.0
(https://cdla.dev/permissive-2-0/); contributing providers Meta, Uberall,
AllThePlaces (CC0). OSM contributors, ODbL-1.0; all bindings are to the
existing frozen OSM pack. GERS ID and release/license link appear in
reliability details. No contact or private residence data copied, no paid search.

Stay Inn, Shell, Tops Daily and Wild Tribe official sites corroborate
place-level addresses but not roof ownership. Sea Wrap is a restaurant
within a resort; Villa Kalyana contains multiple pavilions. Never treat
venue/complex mail address as an individual roof address.

All 13 observations remain source-reported, not verified, display-only
site_info.address, visible only in expanded UI mode. They never change
building address, name, year, search aliases, photo matching, generation,
paid lookup eligibility, map/catalog classification, or journal contents.
Physical address coverage does not increase; this is a small additional
site-level evidence set on the 9,463-footprint map. No inference of missing
administrative divisions or postal codes. Any stale snapshot, geometry,
version, name, POI decision or conflicting existing site identity removes
the attachment. New snapshots require fresh review.
