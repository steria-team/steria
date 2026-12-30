# Offline scoring of the exact frozen audits

`score.py` scores **separately supplied observations and independent reviews**.
It verifies the immutable frozen fixture bytes, exact cohort identifier,
schema/sample version, and every feature ID. It does not query anything,
inspect a URL, verify a reviewer’s conclusions, modify a benchmark or evaluate
the current application on its own. Unknown and unattempted remain unknown.
No synthetic example in this document is a real evidence assertion.

## Run

From the repository root with Python 3 (standard library only):

```sh
python3 doc/benchmarks/verify.py
python3 doc/benchmarks/score.py --cohort samui80 --template observed > observed.json
python3 doc/benchmarks/score.py --cohort samui80 --template truth > reviewed.json
# Fill in both files separately with actual results and independent evidence.
python3 doc/benchmarks/score.py --cohort samui80 observed.json reviewed.json > result.json
# Same workflow for Moscow:
python3 doc/benchmarks/score.py --cohort moscow96 --template observed > msk-observed.json
python3 doc/benchmarks/score.py --cohort moscow96 --template truth > msk-reviewed.json
python3 doc/benchmarks/score.py --cohort moscow96 msk-observed.json msk-reviewed.json > msk-result.json
# Offline tests:
(cd doc/benchmarks && python3 -m unittest -v test_score.py)
```

Template produces all 80 or 96 rows, **not** a new sample. Keep the exact header
(`schema_version=1`, `cohort_id`, `sample_version`, `fixture_sha256`) and all
feature IDs; row order is irrelevant. The original Samui array has no embedded
version, so scorer labels its immutable exact bytes with the adapter version
`steria-samui-fixed80-2026-12-29`. Moscow uses its original
`steria-msk-photo-v1-2026-12-30`. Existing immutable SHA values are identical to
`verify.py`. Missing, extra or repeated IDs, incompatible versions, mutated
fixtures, duplicate JSON keys or duplicate per-field/photo records fail before
scoring. No partial denominator; fill missing observed decisions as
`not_attempted`, not omitted rows. Optional top-level `label` is just a run
label. Input is read-only and JSON output goes to stdout; the result includes
SHA256 of the exact two input files read (no reserialization). Invalid input
exits with code 2 and a diagnostic on stderr.

Observe the actual **accepted** application data at its recorded scope;
don't use inferred current state, a new candidate, or a retrospective
correction as a past accepted result. A separate reviewer records checks based
on primary or independently corroborated public evidence; a source URL is
not itself proof, and the scorer cannot establish its contents or quality.
Resolved reviews require an explicit evidence tier, public HTTPS citation(s)
and a nonempty evidence note explaining the exact object, scope and conclusion.
Use `unresolved` whenever the source, subject, dates, rights, or availability
cannot be established. Never insert fake evidence to make a test pass.

## Samui observations and ground truth

Each observed row has its existing `feature_id`, a `decision` from
`accepted,rejected,candidate,not_attempted,no_candidate,provider_error`,
and `claims` (empty for nonaccepted rows; an accepted row may have no asserted
field). At most one accepted value per (scope, field). Fields:
`name,address,purpose,original_purpose,years,architect,style`; scope is
`building` or `site`. Example claim, purely synthetic:

```json
{"field":"name","scope":"site","value":"Example Site","confidence":"ai_found"}
```

`confidence` is the application's asserted type (`verified,source_reported,
ai_found,map_derived`), **not** independent accuracy.

The matching independent row has `checks`. It may include zero or several
reviewed exact value variants for each field/scope. Example synthetic check:

```json
{
  "field":"name",
  "scope":"site",
  "value":"Example Site",
  "verdict":"correct",
  "evidence_tier":"strict",
  "sources":["https://example.org/review"],
  "evidence_note":"Synthetic test illustration only; replace with actual independent review.",
  "scope_exclusive":true
}
```

- `verdict`: `correct,wrong,invented,unresolved`. `invented` is reserved for a
  **specifically proven** unsupported/invented construction-year claim, not an
  unavailable source or an unverified date. Explicit wrong/invented verdicts
  require evidence and a note just as correct reviews do.
- `evidence_tier`: `strict` (independent, exact subject and appropriate evidence),
  `operator_managed` (broader independently checked public/operator-managed site
  evidence), or `unknown`. Operator-managed site evidence alone cannot
  produce a correct physical-building claim. Report strict and strict-plus-
  operator-managed eligibility separately.
- `scope_exclusive` is optional and only valid for a correct review when the
  source independently establishes that this exact claim belongs to the
  specified scope, **not** the opposite scope. It is not inferred merely
  because a site is inside a building. Opposite-scope matches without such
  proof are unresolved; explicit exclusive scope can prove a wrong-scope
  accepted claim.
- Exact value matching uses Unicode NFC, casefold and whitespace compression
  only. No guessed alias, synonym, translation, interval conversion,
  punctuation/number rewrite, or fuzzy match. A reviewer must explicitly
  review each alternate value. A differing or missing review is **unresolved**,
  not automatically wrong. Malformed/conflicting review rows are rejected.

For every field and scope in each evidence-tier view, output includes
accepted, correct, wrong, accepted-unresolved, nonaccepted,
all-unresolved-or-unaccepted; acceptance/80; confirmed coverage/80;
precision among resolved = correct/(correct+wrong); conservative confirmed
among accepted = correct/accepted. A zero denominator gives JSON
`"percent":null`, not 0 or 100%. Separate counts record proven wrong scope,
proven wrong physical-building claims and independently proven wrong/invented
construction years; missing date evidence never increments them. An externally
verified site name is not counted in the building name column.

The site's name/purpose 95% *resolved precision* indicator is not promotion
approval. Low evidence coverage, the +20 percentage point paired verified
coverage requirement and physical-building safety remain separate. To compare
two actual runs, score each against the same immutable cohort and the same
independent reviews (audit both runs' accepted values); compare confirmed
coverage and unresolved counts, never discard unresolved or reselect a sample.
`promotion_pass` is intentionally null: the program cannot certify a paired
accuracy/evidence study from one input, or authorize production changes.

## Moscow photograph observations and independent review

Each observed row has its `feature_id`, `decision` (same enum), and `photos`.
Each photo has an exact stable `photo_id` (e.g. canonical Commons file identity,
matching the separate independent review exactly), status
`accepted,candidate,rejected`, scope `building,site,unknown`, era
`current,historic,unknown`, use `generation,display_only,unknown`, and
license_class `CC0,PD,CC_BY,CC_BY_SA,restricted,unknown`. Accepted row must have
an accepted photo; a candidate-only row must explicitly have decision
`candidate`. Several photos may be recorded but duplicate photo IDs in the
same row fail. Different photos do not inflate distinct-building coverage.

Synthetic observed photo:

```json
{
  "photo_id":"example-file-id",
  "status":"accepted",
  "scope":"building",
  "era":"current",
  "use":"display_only",
  "license_class":"CC_BY_SA"
}
```

Separate independent row has `photos` with checks, including independently
known-positive reference photos even if the app did not return them.
Synthetic review format:

```json
{
  "photo_id":"example-file-id",
  "verdict":"verified",
  "scope":"building",
  "era":"current",
  "license_class":"CC_BY_SA",
  "visual_identity_verified":true,
  "license_verified":true,
  "author_verified":true,
  "evidence_tier":"strict",
  "sources":["https://example.org/review"],
  "evidence_note":"Synthetic illustration; real review must identify exact facade, era, rights and attribution."
}
```

Photo `verdict`: `verified` means independently confirmed literal subject and
visual scope (not automatically era or rights); `wrong` means independently
disproved subject; `unresolved` means no such conclusion. Era unknown, unverified
license/author, ambiguous scope or absent exact review never count as found.
Check author, license and era directly using public evidence; no inference
from filename, map adjacency, source domain, metadata candidate or provider
success status. A historic photo cannot count as a current one. A confirmed
site-only photograph is out of scope for the physical-building-photo target
even if the site photo itself is accurate. Only independently visually
identified building photos with known era and independently verified author
and license get coverage credit. CC0/PD/CC BY allow generation in the project
policy; CC BY-SA original display only, with attribution requirements. A
CC BY-SA observation claiming generation is a wrong accepted result, not
silently converted to display. Unknown license/era/use stays unresolved;
independently established wrong era/license/scope is wrong. A
generation-eligible photo actually offered only as display-only counts for
display, not for the app's generation-offered metric; independent eligible
gold remains recorded.

Outputs, at each tier:

- Asset states candidate/rejected/accepted; accepted correct/wrong/unresolved;
  candidate-only feature count; conditional precision among independently
  resolved accepted assets. Distinct-feature gate treats a wrong accepted
  asset as wrong, even if another asset for that feature is correct; otherwise
  an unresolved accepted asset prevents a fully correct feature gate. Mixed
  results, independent asset precision and conservative feature precision are
  separate. A correct photo alongside wrong items cannot hide those errors.
- Distinct-feature confirmed coverage on **all 96** for current generation,
  current licensed display (including generation-eligible assets and allowed
  original display-only), current CC BY-SA display-only, and matching
  historic categories. Different assets for one feature count once per bucket.
- Eligible recall among **independent known-positive features only** per
  category; explicitly report its denominator and all unestablished
  availability. Empty known-positive denominator is null. No claim that the
  remaining buildings lack public photographs and no extrapolation to all
  Moscow buildings.
- Target 95% current means at least **92/96** confirmed current exact photos.
  Report generation-offered and licensed display target separately with wrong
  and unresolved accepted asset counts. A coverage threshold indicator is not
  an automatic quality/pass/merge decision; historic, candidate-only, rejected,
  unlicensed, unresolved or display-only in the generation metric do not
  increase that target. Existing frozen and independently reviewed results
  are not rewritten or promoted by this tool.
