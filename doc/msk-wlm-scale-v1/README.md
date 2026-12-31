# Central Moscow free photo-discovery scale audit (nonholdout, research-only)

This is the next separately measured experiment after the DEV30 WLM draft. No product publishing, media downloading, paid operations, file-level rights acceptance, display eligibility, or generation eligibility is granted by this research. The 70 frozen holdout feature IDs are removed before matching building metadata. Geometry of all physical outlines is used strictly to check unique containment, without inspection or publication of held-out source outcomes.

## Frame, sources and results

- Frozen frame population: 9,594 physical contours inside the pinned inner Garden Ring, selected by application bbox midpoint; 9,524 **nonholdout** = 9,594 − 70. Thus the 9,524 denominator reported in the other investigation is reconciled without changing the frozen frame.
- Exact pack, original snapshot 2026-12-29T00:11:00Z: transport `aa90d2acfa5345c787a18a53b40a37ee6d9744373a45a304f03ce58a115e7475`; footprints `731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade`; 290,204 physical outlines; all manifest file sizes and hashes verified. ODbL 1.0, © OpenStreetMap contributors, © how-old-is-this.house, 2024.
- WLM metadata: dated public Russian Wikivoyage dump, CC BY-SA 4.0, exact SHA256 `55e6a17c989acec42f4cb0f714232d675e7e011449e4a8649062f570d44c10e9`, official source and checksum in [DEV provenance](../msk-wlm-dev-pointer-v1/README.md). Exact normalized typed address, precise point inside **one** physical contour citywide, architectural building scope, reject multiple identities, duplicate file names and unsafe title syntax. 79 source pages / 7,743 templates; 2,045 exact-address matching building IDs; 1,625 strict source/geometry review candidates (1,217 concrete safe File title pointers, 408 category-only pointers), not confirmed photos.
- Wikidata CC0 metadata: official geospatial SPARQL service, 2026-12-31. First query gave valid JSON zero bindings; optional precision join and documented corner syntax corrected that. Corrected metadata 11,447 rows / 7,020 distinct QIDs; separate precision-only query 7,056 coordinate statements for 7,020 QIDs; no further queries or media. Source SHA256 values and exact query texts linked in [aggregate.json](aggregate.json). Raw query responses are retained locally as source snapshots and not added to this branch, because their broad geographical queries include unlinked public metadata beyond the nonholdout frame.
- WD matching: 4,957 source QIDs with coordinates within inner ring, not buildings; precise coordinate statement required (≤1e-5 degree and conservative two-axis uncertainty radius inside target polygon), physically scoped class or independently exact WLM ID/QID corroboration, deny explicit nonbuilding/ensemble classes and conflicting typed addresses, require a globally exclusive containing footprint, reject multiple QIDs assigned to one building. Result 1,777 unique review buildings: 1,236 exact WLM ID/QID crosswalk, 2 exact typed address, 539 coordinate-only human-review candidates. 1,324 have syntactically safe File pointer(s) (876 WLM corroborated, 2 typed address, 446 coordinate-only); 401 incremental file-pointer buildings vs WLM+HOITH.
- Union WLM+WD+HOITH metadata: **2,236 / 9,524 (23.48%) any candidate pointer**, **1,757 / 9,524 (18.45%) concrete file pointers**, not photo recall. HOITH itself 324 points. The user's external estimate ~21% availability is broadly plausible as pointer count, not independently verified photo coverage. Strict literal Russian filename includes correct full street type, house number, typed corpus for 72 WLM candidates; 40 extra filename street-name/house/corpus matches omit street type; no English/transliteration claim and no equivalence to external 258 without a shared exact rule.
- Product-reviewed **queue input only**: 1,214 unique WLM concrete File pointers (after rejecting 3 explicitly facade-only records), 407 separate category-only count (one known valuable-facade-only category excluded). Priority 72 exact filename/address, 1,142 exact WLM/address/point. File-level license, author, capture date, exterior identity and current condition remain unverified; all records are display_allowed=false / generation_allowed=false. This is not a claim 1,214 photos are available. Build output SHA256 `86eae93105b6848ca8fc9704f67e9479d2a22cd5b5d70d4bc81e4c2f431a2b95`, 821,279 bytes. The product agent manages integration in a separate owner-only review queue; this branch is reproducibility documentation only.
- Verified new photos **0**. Existing previously reviewed dated display-only photo pins remain separate. No automatic acceptance or publication, no visitor photo additions, no bulk approvals. Exact source file review must happen only after legitimate Commons backoff, per-file rights and owner action; current condition and AI generation are separate.

## Reproduce locally, no network in the scripts

Use the previously checksum-verified inputs in a disposable workspace, Python 3.11+. Do not invoke the live query files during offline reproduction. If an input is not available, obtain the already-authorized exact saved artifact when possible; never bypass provider rate or access controls, or rerun the heldout benchmark during tuning.

Required:
1. `ruwikivoyage-20261201-pages-articles.xml.bz2` exact source checksum above.
2. `msk.pack.tar.gz` exact concatenation of the 97 pinned parts of repo commit `f4bd9117e99982a168d9ad3bae1aa3630645c64e` under map-data, exact checksum above; no app runtime uses this script.
3. `msk-hoith-photo-candidates.json` from the same pinned commit, SHA256 `3ff23d0b98b5a373f4314a7199e06d4b1f66798578f33f5bdf41d16844bc6bc7`.
4. frozen manifest `doc/msk-garden-ring-cohort-100-v1.json` at commit `8a1db7b8d4976b90ff45a0a99725b589cd1cac1a`; construct the frame spec locally: use boundary_inner, sample IDs 31–100 solely as exclusions, IDs 1–30 for separation check, expected population and source hashes. No heldout data projection.
5. saved `wikidata-central-v2.json` and `wikidata-central-precision.json` exact source hashes in aggregate.json.

```sh
# From repository root with the preserved exact local input files staged in WORK:
WORK=/path/to/disposable/wlm-review
git show 8a1db7b8d4976b90ff45a0a99725b589cd1cac1a:doc/msk-garden-ring-cohort-100-v1.json |
python -c 'import json,sys; j=json.load(sys.stdin); print(json.dumps({"protocol_version":j["protocol_version"],"boundary":j["boundary_inner"],"holdout_exclusion_ids":[x["id"] for x in j["sample"][30:]],"dev_ids":[x["id"] for x in j["sample"][:30]],"population_n":j["population_n"],"footprints_sha256":j["footprints_sha256"],"pack_transport_sha256":j["pack_transport_sha256"]}))' > "$WORK/frame-spec.json"
cp doc/msk-wlm-scale-v1/*.py "$WORK/"
cd "$WORK"
python scale_wlm.py > wlm-scale-candidates-draft.json
python filename_address_audit.py
python wd_match.py > wd-match-v1-draft.json
python make_wlm_review_sidecar.py > msk-wlm-photo-review-v1.json
python rank_wlm_review_sidecar.py > msk-wlm-photo-review-v1-final.json
sha256sum wlm-scale-candidates-draft.json wd-match-v1-draft.json msk-wlm-photo-review-v1-final.json
```

The WLM and WD scripts contain typed address parser regression assertions, checksum assertions, exact frame/holdout arithmetic, unique global containment and source scope checks. Product record ID/digest and stable source revision link are deterministic; all flags fail closed. Aggregate counts are provided instead of raw broad WD snapshots or individual heldout outcomes on this docs branch.

## Other free sources, bounded checks (not coverage claims)

- Original raw OSM tagging snapshot is not available in the current authorized workspace; the packed map retains geometry and selected facts, not all raw tag metadata. One public Overpass one-off research request (not application access) used the exact frozen bbox 55.7296989,37.5826176,55.7736393,37.6576159 and tag-bearing building ways/relations, queried `image|wikimedia_commons|wikidata|mapillary|panoramax|building:levels|building:use|building:material|height|roof:shape|roof:material|start_date|architect`, subtracting all 70 heldout IDs server-side. It returned HTTP503; no raw response, no retry, no proxy/alternate instance. Coverage unknown, not zero. Stop this endpoint. Any future published original ODbL extract must be joined by unchanged stable feature and exact geometry, with verified source timestamp. No external linked media retrieval.
- Official Panoramax STAC `https://api.panoramax.xyz/api/search?bbox=37.5826176,55.7296989,37.6576159,55.7736393&limit=1`: single metadata item, exact camera point inside frozen ring, CC BY-SA 4.0, capture date 2019-08-31; SHA256 `cee276cfe74cfc94ecd7b946b54da1cfb004e28d846dc5907b5b81c21880f1a4`. No building association, no media. Existence of imagery confirmed; coverage/currentness unknown; no second query. Official bulk GeoParquet, not API crawling, is next coverage method only under separate scope approval and per-image policy.
- Mapillary public viewer opened with document HTTP200 but map did not load (spinner); 0/6 intended subjects testable, not absence. Independent dated licensed Commons-transferred frame proves source presence within Garden Ring but not coverage. No developer signup/token or account action. Any later direct API use requires approved terms/token setup and display policy review.

No product version or runtime behavior is changed by this docs branch.
