# One-time night experiment (owner authorization, 30 December 2026)

No unattended job, no auto-start or retry. Standalone off; enable explicitly
with MAP_NIGHT_EXPERIMENT_ENABLED=true only for the approved experiment.
Hard stop UTC 2026-12-30 21:10:00 (00:10 MSK), non-configurable. Accept
no new job without time for its maximum worker deadline. The private owner
GET /v1/research/night is read-only and reports exact durable reservations
and terminal outcomes, not provider billing or success percentages.

Search/photo reserve max 480,000 milli-RUB, drawing 120,000; combined 600 RUB.
Dynamic existing Moscow legacy reservations (both text and image) are included,
minimum known 3,000. A text attempt reserves 4,000 (at most 3 Search API web
queries, Moscow max 2; 0.488 RUB per query, bounded Flash extraction ≤8,000
UTF-8 prompt bytes + framing, ≤1,500 output tokens), paid image discovery
1,000 (one 0.915 RUB query), approximate ART 5,000 (one generation, no vision).
The geometry reservation bound 110,000 exists only as a ceiling for a future
explicit beta-only path; no geometry worker is enabled by this patch. Normal
paired drawing requests must NOT be used as the nightly geometry experiment.
Separate ordinary visitor quotas remain unchanged. Legacy owner managed and
paid Moscow photo pilot paths require a night explicit query while configured
so old pilot endpoints cannot silently bypass this ledger. Prior unknown Samui
mode reservations are excluded rather than replayed.

Every explicit attempt derives identity from the server, uses an immutable
city/id/mode key and is single-flight globally across the night operations.
Persist reserve atomically with existing research record before worker.
A provider failure, timeout or unknown interrupted outcome stops the envelope;
no reservation refund or automatic replay, even after restart. No provider
identity/authorization or rate-limit bypass. A storage failure fails closed.
A text job never automatically searches paid photos. The paid Moscow photo
route needs an exact durable free Commons no-match (not failed/busy), no
repeated free query, and all existing source/license/identity gates.

Cohort: 29 exact recovered Moscow IDs, including the original ten authorized
pilot IDs (historic/known use and unique numbered public building addresses,
never individual residents); 31 exact Samui public named hotel/temple/food
anchors. Source frozen Moscow partial recovered manifest SHA256
d9f25eb0f7246945c60fd8742d300b689db689aba8a70f456e15aa3f22109950, original ten
65e3614003f7b2d3d5f3c9dd7a9059e353c7a894f70b56cf5f5cedf958e2f374.
Samui original frozen80 SHA256
1ff3590871c3ed1052f8c050f5022770f4dfd25f915871226df92fdab57b1994.
Unrecovered Moscow IDs are not replaced. Anonymous A/B, stale/generic site
labels and private villas remain excluded; duplicate ambiguous sites are
rejected at runtime. These are experiment targets, not verified results or
a new benchmark. For Samui, exact accepted anchor scope decides site/building;
site name/purpose never become building facts. Existing verified facts remain
stronger than unverified snippets. Bangkok/SPB text is not enabled here.

An explicit POST /v1/research/night/batch accepts at most five fixed
`{city, feature_id, kind}` items (strict, balanced, expanded, photo). Server
reserves each item only immediately before its actual worker and waits for
its exact durable attempt to finish, not the browser. No next item after
failure, unknown, budget/time or start rejection; exact identity abstentions
are recorded as skipped without reserve. No drawings in batch. No automatic
batch resume after restart; interrupted state stops the experiment. The GET
night ledger includes current batch and per-item outcomes. Ordinary owner
direct night actions are blocked while batch runs.

Explicit owner approximation uses existing illustration URL with night=1; ordinary explicit owner approximation is also budget-gated during the active window, but ordinary explicit mode resumes after expiration. The explicit night route refuses even if a cached result exists. No geometry launch through the existing classic/beta pair.
