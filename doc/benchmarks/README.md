# Frozen benchmark fixtures (not golden truth)

- `moscow-photo-frozen96.json`: exact original 160072 bytes SHA256
  `874475e6dd29bc816226d3cabb1a85fbe94c7714255bcda9f955f37cb7d44c84`.
  Version `steria-msk-photo-v1-2026-12-30`; ranks SHA256(version+"|"+ID),
  ascending within strata. Population/quota: landmark 2208/16, residential
  56224/16, industrial14944/12, public18777/12, other addressed64297/12,
  named/no-address1482/8, unnamed/no-address132272/20; original 290204
  footprints. Source © OpenStreetMap contributors, extract Geofabrik,
  [ODbL1.0](https://www.openstreetmap.org/copyright); snapshot
  2026-12-29T00:11:00Z seq7435265, original PBF SHA
  `aed49986537f779bbc9d30b4e9888d3cb088fd87ac17758a63ca61d5c6f0c4c7`;
  footprint digest
  `731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade`.
  Historical name/address labels © how-old-is-this.house, 2024,
  snapshot2023-11-18, [ODbL1.0](https://opendatacommons.org/licenses/odbl/1-0/),
  [source](https://kontikimaps.ru/how-old/cities250/datasets/).
  No photos/source prose or license inference. Original JSON bytewise
  restored after workspace loss; original sampler classifier not fully
  recovered, do not treat population counts as proof of a new sample;
  SHA freezes exact old cohort.
- [Samui original fixed80](../samui-benchmark-candidates.json), SHA
  `1ff3590871c3ed1052f8c050f5022770f4dfd25f915871226df92fdab57b1994`,
  80 fixed OSM building IDs, snapshot 29.12.2026, © OpenStreetMap
  contributors ODbL1.0. [Original rank/groups](../samui-benchmark.md);
  candidate file records IDs/site labels and decisions, not embedded
  geometry nor independent truth (resolve original snapshot, never
  latest OSM or fabricate missing). Initial accepted55, rejected12,
  no anchor12, Bonny review-only1; guarded A/B accepts53.
  Independent name/purpose precision both ≥95% among truly verified
  accepted outcomes, count unresolved separately and conservative lower
  bound confirmed/all accepted, meaningful coverage gain (+20 percentage
  points on paired verified sources), zero wrong building/fabricated dates;
  site-only never building fact. Latest prior reviewed guard names:
  15 correct/2 wrong/36 unresolved (15/17 resolved=88.24%, not pass);
  purposes18/0/35 unresolved, insufficient; full fixed coverage 15/80
  names,18/80 purpose, 0 confirmed individual building identity. Local
  paired HTTP replay 0.16.3→0.18.2 80/80 responses, verified site
  availability 0/15→15/15, 0/18→18/18; not old/new paid AI accuracy;
  beta remains. Don't count unknown as correct/negative, don't promote
  based on new manual corrections.
- Moscow photo metrics: denominator ALWAYS all96; target ≥95% = ≥92/96.
  Identity gate 71/96; 25 abstentions (3 duplicate addresses, 2 generic
  duplicate names,20 unnamed) are not proof of no public photo. Historical
  independent baseline: 3 strict gold (2 current,1 historic), 5 display-only
  metadata candidates not visually verified,5 strict metadata candidates
  not visually verified,21 wrong rejected,21 search unresolved,8 address
  only,4 unlicensed,4 unresolved pointer,1 scope/license unresolved,24
  structural unresolved (sum96). 72 searched including one gate row;
  24 not searched. Provider partial run: 0 accepted,2 completed no candidate,
  1 provider error,68 eligible not attempted,25 gate; precision/recall
  cannot be estimated. Additional later evidence must append separately
  with provenance and paired method; never reduce full denominator or count
  candidate/unknown as found. Strict generation eligibility verified
  CC0/PD/CC BY exact visible physical facade+license/author/source/current
  vs historic; CC BY-SA allowed original display-only with attribution
  separate; no unlicensed results or nearby buildings. Report overall
  exact modern coverage/96, historical separately; eligible recall/precision
  with explicit independent truth denominators and unresolved. Future
  [next-sources protocol](moscow-photo-next-sources.md) is research and
  proposed 12-row protocol only, not executed or authorized; no new source
  requests until separately authorized. No private notes, provider traces,
  user identifiers, photos, or runtime keys in these fixtures.

Run `python3 doc/benchmarks/verify.py` locally. It checks only immutable
integrity, IDs, count, rank order and versioned digests; not model accuracy
or evidence quality. Do not reserialize or change frozen fixtures.


## Дополнительные независимые наблюдения 30.12.2026

* [Samui, rounds 5–6](samui-independent-2026-12-30-rounds5-6.md) — отдельные
  строгий и расширенный уровни ручной проверки места; не подтверждают
  отдельное здание и не измеряют прирост алгоритма. Неразрешённые ответы
  остаются неразрешёнными, замороженные 80 строк не меняются.
* [Moscow photo, tranche 1](moscow-photo-audit-2026-12-30-tranche1.md) и
  [tranche 2](moscow-photo-audit-2026-12-30-tranche2.md) — ручная проверка
  лицензии, вида и точной идентичности последующих исходных строк. Всего
  3 current appearance из 96 (2 generation-eligible, 1 display-only),
  2 historic из 96; вторая часть не прибавила строгих попаданий. Не
  результат backend-поиска или выполнение 95%, фото не импортированы.
* [Локальный профиль поиска и карты](city-catalog-performance-2026-12-30.md)
  — восстановленный отчёт измерений 0.21.2; нет изменения production,
  не доказано стабильное ускорение альтернативной test-only проекции.

* [Moscow photo, tranche 3](moscow-photo-audit-2026-12-30-tranche3.md) —
  rows 16–21, exact frozen sample. Report SHA256
  `c081d500a58517e71c73c35da2397e64f13e4312d22c0517e435bf383b05ee6b`.
  No new strict current or historic full-building photo and no new
  generation-eligible reference. An exact older cropped fragment remains
  a separate candidate for a possible future explicitly labelled display
  tier; it does not change the stringent coverage metric or licensing gate.
* [Samui, round 7](samui-independent-2026-12-30-round7.md) — eight previously
  unresolved accepted rows, in their original order. Report SHA256
  `d831f07e6ae89af2f83d60d8f8d3ccdba5bed968009ca0f875d22290f20616a2`.
  No new confirmed names or purposes, no building/year verified. Official
  branch codes, brand matches and adjacent businesses do not establish
  precise physical-building identity.

These reports preserve independent source-review evidence, not paid-model
replay, algorithm improvement, resampling or promotion approval. Source
citations are evidence/discovery links only; no images, source dumps,
provider traces, private-person records or authorization details are copied.
Public licensed photographer attribution is retained for rights assessment.

For future independently reviewed observations use the optional offline
[`score.py` scoring protocol](scoring.md). It requires complete exact frozen
ID lists and separate observed versus independent evidence files, rejects
missing/repeated IDs or changed fixture hashes, separates site/physical
building and strict/broader scope, and reports full-cohort coverage,
resolved precision and unresolved results separately. No benchmark was
re-run to create it.

* [Дополнение о правах и возможных источниках фото Москвы](moscow-photo-source-rights-appendix-2026-12-30.md) — предварительное публичное обнаружение условий mos.ru/foto.mos.ru и ограничений доступа Mapillary; отдельный файл, не изменение замороженного протокола. Ни одного нового принятого изображения или подтверждённого прироста benchmark.

* [Офлайн-прототип ранжирования геометрии уличных фотографий](street-photo-geometry/README.md)
  — только синтетические геометрические кандидаты, не точные найденные
  фасады: положение, направление камеры/FoV, неопределённость, возможное
  перекрытие и ручная проверка. 22 синтетических regression tests,
  никаких реальных кадров, API, допущения в генератор или изменения
  метрик frozen96/80. Проверка исходников: README SHA256
  `f00d3061b390f66e95ef08d7702ed1da3b63de3a3b80a4ee038e0d68a87e1d17`,
  Python ranker `25078b49892b2dea35c83b7f74a4dfe2e5af8ab57763d437e09b626179729c41`,
  tests `9f81a491b333981775218c4b4a24edcf5edbada571f592bff61e33de00069ee6`.
* [Самуи: возможные официальные источники](samui-official-source-discovery-2026-12-30.md)
  — каталожные сведения, не полученные датасеты; 403/access-token
  restrictions и неуточнённые лицензии сохраняются как блокеры, без
  обхода доступа, импорта или нового подтверждённого результата.
