# Bangkok historical river core — offline dataset
Scope: five exact OSM district relations (admin_level=6), not all Bangkok:
92053 Phra Nakhon; 92056 Samphanthawong; 92061 Bang Rak; 3147280 Khlong San; 2939953 Bangkok Yai. Source snapshot Dec 26 2026 00:00 UTC from BBBike; downloaded Dec 30, local MD5 af39e66be7462cd5b6389858283f8f48 matches published checksum. Raw file excluded by .gitignore. No Google Maps data, no paid APIs.
Source: https://download.bbbike.org/osm/bbbike/Bangkok/ — PBF 43,696,284 bytes.
License: ODbL 1.0, https://opendatacommons.org/licenses/odbl/1-0/; attribution © OpenStreetMap contributors, https://www.openstreetmap.org/copyright; extract processed by BBBike. The generated OSM derivative remains ODbL; retain source and notices on distribution.
## Reproduce offline
Python 3.12, osmium 4.4.0 + shapely 2.2.0. With dependencies installed (pip install -r requirements.txt):
1. Place the frozen PBF under raw/Bangkok.osm.pbf; verify publisher MD5.
2. python extract_mask.py raw/Bangkok.osm.pbf out/bangkok-mask.geojson
3. python import_buildings.py --region bangkok --pbf raw/Bangkok.osm.pbf --mask out/bangkok-mask.geojson --output out/bangkok.geojson.gz --source-url https://download.bbbike.org/osm/bbbike/Bangkok/Bangkok.osm.pbf --snapshot 2026-12-26
4. python import_osm_enrichment.py --pbf raw/Bangkok.osm.pbf --mask out/bangkok-mask.geojson --buildings out/bangkok.geojson.gz --output out/bangkok-osm-enrichment.json
5. python make_cards.py
6. python validate.py > out/qa.json
7. cd out && sha256sum -c SHA256SUMS
## Semantics
20,803 valid, unique OSM footprints. Representative point determines district; retain whole building shape including 17 features partially outside mask. Masks assembled from valid complete OSM relations with no overlapping interiors, all strictly inside PBF header envelope. Completeness against ground truth not known. No Overture/ML infill in this release.
1,386 source-name public building labels and 3,853 features with at least one address component (not necessarily full civic address; 2,292 carry housenumber). The labels describe OSM objects and may include tenants; do not assert owner/building identity. No name/address/wiki fields for private or untyped building geometry. Unverified OSM historic date and architect fields excluded from footprint output.
Sidecar follows Samui schema v1; city bangkok, mask id osm:bangkok:historic-river-core. Separate 2,329 named public POI nodes, 1,385 named public building metadata records, 427 ambiguity blocked footprints. No contact/owner fields. Node POIs only; ways/relation POIs not counted, and public POI area/footprint overlap is not inferred as identity. Multilingual fields store explicit OSM Thai and English tags, no translations invented. Address components on public establishments only.
Cards (10) are separate attributed factual annotations; scope building/site/organization, never automatically convert site-founding date to building construction date. They are not a confirmed list of official national heritage designations. No photos, copied source narratives, or claims of access. Source URLs accompany each fact. Landmark mappings use existing named OSM feature and matching Wikidata tag, not image scraping.
QA validates every feature geometry, source uniqueness, district containment, source hash agreement, private-tag suppression, POI scope and card links. No deployment or paid calls. No changes to SPb/Samui or backend.
