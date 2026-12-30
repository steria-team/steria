# Yandex web-search quota incident (2026-12-30, proposed offline fix)

The first Moscow pilot object (`msk-osm-way-128945764`) produced no suitable
source on its first web query (770 ms); the second returned HTTP 429,
`resource_exhausted` (153 ms). Run duration 1.40 s. Nothing was extracted,
no photo or drawing was requested. Its 3,000 milli-RUB reservation remains
spent in the pilot budget, without asserting that Yandex billed that amount.

## Diagnosis and limitations

* The old managed reader uses local start spacing of exactly 1 second. Server
  arrival spacing may be shorter due to network jitter; it does not serialize
  responses. Moscow and Samui share this reader gate only if initialized in the
  expected order. The direct Yandex web HTTP method has no shared transport
  gate, and the older Responses tool call is outside the reader gate.
* Yandex's public cloud quota overview lists 1 synchronous web request per
  second. The Web Search Tool also consumes synchronous Search API quota.
  These are possible explanations, not proof of the actual account's quota
  consumption at the time of the 429. Image-search quotas are separate.
  [Quota overview](https://yandex.cloud/ru/docs/overview/concepts/quotas-limits),
  [Web Search Tool](https://aistudio.yandex.cloud/ru/docs/ai-studio/concepts/agents/tools/websearch).
* Owner should look at [quota usage](https://yandex.cloud/en/docs/quota-manager/operations/read-quotas)
  in the actual cloud, check Search API synchronous RPS/hour and usage,
  and see whether another app, legacy research call or replica used the same
  cloud at the time. Do not create another folder/key or raise quota to evade
  this incident. Console data is not available in the offline regression.
* The proposed local shared provider gate serializes direct RU/COM searches and
  Responses calls using web_search, with at least 1.2 s after completion. A
  quota error (HTTP 429, known resource-exhausted/rate-limit code or documented
  XML 32/55) stops the current request/job and opens a local circuit for at least
  60 seconds or a longer valid Retry-After. Local circuit rejection has typed
  `rate_limited` without claiming a provider status or sending a request.
  There is no retry or fallback to another provider/key. This does not pace
  Yandex's own internal model tool calls, unrelated clients or multiple
  processes; process restart clears the local circuit. A cross-replica
  deployment needs a shared coordinated limiter and actual quota assessment.
* Image search and non-search chat/drawing keep existing separate limits.
  Pilot reservation rules, max query counts and fixed IDs remain unchanged.
  A deliberate new pilot job during a local pause may retain its reservation
  without making a provider request; no automatic quota refund or replay.
* Neither synthetic tests nor conservative pacing prove the next live query
  would succeed or resolve the object's identity.
