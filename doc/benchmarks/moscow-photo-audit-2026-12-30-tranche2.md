# Frozen96 independent manual photo audit, tranche 2

Date 2026-12-30. Exact recovered original [frozen96 fixture](moscow-photo-frozen96.json) hash 874475e6dd29bc816226d3cabb1a85fbe94c7714255bcda9f955f37cb7d44c84 checked after cloud reset. Original row order, eligibility verified against the recovered frozen row identities and previous audit. Skip already audited #1,3,4,6,7,9 and already strict gold #2,5,8. Include wrong candidates when still identity-eligible; next fixed six are #10,11,12,13,14,15, with no substitution or cherry-picking. Ordinary public search, source pages and linked public thumbnails only; no direct provider APIs, downloads to disk, payment, production, cache/import.

| Row | Feature / address | Prior | Decision |
|---|---|---|---|
| 10 | msk-osm-relation-88501 — Сретенка 26/1 | metadata_candidate_visual_pending | unresolved, rear courtyard clipped or older street view |
| 11 | msk-osm-way-44185734 — ул. Балчуг 7, Балчуг-плаза | metadata_candidate_visual_pending | strong CC0 current candidate; main-block scope not proven |
| 12 | msk-osm-way-52475408 — Кузнецкий Мост 17 с2, Палаты Тверского подворья | wrong_building_rejected | wrong building remains rejected |
| 13 | msk-osm-relation-453457 — Красноказарменная 4/1 с1 | unresolved_searched | licensed historical-architecture facade fragment only, unresolved |
| 14 | msk-osm-way-52769675 — Б. Харитоньевский 21 с4, Дворец Юсуповых | metadata_candidate_visual_pending | exact identity but clipped/occluded |
| 15 | msk-osm-relation-3818407 — Академика Королёва 12, АСК-1 | metadata_candidate_building_scope_pending | exact OSM-tagged licensed candidate preview inaccessible; newer partial image |

## Evidence

### 10: Сретенка 26/1
[2025-09-28 Artem Svetlov, CC BY4](https://commons.wikimedia.org/wiki/File:Moscow_Sretenka_Street_26_2025-09_167.jpg), heritage 7740282000, caption Sretenka26 / original Flickr caption Seliverstov Lane1; same corner context. Actual thumbnail is courtyard rear, roof and sides out of frame; frozen polygon has interior courtyard, not proof entire building. [2016-04-11 Gennady Grachev, CC BY2](https://commons.wikimedia.org/wiki/File:Moscow,_Sretenka_Street_26_(30892182892).jpg): source identifies central income house, visually recognizable rounded corner and facade, traffic obscures lower portion and neighboring buildings fill frame. [Official Moscow heritage report](https://www.mos.ru/upload/documents/oiv/akt_sretenka_moya_ulitsa.pdf#page=6) confirms 26/1 as insurance-company income house. No whole target contour verified, no new gold.

### 11: Балчуг-плаза
[2026-09-10 file 01](https://commons.wikimedia.org/wiki/File:Moscow,_Balchug_Plaza,_Sept_2026_01.jpg) and [02](https://commons.wikimedia.org/wiki/File:Moscow,_Balchug_Plaza,_Sept_2026_02.jpg), Retired electrician, own work, CC0 1.0. Actual 01 preview shows distinctive high central colonnaded block and broad low tier along waterfront, 02 diagonal shows adjacent modern building. [Category](https://commons.wikimedia.org/wiki/Category:Balchug_Plaza) Q48949072 matches exact recovered contour tag; address #7 and name unique in serving pack, bounding polygon 37.6260805–37.6271594 lon / 55.7465176–55.7470619 lat. However source category has no coordinates, both source photographs lack camera/subject coordinate binding; [facade contractor](https://naturalstone.ru/projects/corporative/delovoi_tsentr_balchug_plaza/) search index names Balchug7 but source opening inaccessible (not retried); [project supplier](https://artparquet.ru/obekty/balchug-plaza.html) says complex took two buildings №5 and №7. [Developer](https://cmi-development.ru/ru/pub/proekti/balchyg_plaza.html) describes complex around atrium. Thus names and visual facade strongly match, but multi-building extent/whole exact contour unproven. Keep promising current CC0 candidate; no gold or automatic import.

### 12: Палаты Тверского подворья
[Prior CC BY3 file](https://commons.wikimedia.org/wiki/File:Moscow,_Kuznetsky_Most_Street_17_(90).jpg) by karel291, 2012-01-22, explicitly describes photographing the new office replacement of destroyed Tver courtyard buildings, not the older chambers within the block. [Exact heritage card](https://mosculture.ru/object/palaty-tverskogo-podvorya-xvii-v/) names 17с2; other pages describe/depict precisely this historical structure, but no independent reusable-photo license/author/verified image source. Original wrong building rejection retained, no gold.

### 13: Красноказарменная 4/1 с1
[Exact heritage photograph](https://commons.wikimedia.org/wiki/File:Moscow,_Krasnokazarmennaya_4-1_-_3rd_Cadet_Corps_building_(1).jpg), Digr, CC BY-SA4, 2017-09-10, heritage ID7710346001; [heritage category](https://commons.wikimedia.org/wiki/Category:Lefortovskie_barracks) Q4260384 matches frozen record. Preview depicts historic facade fragment, cropped at side; no full contour proof. No further current-site inquiry, no gold.

### 14: Дворец Юсуповых
[2024-04-23 courtyard view](https://commons.wikimedia.org/wiki/File:Палаты_Волкова_—_Юсуповых,_вид_со_двора.jpg), MikhailViesel, CC BY4, actual scene framed through railing and cut off, partial palace. [Category](https://commons.wikimedia.org/wiki/Category:Volkov-Yusupov_Palace_(Moscow)) Q19915824 exact OSM; [official Moscow heritage](https://www.mos.ru/upload/documents/files/8632/MosNas1_2025Spv11.pdf#page=23) address 21с4. Other previews including August2024 and 0092696 heavily occluded or clipped. Courtyard alternate thumbnail failed; no retry/bypass. No whole facade gold.

### 15: Телецентр «Останкино» АСК-1
[New exact OSM-tagged file OTC-1](https://commons.wikimedia.org/wiki/File:OTC-1.jpg), Dzasohovich, CC BY-SA4, 2018-09-15, source explicitly links OSM Relation3818407, matches exact frozen relation; file source SHA1 5742f0f2ec509737b1b12e656a6ea1cf1b72256d. Public preview unavailable in search tool; no retry or bypass. Dated historical-current candidate, not visually verified. [2022 FingerWiki CC BY-SA4](https://commons.wikimedia.org/wiki/File:Ostankino_Technical_Center_(Television_Center),_Moscow.jpg) public thumbnail vertical view clipped on both sides, not entire main building contour. [2010 prior image](https://commons.wikimedia.org/wiki/File:TVcenter_in_Ostankino.jpg) broad technical-center caption without per-building certainty. Exact address shared by two serving-pack relations; avoid projecting site-specific facts or photo onto other building. No gold.

## Outcome

Tranche 2: +0 strict current; +0 strict historic; +0 strict generation-eligible. Three rows yielded stronger candidate metadata; #11 strongest current public CC0 candidate but strict building scope remains unproven. Global manual audit totals unchanged from tranche 1: 3 current appearance of 96 (2 generation eligible, 1 display-only), 2 historic of 96 (one prior historic gold and one display-only), denominator96 fixed. Manual evidence is not algorithm coverage or goal achievement. No new provider calls or imported data.
