# Moscow smart-snippet retrieval diagnostic v1 (not coverage)

Frozen development ranks 16–19, cohort commit
8a1db7b8d4976b90ff45a0a99725b589cd1cac1a; no holdout or new target.
Prior release 0.25.5 returned 0/4 useful new fields on these four targets.
The first query, family search, rank limit (5), localization, and no
page/pagination/typo adjustment are kept. The only provider request variation
is documented smart-snippet metadata. The known independent PDF oracle
URLs are compiled into comparison only, not query, never exposed in responses
and not used to fetch. Rank19 PDF has a physical scope discrepancy and is
only a retrieval oracle, not a verified building fact.

The owner explicitly confirms one target from a fixed map pack in Settings,
with the normal explicit paid intent header. There is no automatic dispatch,
no replay, no fallback, Flash, or hosted tool. The global expense WAL
records each actual physical dispatch before send, including failures, with
an opaque experiment attempt ID and the operation smart_web_search.
The separate fsynced ledger reserves 2 RUB/ID before a dispatch, lifetime
8 RUB total, no refill on error, restart, calendar day or cache. Unknown,
rejected or incomplete trial blocks subsequent starts. An exact duplicate
is independently blocked even by the common WAL. It does not alter the
regular unified job/cache or permit paid ordinary calls above their guard.

Documentation checked 2026-12-31:
- https://aistudio.yandex.ru/ru/docs/search-api/operations/smart-snippets :
  synchronous RU WebSearch POST metadata flag x-genesis-info-context=on,
  base64 rawData JSON docs, provider rank/order.
- https://aistudio.yandex.ru/ru/docs/search-api/pricing :
  per RU smart snippet request 1.500 RUB VAT included, ordinary daytime
  sync request 0.488 RUB; 2 RUB reservation covers even additive tariff
  1.988 RUB. Estimate 1.500, invoice unknown. No native model/tool token
  billing. Owner can disable via MAP_MSK_SMART_EXPERIMENT_ENABLED=false.
  Standalone defaults off, deployment only after owner approval.
- https://yandex.ru/legal/cloud_terms_search_api/ru/ §3.2 (effective
  2026-09-07): search results for client product use, no reordering.
  No provider snippets, titles, links, URL hashes, source text or raw
  responses are retained or exposed. One aggregate first oracle-match
  ordinal in original order, and counters only. Provider results are not
  presented or reordered. Known oracle public official URL comparison
  ignores page fragment, not arbitrary query parameters or hosts.

Metrics: returned results up to 5, number with nonempty smart context, exact full typed address *clues* within
an individual provider fragment (not proof), known official source ordinal
0 if absent, PDF candidates and static route classification (reviewed host
and route / unreviewed / unsafe), no robots/source-open assertion. This is
a paired diagnostic on preselected failures, not unbiased A/B coverage:
old runs did not retain exact oracle rank and had multiple queries, so
compare only prior failure outcome and the new discovery clue, not claim
equal ranked baseline or new fact coverage. No fact promotion or card
modification. A separate exact original-source verification is necessary.
