# Steria: per-call Yandex usage accounting and verifiable experiment limits

Design only, 30 December 2026. No provider request, model change, payment,
new budget, logging change, production action or recovery of historic charges.
The observed billing total for a calendar day cannot establish the spending
of one shorter experiment. Existing reservation records and stopped state
are preserved.

## 1. What is measurable now

**Billing is the authority for money, not an application request counter.**
The official [Billing usage CLI](https://yandex.cloud/ru/docs/cli/cli-ref/billing/cli-ref/v1/consumption-core/get-billing-account-usage-report)
explicitly states that sub-day RFC3339 components are ignored; the [Billing
API](https://yandex.cloud/ru/docs/billing/operations/get-charges-via-api)
groups from DAY upward and supports cloud/folder/SKU filters. The [console
details](https://yandex.cloud/ru/docs/billing/operations/check-charges) use
calendar days in Moscow time. Thus a day total, even if queried with precise
hours, cannot distinguish evening vs earlier calls; after Moscow midnight
there is a different billing day. Daily details may be revised and the
invoice is final. Never subtract or attribute a whole day's costs to one
experiment without isolated evidence.

Current implementation (0.21.3 guarded candidate, exact tree
`6a849c470f9bab25d33db07e6368b9d7dd4e98f0`):

- `internal/pictures/stats.go`: fixed approximate USD estimates,
  `job.pay` adds only on successful Go return, `settle` aggregates per
  finished job. It loses failed/unknown outcomes and intermediate attempts;
  legacy estimations, not RUB billing. A storage failure can lose statistics.
- `internal/pictures/yandex.go`: common `post` dispatches `/responses`,
  `/chat/completions`, `/images/generations`, `/image/search`. The
  legacy `Research` calls **aliceai-llm** with `web_search`, no explicit
  tool/output limit; it extracts message text/citations, not usage or tool
  call entries. Review also uses this model. Study uses Qwen 3.6 and
  max_completion_tokens=4096; extraction uses Flash with limit1500. Chat
  includes raw usage in local decode but only the exact geometry canary
  receives vision counters. Paint parses one output image. None establishes
  a billable per-call ledger.
- `internal/pictures/retrieval.go` sends direct `/web/search` separately
  from common `post`; account at this HTTP boundary too, not at free
  public-page or Commons fetches. Managed research then calls Flash
  extraction; direct search and extraction are separately priced. The
  existing pacing circuit is per process, not a provider billing counter.
- Existing per-item night reservations are conservative admission, not
  observed charge. One HTTP request may succeed at the transport level but
  refuse, be truncated, fail source validation or fail final storage;
  these can differ from provider billing outcome. Retrying a rejected call
  is another physical attempt. Already-stopped experiment stays stopped.

## 2. Reviewed tariffs and important distinctions

Official [AI Studio pricing](https://aistudio.yandex.ru/ru/docs/ai-studio/pricing)
and [Search API pricing](https://aistudio.yandex.ru/ru/docs/search-api/pricing),
checked 30.12.2026, RUB including VAT. Token rates per 1,000:

| Model actually in code | Uncached input | Cached input | Tool tokens | Output |
|---|---:|---:|---:|---:|
| Alice AI LLM (legacy research/review) | 0.5 | 0.5 | 0.13 | 1.2 |
| Alice AI LLM Flash (extract) | 0.1 | 0.025 | 0.025 | 0.2 |
| Qwen 3.6 35B (vision) | 0.2 | 0.05 | 0.05 | 0.3 |

Separately per operation: Responses built-in web search 0.915 ₽ per
tool request; direct synchronous web 0.488 ₽ daytime / 0.366 ₽
night (00:00–07:59:59 Moscow); direct image search 0.915 ₽; ART generation
2.23 ₽. These are different SKUs, not cumulative prices for the same
standalone web request. Responses tool fees are in addition to model
tokens. The ordinary direct Search API generative-response SKU and smart
snippets SKU are distinct and not the current plain `/web/search` path.

Alice LLM cached input has **no price discount** compared with its normal
input; e.g. 100,000 cached tokens = 50 ₽, 1m = 500 ₽, whereas 1m cached
Flash tokens = 25 ₽. Repeated tool use reinjects accumulated context and
can magnify token volume. A cache hit can improve latency, not necessarily
money. These calculations demonstrate scale, not attribution of any
historic application charge. Do not divide the observed daily aggregate by
requests to invent a per-call cost.

The [official FAQ](https://aistudio.yandex.ru/ru/docs/ai-studio/qa/) describes
token/tool categories, repeated tool contexts, tool charges, immediate
moderation refusal without charge, and tool limits. It identifies
`input_tokens_details.cached_tokens` / `tool_tokens` and
`output_tokens_details.reasoning_tokens`. The public pricing page also
distinguishes tool tokens from input in its calculation example. Preserve
the raw numeric counters and their documented categories: do not assume all
API variants have the same disjoint-subset semantics. Verify an actual
structured approved response and corresponding SKU detail before calling a
converted number precise. No paid validation performed here. Missing tool
counter does not imply zero tools, and reasoning is not charged twice when
already included in output. If classification is ambiguous, expose an
upper estimate using ordinary/cached max tariff on input plus reported
tool-tokens separately; mark it conservative rather than exact.

## 3. Minimal durable call ledger (proposed, not implemented)

A single accounting adapter at **every actual Yandex provider send**
(instrument both `Yandex.post` and direct `searchWeb` HTTP boundary;
not the higher-level `job.pay`, not free network calls).

- Propagate an attempt scope created at authenticated durable admission
  (night attempt ID or opaque ordinary job ID; trace ID if it exists).
  Allocate unique `call_id` + per-attempt ordinal for every outbound
  request including deliberate retries. Avoid addresses, architect names,
  account/project secrets and caller personal data.
- Write and fsync a **reserved** call row before transport dispatch, within
  the parent attempt's existing reservation. A local rejected gate or
  cancellation before dispatch is `not_sent` only if proved, no HTTP
  code or invented provider usage. Unknown dispatch state after crash is
  conservatively unknown, never automatically replayed. No extra live
  probe to resolve it. Exact durable journal update and budget check
  under a mutex/transaction; if storage fails, fail closed before calling.
- Once response is read, capture bounded safe numeric usage and HTTP status
  before downstream interpretation (invalid JSON/schema/refusal still
  matters). Complete the row atomically; downstream model/source/storage
  result is separate from transport and usage. If completion persistence
  fails after send, retain original reservation, stop experiment, do not
  repeat. Do not overwrite older accounting records with estimates.
- Suggested dedicated versioned file store outside image reset domain:
  one row per call (JSON atomically renamed; fsync file/dir) or existing
  durable transactional store, monthly read index; owner-only query.
  Fail closed if missing/corrupt required index or duplicate IDs. Maintain
  monotonically ordered event state; no truncating pending/unknown entries.
  Multi-process deployment must share a transactional reservation store or
  have exactly one authorized worker; per-process mutex is insufficient.

Fields: schema_version, internal attempt_id/call_id/ordinal, UTC
reserved/sent/completed timestamps + duration_ms, operation enum
(research_responses, direct_web, direct_image, vision_study, text_review,
flash_extract, art_paint), model slug allowlist (never full folder URI),
provider HTTP status or null, outcome (not_sent, observed, rejected,
unknown), safe provider code/refusal type/finish status allowlist,
numeric usage and quality, observed tool item count/states, request limit
numbers, tariff revision/date/currency, reserved micro-RUB, estimated
observed micro-RUB or null, estimate quality. Optional strictly shape
validated opaque response ID in owner-only storage for authorized
reconciliation; never raw headers, full URL, body, prompt, query,
response content, photos/Base64, error text, citations, identity token,
secret or API key. No personal content in metrics labels; aggregate
operation/model/status only.

Capture supported fields:
- [Responses reference](https://aistudio.yandex.ru/ru/docs/ai-studio/api/Responses/createResponse):
  `usage.input_tokens`, `output_tokens`, `total_tokens`,
  `input_tokens_details.cached_tokens` and optional `tool_tokens` per FAQ,
  `output_tokens_details.reasoning_tokens`, `status` and
  `incomplete_details.reason`. Count distinct typed `output` items
  `web_search_call` and their allowlisted statuses/actions only; discard
  content/query/URL. This is observed calls, not guarantee of billable
  hidden/internal operations on incomplete response. Do not count
  citations as tool invocations.
- [Chat Completions reference](https://aistudio.yandex.ru/ru/docs/ai-studio/api/Chat-Completions/createChatCompletion):
  `usage.prompt_tokens`, `completion_tokens`, `total_tokens`,
  `prompt_tokens_details.cached_tokens`, optional
  `completion_tokens_details.reasoning_tokens`; no second charge for
  reasoning inside completion. Non-streamed now; interrupted streams
  may lack final usage.
- Direct plain/image search and ART count actual dispatches and observed
  valid responses, units not tokens. A no-match or invalid source is not
  necessarily a free HTTP call. ART requests are not idempotent, never
  auto-replay unknown. A provider-documented nonbillable internal/auth
  error is evidence, but ambiguous timeouts, 429, invalid schema, failed
  storage and refusal after prior tools cannot be asserted free by client.
  Keep reserved exposure on unknown. Do not weaken moderation or retry.

Bound numeric decoding: pointers/nullable int64, nonnegative, known caps
(e.g. safe maximum 10^9 and <= operation-specific limit), reject
fractional/overflow/duplicate conflicting values; cap tool result items
(e.g. max64 decoded for reporting; excess = malformed/unknown, not zero).
Do not store/expose raw usage JSON. If total conflicts or token subtype
cannot be classified, store safe observed subset/quality or unknown, not
a fabricated exact estimate. Use integer micro-RUB; tariff rate per token
then round upward for conservative reservations (e.g. 0.025 RUB/1000 =
25 micro-RUB/token). Reconcile by tariff version and billing dates;
provider invoice rounding, credits, discounts and other API keys mean
estimated observed usage is not payment.

Example **synthetic** rows (identifiers fictitious, no real requests):

```json
{"v":1,"attempt_id":"demo-a","call_id":"demo-a-01","ordinal":1,"sent_at":"2026-12-30T20:00:00Z","completed_at":"2026-12-30T20:00:01Z","operation":"direct_web","http_status":200,"outcome":"observed","unit_count":1,"estimated_micro_rub":488000,"reserved_micro_rub":488000,"price_version":"2026-12-30-rub-vat"}
{"v":1,"attempt_id":"demo-a","call_id":"demo-a-02","ordinal":2,"sent_at":"2026-12-30T20:00:02Z","completed_at":"2026-12-30T20:00:05Z","operation":"flash_extract","model":"aliceai-llm-flash","http_status":200,"outcome":"observed","usage":{"input":2500,"cached":1000,"output":500,"total":3000},"usage_quality":"classified_no_builtin_tools","estimated_micro_rub":275000,"reserved_micro_rub":1300000}
{"v":1,"attempt_id":"demo-b","call_id":"demo-b-01","ordinal":1,"sent_at":"2026-12-30T20:05:00Z","completed_at":null,"operation":"art_paint","model":"aliceai-image-art-3.0","http_status":null,"outcome":"unknown","usage":null,"estimated_micro_rub":null,"reserved_micro_rub":2230000}
```

The second row is 1500 uncached ×0.1/1000 +1000 cached ×0.025/1000
+500 out ×0.2/1000 = 0.275 ₽; with two daytime plain searches 1.251 ₽.
The third row cannot establish 0 or 2.23 as actual billed cost.

Suggested owner-only GET `/v1/admin/ai-usage?from=<RFC3339>&to=<RFC3339>&attempt_id=...`,
no provider call or computation with external side effects, bounded
pagination, `Cache-Control: no-store`. Return
`reserved_milli_rub` (parent cap usage, not add call amounts twice),
`observed_estimate_micro_rub`, `unknown_exposure_micro_rub`,
`unknown_call_count`, `not_sent_count`, `provider_http_attempts`,
`complete_usage_count`, results by model/operation and `currency: RUB`.
For old records `accounting_coverage_start` and `historical_unmeasured=true`;
cannot backfill usage from legacy spend or reserve. `billed_rub` absent/null
unless an authorized, matching Billing report is actually obtained, and
label it aggregated date/SKU/folder (not per call). Owner can export safe
JSON/CSV; normal public endpoints only expose existing status.
Never compute `remaining` from observed successful costs; the existing
durable reservation/stop determines available budget.

## 4. Future budget enforcement and cost containment

One attempt can contain multiple provider calls. Reserve the attempt
before launch using explicit plan bounds (maximum calls, model, token
limits, tool policy). Each actual call claims an allocation from that
reservation atomically, before transport, with no extra aggregate charge
in the cap. Unused/resolved quota release, if ever allowed, is a new
reviewed policy; initially never refund or reuse any existing stopped or
unknown budget. No unknown auto retries. If measured usage exceeds its
reserved maximum, stop all further paid work; record the anomaly without
retroactively pretending the cap was met. Enforce deadlines and
context cancellation prior to every provider operation, and global
admission across all callers. Retain existing 480/120 partition and fixed
600 cap only as historical experiment definition, not renewed authorization.

**Legacy Responses:** current request enables unrestricted web_search.
For future expressly authorized requests, stage an offline-reviewed
compatibility change: `max_tool_calls: 2` (perhaps 3–4 only if separately
justified), `tools:[{"type":"web_search","search_context_size":"low"}]`,
bounded `max_output_tokens` and input, prompt permitting no answer with
source evidence instead of endless fallback. Official FAQ suggests these
same controls; [Responses schema](https://aistudio.yandex.ru/ru/docs/ai-studio/api/Responses/createResponse)
describes total built-in tool call cap. The [web search guide](https://aistudio.yandex.ru/ru/docs/ai-studio/concepts/agents/tools/websearch)
describes context size, but it is not an exact token ceiling. Documented
max_output_tokens may apply to each agent step. Model context length
caps one step, not automatically the aggregate billed tokens, and low
context/tool-call count isn't proof of aggregate token budget. No assumed
hard monetary guarantee on autonomous agent usage absent validated
provider aggregate limits. Prefer existing managed bounded direct searches
plus one structured Flash extraction for any tightly capped budget.
Keep exact identity and source checks; don't weaken refusals/verification.
Do not change model, invoke search, or test paid today.

For known explicit plan, use input-token preflight on approved future
text workflow: [token docs](https://aistudio.yandex.ru/ru/docs/ai-studio/concepts/generation/tokens)
say tokenization is free; include request formatting and conservative
overhead; never infer exact tokens from character count. Control total
retrieved source size, model context, completion token cap and exact call
count. Example current managed cap 2–3 plain searches, 1 Flash extract
with bounded prompt and 1500 output; reserve conservatively using measured
input bound before call, not optimistic cache. For Qwen vision use
documented max context until a smaller verified image-token bound exists;
two calls each at max262144 input 0.2/1k and 4096 output 0.3/1k + ART =
109.5452 ₽ conservative illustrative cap (no real calls). Current docs
[model catalogue](https://aistudio.yandex.ru/ru/docs/ai-studio/concepts/generation/models)
list Qwen3.6 shutdown Jan29 2027; plan a separate migration/quality audit
before that date, no silent provider/model substitute.

For future authorized experiment reconciliation, prefer isolated project/
folder API credential with same policy/quota, no other work, read-only
daily per-SKU Billing export after usage settles; include both Moscow
calendar dates if crossing midnight. This would improve attribution but
does not make daily reporting per-call. Do not create credentials, alter
quota, enable logging of sensitive contents or fetch historical provider
logs without separate authorization. If already-enabled AI Studio
Responses logging is authorized for review, only extract numeric usage
and timestamps; no raw content, no assumption that every historical call
is logged. Today historic billing cannot be reconstructed from success-only
stats.

## 5. Offline acceptance before any actual paid pilot

Fixtures: clean Chat + Responses with/without tool data; 200 refusal,
length/incomplete with known nonzero usage, unknown tool output list,
invalid JSON/missing counters, HTTP 429/500/401, timeout after dispatch,
local cooldown before dispatch, parse/size overflow, concurrent reserves,
duplicate call_id, storage error before and after send, kill/restart row
at every state, actual queued retry records two call IDs with one parent
reservation. Verify bounded output and no prompt/raw provider data.
Verify non-owner API403, no GET sends, read-only cache, cap arithmetic
including unknown reserve, stop persists, no late retry/deadline bypass,
and legacy historical estimate remains distinctly labeled. Use fake
HTTP transports plus exact existing integration tests; no paid provider
calls or release until separate user approval.
