# Moscow WLM development-only photo-pointer research (draft)

**Not production data.** No automatic attachment, display, generation, architectural facts or provider requests are enabled by this document. The 70 held-out ranks were not queried, joined or inspected. The 30 development outcomes are in the attributed JSON. A pointer is not proof of photo availability, exterior identity, current appearance or rights.

## Source and result

Public Wikimedia data dump, Russian Wikivoyage, dated 2026-12-01, completed 21:42 UTC:
- `https://dumps.wikimedia.org/ruwikivoyage/20261201/ruwikivoyage-20261201-pages-articles.xml.bz2`
- 31,159,184 bytes; published SHA-1 `2621a0f8396db092a9f8f4b39a1ccc45fde42011` independently verified against the official sha1sums file.
- SHA-256 `55e6a17c989acec42f4cb0f714232d675e7e011449e4a8649062f570d44c10e9`.
- Wikimedia developer app guidance: <https://foundation.wikimedia.org/wiki/Legal:Wikimedia_Developer_App_Guidelines>.
- Source metadata attribution: Russian Wikivoyage contributors and WLM Russia monument lists; CC BY-SA 4.0 (<https://creativecommons.org/licenses/by-sa/4.0/>). Each result links the exact source revision. Changes are normalization, matching, and scope/geometry diagnostics; no narrative text or photo bytes are copied. The base map geometry remains independently ODbL 1.0 (© OpenStreetMap contributors, © how-old-is-this.house 2024); no geometry is redistributed here.

79 canonical Central district pages, 7,743 monument templates. Of the frozen 30 dev buildings (24 addressed), seven exact normalized address rows matched across nine records. Five distinct building-scope candidate rows have a precise coordinates **inside their intended dev geometry**. Full-pack physical exclusivity still must be validated; the script intentionally does not assert global uniqueness. Rank24's point is 35.34m outside its intended polygon; rank28's point is 0.62m outside and remains manual-only. Rank22 has a same-address fence and park, rejected. Rank17's list photo is monastery territory, not an exact facade. Rank19 is obstructed/ambiguous; ranks20 and22 already have independently reviewed dated-display photos; rank23 has a plausible exact-title candidate but no new rights/visual approval. Rank28 has independently corroborated typed address and dated CC BY-SA4 file metadata, but live visual review stopped on HTTP429. **New fully verified photo count: 0.** No further live Wikimedia requests after 429; no paid calls.

## Reproduce offline

Use Python 3.11+ in a disposable working directory, not the backend runtime. Acquire the official archive once with its checksum, in accordance with the public dump service and current rate/access policies. The extractor performs *no network access*. Starting from the existing frozen manifest at commit `8a1db7b8d4976b90ff45a0a99725b589cd1cac1a` (`doc/msk-garden-ring-cohort-100-v1.json`), make the DEV-only projection before processing.

```sh
# Example: from the repo root; set this to your disposable work directory
WORK=/path/to/disposable/wlm-review
mkdir -p "$WORK"
git show 8a1db7b8d4976b90ff45a0a99725b589cd1cac1a:doc/msk-garden-ring-cohort-100-v1.json |
  python -c 'import json,sys; s=json.load(sys.stdin)["sample"][:30]; assert [x["rank"] for x in s]==list(range(1,31)); print(json.dumps([{k:x[k] for k in ("rank","id","address","geometry","lat","lon")} for x in s],ensure_ascii=False))' > "$WORK/dev30.json"
cp doc/msk-wlm-dev-pointer-v1/{extract_wlm_dev.py,draft_pointer_index.py} "$WORK/"
# Place previously verified archive in WORK. No API calls occur in either script.
cd "$WORK"
python extract_wlm_dev.py > dev-match-strict.json
python draft_pointer_index.py > wlm-dev-pointer-index-v1-draft.json
sha256sum wlm-dev-pointer-index-v1-draft.json
```

Expected artifact SHA-256: `daef4e5884505a829555ab95b92629212f6b6802a34cf4730fe28a903ad4c3d4`. The extractor has strict typed-address normalization tests and asserts the source checksum. It preserves exact address, typed corpus, building scope, coordinates, source IDs, page revision and candidate pointers. Replays must fail closed on malformed/ambiguous address, exact coordinate outside geometry, multiple in-geometry identities, and scope mismatch. The current output is a **review candidate index** for DEV only; further independent photo license/exterior and global physical uniqueness checks are required before any actual production import. A future holdout study requires separate authorization and a frozen algorithm; do not use the held-out source matches to tune this one.

No application configuration, API, server/client version or release is changed.

## Independent full physical-pack geometry check

Subsequent read-only validation by an independent agent verified the frozen transport SHA-256 `aa90d2acfa5345c787a18a53b40a37ee6d9744373a45a304f03ce58a115e7475` plus each data-shard digest in the manifest. Bbox preselection and strict polygon interior (holes excluded) over all **290,204** physical outlines found exactly one containing outline for each of the five intended candidate points: ranks 17, 19, 20, 22 and 23 match their sampled stable IDs uniquely. Rank 28's point is in no physical outline. Rank 24's point is inside **different** outline `msk-osm-relation-14277905` exclusively, not sampled `msk-osm-relation-14277896`; the candidate assignment is rejected. This is a geometry-only verification, not new photo proof. It did not fetch third-party sources or inspect held-out source outcomes. The original JSON and script are left byte-identical to the first dated draft; their pre-check caveat is superseded by this independently reported geometry result only. No eligibility change.
