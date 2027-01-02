# Mytishchi, official construction/commissioning observations (2027-01-02)

Owner approved exactly five independently reviewed physical-contour entries
from the local research report on 02 Jan 2027, with the later explicit
allowance to use commissioning as an estimated construction year if no
established actual year exists. No new source access or paid call is
performed by this release. Frozen evidence SHA256:
`ba60e62d3587023da73dcc1f9342216b230ddfa0ec958743e222217140475463`.
Exact pin IDs, OSM addresses/names, geometry digests, immutable Mytishchi pack
snapshot and source rows are in `internal/citymap/mytishchi_official_facts.go`.
The source document is municipal report №3642, 23.10.2026, factual 2025
section pages 11–12 (not the 2026 forecast). Two exact permit rows are also
independently confirmed via the public index of the official PDF; the
direct binary download was blocked and not bypassed.

- `msk-osm-way-1378186969`: school №9, building 2, 2025 construction
  completion inferred from July finishing works and Aug commissioning.
  Permit RU50-12-33815-2025 dated 18.08.2025, page 5 row 146. Construction
  address is Силикатная; municipal directory confirms Стрельбище Динамо,
  стр. 5; OSM omits the structure qualifier. No claim of an exact completion day.
- `msk-osm-relation-19989687`: gymnasium №17 building 2, 2025 completion
  from Aug construction work and Dec completion/document processing, actual
  commissioning in annual report. Directory confirms ул. Мира, 1Б.
- `msk-osm-way-1381515672`: kindergarten Аистёнок, 260 places,
  commissioning 2025. Permit RU50-12-32375-2025 dated 22.05.2025, page 2 row 74
  is a legal authorization date, not an exact construction completion or
  opening date. Actual completion year not established. OSM commercial
  building tag differs from source purpose, name/address match; this is an
  expanded-only estimate candidate, never a primary year.
- `msk-osm-way-1553590458`: Кадомцева 1/1, farmers' market commissioning 2025;
  primary approximate estimated year only if actual year is unknown.
- `msk-osm-way-1553592098`: Мира 32/1Б, shop and food service commissioning
  2025; primary approximate estimated year only if actual year is unknown;
  not a claim that the current tenant opened in 2025.

Two actual completion `years` facts are source_reported (`source_building_year`),
not verified. Two exact-building commissioning-derived estimates fill ordinary
`years` with `precision=approximate`, source_reported, and explicit Russian
source title "Год ввода в эксплуатацию, принят за оценку года постройки".
Both visible in balanced+expanded; strict hides every unverified observation.
This uses the existing API and source/reliability UI's approximate label;
the third probable commissioning observation is `year_candidate` with
`source_year_candidate` and truthful type-mismatch title, expanded only.
An actual year or conflict always remains primary; a disagreeing estimate
may be retained separately as an expanded candidate. No new API field or UI
change. No raw map address/name, geometry or photo is replaced. The frozen
evidence snapshot excludes unbound new buildings, reconstruction, engineering
infrastructure, multi-building entries and neighbouring contours. Permit/project
cadastral numbers describe land/project reference, not proof of physical polygon.

Static coverage after previous approved waves: 946 exact years + 3 qualified
periods, 949 date-bearing out of 7167. After this wave: 948 exact completion/
construction years + 2 approximate primary estimates = 950 (13.26% including
estimates), plus 3 qualified periods = 953 (13.30% primary date-bearing).
The probable candidate is excluded from those counts. No live journal coverage
measurement or algorithm accuracy claim.
