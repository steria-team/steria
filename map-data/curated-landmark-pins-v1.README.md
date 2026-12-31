# Curated landmarks — owner-only, reviewed metadata (not image bytes)

Source records: immutable commit `d91271171099659c7a90782591db36a8e361db71`,
`docs/research/curated-landmark-photo-evidence-v1.json`, v2 and v3.
Each `evidence_ref` refers to its original source record. Evidence records
visual scope, Commons source page/rights, original SHA1 and exact reviewed
original or official rendition SHA256, byte length and dimensions. Review date
is 2026-12-31 day precision; `checked_at` is its UTC start, not a precise
clock measurement. NYPL's date literal 2/7/14 is ambiguous and normalized
capture date is omitted. No media bytes are included.

Physical binding fields calculated from committed local map packs:
geometry type/SHA256, raw name/address/source link, centroid,
transport/footprints and snapshot. Samui original physical digest matches
independent evidence. Whole manifest checksum and all identities must match
before use. Existing published photo wins; nothing promotes source pins to
generation, current appearance or neighbor facts.

15 new pins: Moscow 3, Bangkok 5, NYC 6, Samui 1. Together with five
existing reviewed photos this could be 7/6/6/1 respectively subject to
actual cache availability; Petersburg unchanged. Counts are not deployed
or verified-served coverage.

Enabled by default only under actual authenticated private mode with a durable
media directory; exact CURATED_LANDMARKS_EMERGENCY_OFF=true disables metadata
and proxy, independent of automatic paid budget. Old staged config is ignored. Actual source bytes fetched only lazily
through protected exact known photo proxy, with exact size/hash and type
check; no redirect/retry; private disk cache bounded. Cross-process lock serializes physical source requests. The durable global in-flight marker stops new requests after crash or unknown outcome. An HTTP 401/403/429
pauses remaining new curated source requests durably; existing verified
cache remains readable. Unknown or failed exact file requests cannot silently
retry after restart. Expired evidence is hidden until fresh approved review.
Source page, original URL, author, license, and scope accompany photos.
