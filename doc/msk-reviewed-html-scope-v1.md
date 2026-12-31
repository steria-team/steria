# Moscow reviewed HTML scope v1 — source policy and literal facts

No provider spend is authorized by this release. The ordinary explicit
unified job/quota/reservation, source host/URL/robots/SSRF, no redirect,
MIME, size, timeouts, and no PDF auto-read remain unchanged. Moscow only,
two already-reviewed sources: ru.wikipedia.org canonical article and
um.mos.ru canonical building page. Other city/provider retrieval remains
unchanged except stricter page-level X-Robots-Tag handling (all values,
explicit finite snippet limits fail closed). Unknown or malformed policy
is not a permit.

The previous whole-page check treated a legitimate HTML data-nosnippet
scope marker as a page-level no-snippet signal. Use the official Go HTML5
tokenizer and parser (golang.org/x/net v0.65.0 pinned by Go module checksums,
Go 1.26 already matches CI/container). Validate the tokenizer-delimited
raw tag attributes without rewriting them: HTML parser otherwise discards
duplicate attributes that can hide a restrictive meta value. Respect all
page-level directives including those inside ignored subtrees. Remove a
marked balanced subtree before DOM tree construction (HTML5 foster
parenting can otherwise move text outside the marked subtree); a neutral
gap marker invalidates its evidence block rather than joining partial
text across the omitted interval. Ambiguous self-closing nonvoid tags,
unbalanced subtree, malformed attrs or remaining markers fail closed.
Re-render the sanitized tree before any parser; the original page never
supplies extraction content. No protected source prose retained.

- Reviewed Wiki: visible exact physical infobox records, all competing
  eligible records considered; no hidden ancestor, no generic whole-page
  model extraction. For a body fact, exact same lead infobox must establish
  complete typed address and city, single physical title agrees with
  page H1 inside article content. Only direct visible lead paragraphs.
- Reviewed UM: existing one unique LandmarksOrHistoricalBuildings JSON-LD
  identity, explicit full typed address, city and coordinate strictly inside
  exact physical footprint, CC BY 3.0. Reviewed main #intro H1 equals
  JSON-LD title and exact intro description class, only direct visible
  paragraphs. No adjacent cards, biography, footer or other sections.
- New claims: bounded explicit complete sentences/paragraphs describing
  this subject's original construction, architect role, style or
  current/original use. The address need not repeat in each sentence.
  No arbitrary concatenation, no additional model call, no inferred
  dates, hotel/tenant or phase/ensemble/neighbor facts. Any other physical
  typed address or multiple-building scope blocks body claims.
  Do not override structured or known facts, reject conflicts within body.
  Literal values only, AI-found + source_expanded_literal (shown in expanded
  mode; strict requires independent corroboration, balanced does not
  show this precision). Attribution retained per field, not source prose.

Observed public structure (31 Dec 2026, no paid request):
- https://ru.wikipedia.org/wiki/Манеж fetched 94,302 bytes, SHA256
  3bf71780d17f8efce82765ea1b12e646fb84d0182cd75db65e19cdcb1b51fee4,
  no X-Robots-Tag; printfooter div marked data-nosnippet. The actual page
  now passes sanitizer after complete footer omission, but is not itself
  an eligible individual-building fact source (disambiguation).
- https://um.mos.ru/houses/dom_beseduyushchikh_zmey/ fetched 253,246 bytes,
  SHA256 b43ce5871cb0f815b3b0a1da7c921e7c58c9ba377f6c7500fa2faeacda617ff0,
  exact reviewed rank22 identity, main intro DOM and prior mixed style
  preserved. No new historical claim attributed to rank22 by this test.
  The actual body mentions different reconstruction phases; phase facts
  must not be presented as the original architect or year.

Local snapshot tests passed; source content not checked into repository.
CI uses minimal structural shapes observed above and clearly synthetic
literal factual statements, tests exact matching, restrictions, negative
neighbors/phase, duplicate attributes/meta and multi-value headers,
scope/role, hidden and no model fallback. This is a safety/eligibility
improvement, *not* an independently measured Moscow coverage result.
