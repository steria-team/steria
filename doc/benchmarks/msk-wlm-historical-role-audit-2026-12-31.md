# Moscow Garden Ring: offline historical-designation research (2026-12-31)

Research only. **No production facts, no current use, no original/as-built use, no photo rights, no paid calls.** No version bump. The 70 original holdout identities remain excluded. This is not a 90% evaluation.

## Inputs

- Frozen inner Garden Ring physical population 9,594; nonholdout 9,524 after excluding ranks 31–100. No change to the cohort, its baseline, or the 96 independent sample.
- Shared WLM exact crosswalk: 1,625 uniquely assigned physical candidates with typed exact address, precise point strictly within one global frozen physical polygon, and one heritage record per contour. Map pack SHA-256 `aa90d2acfa5345c787a18a53b40a37ee6d9744373a45a304f03ce58a115e7475`. Matcher SHA `559de3dd50aeb9f5e2f3aa5aeeaf4400b35b1418a1020af499ad3775733de2f2`, output SHA `788cd257b6c781e4469d4806daf4fb6ee84a4db9a83fce943d8b10141ef15048`.
- Russian Wikivoyage WLM December 1 dump [source](https://dumps.wikimedia.org/ruwikivoyage/20261201/ruwikivoyage-20261201-pages-articles.xml.bz2), SHA `55e6a17c989acec42f4cb0f714232d675e7e011449e4a8649062f570d44c10e9`. Russian Wikivoyage contributors, [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/); each source record has an exact page revision and heritage ID. Matching map data ODbL 1.0, © OpenStreetMap contributors, © how-old-is-this.house, 2024. Do not copy photos or descriptions; generated review metadata retains attribution and separate license.
- Existing frozen pack had no known original-purpose fields in the central frame; three immutable free overlay records already containing original purpose are excluded. Dynamic job outputs were not read, so this is an immutable baseline eligibility count, not a current production gain.

## Results

| Stage | Count |
|---|---:|
| All geometry- and address-matched WLM review pointers | 1,625 |
| Historical role candidates (distinct exact physical IDs) | 560 |
| Narrow designation group | 359 |
| Expanded designation group | 201 |
| Rejected due complex membership | 749 |
| Rejected fragment/whole-complex/ambiguous scope title | 132 |
| No explicit role | 184 |
| Existing immutable original-purpose overlaps | 0 |
| Independently confirmed original/as-built purpose from title alone | 0 |
| Verified photos, production imports or paid requests | 0 |

Narrow: 285 income houses, 33 churches, 23 mansions, 3 temples, 3 hotels, 9 commercial houses, one each school, college and printing house. Expanded: 195 residential houses, 2 almshouses, 2 cinemas, 1 communal house, 1 institute. `560 / 9,524 = 5.88%` candidate coverage of nonholdout frame, not verified facts.

Initial random audit found an explicitly facade-only designation, so the gate was tightened **before** a second deterministic audit. Second audit: 30 distinct candidates, rank by SHA256(`steria-wlm-role-audit-v2|<id>`). All 30 mapped to literal historic designation rather than invented type; not independent confirmation. Two clear examples demonstrate historical sequence is not original purpose: a residential house later designated income house, and income house on older monastery cells. Never infer which use was as-built, nor present use, from designation. No history date, architect, or photo added.

Examples from the audit:
- [income house designation, revision 775254](https://ru.wikivoyage.org/wiki/Special:PermanentLink/775254), Климентовский переулок, 6 (heritage 7731425000, mapped way 81371401).
- [residential house designation, rev 777811](https://ru.wikivoyage.org/wiki/Special:PermanentLink/777811), Голиковский переулок, 10 строение 1 (7740784000, way 53551294).
- [multiple historical functions, rev 784607](https://ru.wikivoyage.org/wiki/Special:PermanentLink/784607), Лубянский проезд, 25 строение 1 (7740766000, way 45107168): do not treat later income-house use as initial construction purpose.
- [older cells beneath later income house, rev 783876](https://ru.wikivoyage.org/wiki/Special:PermanentLink/783876), Большая Дмитровка, 5/6 строение 3 (7720003000, relation 2669542): no as-built inference.

## Reproduce

On the pinned source working directory from the independent WLM scale matcher (no network needed):

```sh
python map-data/metropolises/moscow/scripts/audit_wlm_historical_roles.py --workdir /path/to/pinned-wlm-workspace
```

Optional `--out` writes a separately attributed review-only JSON, not a deployable overlay. Canonical raw candidate dictionary SHA-256 `c4e38e1b37caf4ad28f2911fe85a9968d5801f0d48db018a3875fca041f3e2fb`. Inputs are immutable, and 11 explicit role-parser tests run before extraction. Exact revision, typed address and source point are rechecked against prior crosswalk.

## Product gate

If a later independently reviewed result is approved, surface an explicitly named historical-role/source-reported claim in expanded mode, **not** existing `original_purpose` or current `purpose`. Duplicate/conflicting/site/ensemble/partial geometry candidates fail closed. Keep source-reported unverified distinct from independently confirmed useful facts; evaluate precision and recall separately on a genuinely independent sample. No automatic production import, no changes to held-out cases, no paid search, no runtime fetching.
