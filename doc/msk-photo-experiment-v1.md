# Garden Ring physical-building photo discovery: isolated development experiment

This is an owner-only, disabled-by-default **discovery** experiment, not automatic photo
attachment, display, generation or 80% coverage. Existing production rules are unchanged.
The immutable cohort is `doc/msk-garden-ring-cohort-100-v1.json`, commit
`8a1db7b8d4976b90ff45a0a99725b589cd1cac1a`. The first 30 are development;
70 holdout IDs must not be investigated or tuned on. Six addressless dev footprints
remain in the denominator but cannot dispatch paid search.

## Independent free baseline

- Commons radius/text discovery rank 1: eight licensed metadata hits, adjacent
  mosque/madrasa rather than the target; text search returned CirrusSearch busy.
  All subsequent ordinary queries stopped. Service unavailable is not no-photo.
- Direct known Commons file metadata: rank 3 P18 (2017 reopening) and rank 22
  HOITH candidate (2008, fence detail) both carry permissive license metadata,
  but exact present-day exterior is not confirmed. Metadata alone is not a result.
- KartaView: first 16 serial nearby metadata queries completed before connection loss;
  8 had frames (20 total, predominantly 2020–21; geometry/visibility insufficient).
  Remaining 14 not checked. No imagery downloaded.
- Exact address manual search ranks 2, 4, 5, 6, 8, 10, 11: building passport,
  article or heritage records exist, but false neighboring estate/compound matches,
  ambiguous building suffixes and no explicit media rights remain. Do not count an
  external research engine as the app algorithm's success.
- Independently crossmatched precise Wikidata and official heritage information provides
  promising candidate identifiers for ranks 19, 20, 22; rank 23 two overlapping heritage
  entities on one contour, rank 17 monastery-wide identity, rank 25 street-wide identity
  must not be accepted as automatically exact. No media downloaded or licensed success asserted.

For each exact physical footprint record independent adjudication of A: exact current
exterior source discovered; B: exact displayable photo with proven compatible license;
C: exact generation-eligible under existing policy. Report all three denominators
including addressless and temporarily unavailable cases. Review source date, single
subject, geometry/entrance, precise full address including structure suffix, and
license/author/attribution before promoting anything. Historic or nearby panorama,
registration and a title alone are not exact current exterior. CC BY-SA display-only
does not become generation permission.

## Controlled trial (not yet run)

Proposed first tranche unresolved rank references 2,4,5,6,10 (one call apiece,
maximum 5 RUB reserve). Owner approval of actual dispatch and deployment check
are required before dispatching. Docker enables the owner-only control, never a request; standalone defaults off.
`MAP_MSK_PHOTO_EXPERIMENT_ENABLED=true`, `MAP_MSK_PHOTO_EXPERIMENT_IDS`
is an explicit comma-separated allowlist of the fixed five development
IDs (or subset). `MAP_MSK_PHOTO_EXPERIMENT_MAX_VARIANT` can only be 1. No request
body, custom queries, holdout, addressless targets, old pilot or production path.
Query 1 is address + Moscow facade. Exactly one explicit search variant
per POST. The 5-call cap is compiled; environment flags cannot raise it.
Owner Bearer token and `X-Steria-Intent: explicit-search` required.
GET /v1/admin/msk-photo-experiment reads status; POST
/v1/admin/msk-photo-experiment/{id}/{variant} requires the pinned live map
footprint digest and identical frozen address. New ordinary paid pause applies.
The 1 RUB per physical call is a conservative reservation, not actual billing;
the existing expense journal records the same provider call separately as the
`msk_photo_experiment` workflow. Atomic durable reservation before dispatch and
lifetime maximum 5 calls/5 RUB and five distinct IDs, regardless of flags or dates.
Duplicate variant or uncertain completion cannot be retried; any uncertainty stops
the whole trial pending reconciliation. The journal lives with the durable pictures
volume; never delete/reset it to obtain a fresh allowance.

Only unverified Commons file titles or allowlisted public source-page links are
retained. No provider image or thumbnail is fetched, copied, proxied, published,
or passed to generation; no raw provider errors retained. A restricted source
is at most a link-only candidate, never assumed reusable. New provider/host additions
require independent terms and license review. The experiment cannot mutate any
ordinary photo cache, card, building data, generation eligibility, or public UI.
