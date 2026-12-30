# Managed search: rank-preserved Yandex evidence

This is an offline-tested candidate atop 0.20.2, not a measured accuracy improvement.
Existing public API accuracy values remain `strict`, `balanced`, `expanded`
(the last is the flexible mode). No new search provider or network capability
is needed. Citymap owns eligibility, consent, durable reservations and limits.

- **Strict** retains exact approved-page retrieval and existing verification.
  All extraction prompts, including strict Samui, are now bounded to 8000 UTF-8
  bytes. The provider already limits Flash output to 1500 tokens.
- **Balanced** general localized web search; Moscow uses SEARCH_TYPE_RU,
  LOCALIZATION_RU, region 213, max two queries. Samui uses international search
  with English/Thai source labels, max three different queries. The first query
  quotes imported identity and address; alternate query relaxes the search, not
  the evidence guard. Search results remain in provider rank order.
- **Expanded** additionally accepts name-only current purpose where exact
  named building identity is available (no construction history), or a named
  site purpose kept in site scope. A Russian physical-building card title may
  separately identify a full numbered address, city and original map name;
  only literal structured building facts in its own passage can then count.
  No fabricated concatenated quotation, tenant/complex/nearby attachment,
  title-only factual assertion, ambiguous corpus, or stale-name replacement.
  Thai partial address corroborates an exact named site but does not establish
  a numbered street address for building history.
- Ordinary XML passages are fetched from the authorized existing Search API,
  using up to three passages per result in general mode, five ranked documents
  per query. No smart snippets/generative web tool; no extra provider retries.
  Any provider error in general mode stops the attempt before further searches
  or extraction. Existing provider cooldown remains.
- Only explicitly reviewed source hosts may be read: preserve existing robots,
  public network isolation, redirect and source policy. Other safe HTTPS
  result links are **not fetched**. Restricted listings/maps and unsafe links
  are never factual sources. A direct approved page satisfying the prior
  validator may still be verified. Snippet-only facts are always
  `confidence: ai_found`, `verified:false`, `source.match:yandex_search_snippet`.
  Precision marker `search_snippet` or `search_snippet_title` identifies the
  distinct evidence route. No claim of independent verification or photo
  rights. Same-tier disagreement is represented as conflict, higher confidence
  canonical dataset/direct facts stay preferred. Site facts cannot create
  individual building history.
- Retention: compact factual value and source URL/title, time, provenance;
  owner trace may retain an actual short accepted quotation. Raw provider
  passages are not stored. Query and source identity are local selected feature
  data only; no client-supplied raw source URLs.

Synthetic regression verifies XML nested highlights, snippet ordering, exact
number/corpus, stale aliases, restore/opening date, site/phase identity, missing
identity, tenant/nearby rejection, false name prefix, source conflicts,
direct-page preference, bounded query/extraction, and error stop (429 even
when earlier query yielded candidates). No paid requests were made. Real
recall must be measured on the unchanged benchmark, separately by confidence
and scope, before reporting progress toward 95%.

Reference: Yandex Search API
https://yandex.cloud/docs/search-api/concepts/web-search (ordinary XML
passages, localization, query controls).

## Offline query and identity regression (next candidate)

The two existing Russian general queries now use the same immutable selected
identity and all typed address components but distinct street/address
formatting. The first pairs the quoted selected name with a quoted distinctive
street phrase, street type, exact house number, and abbreviated typed part.
The second uses alternate street type placement, explicit house and
corpus/structure, city, and building history. This improves retrieval
opportunity without adding a call or promoting a query match to a fact.
Unknown address syntax falls back to the original bounded query format;
unsupported or ambiguous address evidence is not accepted. Address-only
non-Russian queries never degrade to a city-only third search. Thai/English
aliases remain the exact existing same-scope map/reviewed identity aliases.

Research address comparison normalizes type placement/known abbreviations,
spaced fractions and house letters, but does not omit street type or equate
corpus with structure. It rejects conflicting occurrences, additional
components, wrong types, numbers, fractions and letters. Independent photo
selection logic is unchanged. Exact name evidence preserves initials and
requires a subject boundary instead of a prefix of a different property.
Explicitly different site names and Thai old/new qualifiers are not promoted.
Primary-source snippets from a short reviewed exact-domain list are ranked
first **after** identity eligibility, preserving provider order within tiers.
This does not permit new direct reads or change source confidence. No
deterministic extraction fallback was added; a provider refusal still stops.

The same diagnostic fixture before/after (25 address-only cases, 13 name-only
cases, 16 final synthetic evidence cases) measured 17/25 -> 24/25,
10/13 -> 13/13, and 10/16 -> 15/16, respectively. The remaining address
case deliberately abstains because the street type is omitted. All five
structural false positives (spaced fraction/letter mismatch and distinct
site-name extensions) were eliminated. One intentionally false synthetic
source claim, explicitly asserting construction rather than facade history,
can be retained only as ai_found, not verified; a stronger independent fact
remains preferred with the disagreement recorded. This is not a measurement
of real provider result recall or real historical correctness, and the
fixtures do not constitute source quotations. No real model/search requests,
ledger changes, new provider attempts, or replays were performed.
