# Offline Moscow data-coverage benchmark

The owner-defined methodology is in AGENTS.md, under "Data coverage benchmarks".
This test provides a repeatable **local card-read baseline**, not a measurement
of paid or live search, user-journal coverage, photo accuracy, or all buildings
in the real city.

## Run

Use the privately retained frozen manifest (schema 1, with the frozen sample and
population), the original local Moscow base pack and a fresh output path. The
pack path is the directory containing `msk.pack/`, not the pack directory
itself. Do not put the private manifest or output into the repository.

```sh
BENCH_MANIFEST=/absolute/private/frozen-manifest.json \
BENCH_PACK=/absolute/read-only/pack-directory \
BENCH_OUT=/absolute/private/new-result.json \
BENCH_CODE_SHA="$(git rev-parse HEAD)" \
BENCH_CODE_VERSION="$(sed -n 's/^const Version = "\([^"]*\)".*/\1/p' internal/httpapi/version.go)" \
go test ./internal/citymap -run '^TestMoscowCoverageBenchmark$' -count=1 -v
```

Ordinary `go test ./...` skips the full benchmark if BENCH_MANIFEST is unset;
the small summary/classification regression always runs. Use a fresh release
checkout and record the exact Git commit, server version and run time alongside
the private output. The command passes caller-reported code SHA and version,
not independently attested by the test. The result records UTC run time and the
maximum accepted numeric year (the UTC run year). The output contains the SHA-256 of the frozen manifest and
both frozen and tested pack manifests. It is created with mode 0600 and must not
already exist.

The test opens immutable local pack inputs through the real pack loader
(which checks every pack file checksum), validates the frozen footprint and
entries digests, snapshot, population by distance, the 20 lowest SHA-256
ranks per nonempty band using the exact frozen v1 seed, and exact sampled ID, type and bounding-box midpoint.
It calls the actual local Detail, UnifiedRead, and strict/expanded projections.
There are no configured paid/free network providers, owner journals, or
automatic enrichment; cache paths are temporary. The Mytishchi extension does
not enter the frozen base sample or its population weights.

For a changed base pack, explicitly pass `BENCH_ALLOW_NEW_PACK=1` and set
`BENCH_FROZEN_PACK` to the **original** frozen base pack directory as well.
The test independently validates the original pack against the private
manifest and checks that every sampled exact ID, geometry type, coordinate
sequence, bounding-box midpoint and distance band is unchanged in the tested
pack. It fails closed on a missing or changed geometry. New buildings do not
enter this fixed cohort and its original population weights remain unchanged.
For a different geographic population, freeze a new sample separately.

## Read results

- Each row includes returned canonical, strict, expanded and raw year claims,
  photo metadata and illustration presence. A failed read remains in the
  denominator. Source reported, app-labelled verified, verified by owner policy, AI, monument dates,
  conflicting, placeholder, future numeric year/range, non-completion dates, unparsed, unsubstantiated and unknown remain
  distinct categories. A valid four-digit year or ordered numeric range with
  matching exact-object source provenance, recognized construction precision, and no year beyond the recorded UTC run year is required; the automated classifier is
  deliberately conservative and does not infer a year from a century, prose
  or the name of a building. Explicitly qualified historical periods and
  semantics such as reconstruction versus construction can be reviewed
  separately with source evidence, not silently promoted to exact dates.
- The sample percentage is successes divided by all sampled buildings; the
  weighted estimate uses the original stratum populations, not the expanded
  Moscow catalogue. Read errors count as unsuccessful. The report also separates the broader year-or-monument-date rate from the narrower construction-year rate. Strict mode shows only verified sources, so imported source-reported facts appear in the expanded projection only. The application may label trusted Reforma ЖКХ register claims `verified` by the owner's policy (including corroborated equal-year claims); the benchmark labels these `verified_by_policy`. Other app-labelled verified claims are `app_verified`, not independent ground truth. The offline read test does not externally verify any of these claims.
- Photo metadata availability is **not** an exact photo coverage metric.
  An actual source image must be opened and evaluated for physical identity,
  delivery and exterior correctness by a reviewer. Candidate pointers or
  generated illustrations never count as exact photos. Record these separate
  review outcomes privately using the same frozen IDs.
- This test deliberately cannot confirm live fallback yield, paid provider
  outcomes, private owner journal coverage, or that any photograph is
  viewable in the app. Report such limitations, per-band sample sizes and
  uncertainty; keep external free-source experiments separately labelled.
