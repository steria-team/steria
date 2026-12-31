# Read-only backend baseline, 31 Dec 2026

Scope: exact live backend 0.25.14 (234c4326beabd911c4e0064949f66085e70ad73d),
committed map datasets, **empty private research journals** in temporary local
storage. No production credentials, owner data, source media, external provider
or paid request; the mock provider deliberately fails if invoked and each run
asserts zero calls. The benchmark measures local server functions plus JSON
serialization, not HTTP transit, browser paint, photo retrieval or production
cache latency. Cloud CPU and filesystem load vary; use repeated ranges and
allocation counts, not one timing as a production guarantee.

## Repeatable fixture

Start in the repository root with Go 1.26.0. Assemble committed split archives
as in Dockerfile (with checksums) into a separate scratch directory; do not
copy the running server database or media. Example:

```sh
d=$(mktemp -d)
cat map-data/spb.geojson.gz.part* > "$d/spb.geojson.gz"
cp map-data/samui.geojson.gz map-data/samui-osm-enrichment.json "$d/"
printf '%s  %s\n' \
  819c2efb99d067ff8f35b2c9cdda121106c1c4ee8d4a605d79ef56030d3c9261 "$d/spb.geojson.gz" \
  eac57166562f761659371531989a03845a412baf627e63cd8f92c5b12355ed51 "$d/samui.geojson.gz" | sha256sum -c - || exit 1
cp map-data/{bangkok,msk,nyc}-architects.json \
  map-data/msk-hoith-photo-candidates.json map-data/msk-wlm-photo-review-v1.json \
  map-data/curated-landmark-pins-v1.json "$d/"
for city in msk bangkok nyc; do
  cat map-data/$city.pack.tar.gz.part* > "$d/$city.pack.tar.gz"
  cp map-data/$city.pack.tar.gz.sha256 "$d/"
  (cd "$d" && sha256sum -c "$city.pack.tar.gz.sha256" && tar -xzf "$city.pack.tar.gz") || exit 1
done
GOMEMLIMIT=300MiB PERF_MAP_DIR="$d" go test ./internal/citymap \
  -run '^TestReadOnlyPerformanceBaseline$' -v -count=1
# Optional warm CPU and allocation profiles, local only (not uploaded).
GOMEMLIMIT=300MiB PERF_MAP_DIR="$d" PERF_COMPRESS=1 \
  PERF_PROFILE_DIR="$d/profiles" go test ./internal/citymap \
  -run '^TestReadOnlyPerformanceBaseline$' -v -count=1
```

SHA256 compressed transport: SPB
`819c2efb99d067ff8f35b2c9cdda121106c1c4ee8d4a605d79ef56030d3c9261`;
Samui `eac57166562f761659371531989a03845a412baf627e63cd8f92c5b12355ed51`;
Moscow `aa90d2acfa5345c787a18a53b40a37ee6d9744373a45a304f03ce58a115e7475`;
Bangkok `3f84e42f24dc355338c2081c98ff7d411abdc585fa7803fe5184e1ce298a9682`;
NYC `992fd915f8df8ab8d855bdc6b6bcbbe65d1d5eae77fcd1f597b50fd59fb378ce`.
Curated pin metadata SHA
`3556b8f067b0b0c4b2eea17ec1c4ffa0636f640950c6477ef781199bb93b49dd`.

Five fixed viewport centers: SPB 30.3351/59.9343, Moscow 37.6175/55.7558,
NYC −73.9857/40.7484, Bangkok 100.5169/13.7261, Samui 100.065/9.529.
Each bounds ±.004 longitude / ±.002 latitude, zoom 17. Feature counts
107/58/306/500 (truncated)/18 respectively. Five warmups then 30 viewport,
100 exact detail/status/suggestion, 50 first-page+featured iterations.
Synthetic empty owner journals are not the real user's data or photo coverage.

## Initial baseline: memory target unchanged

Interleaved default / 300 MiB / default / 300 MiB, all runs passed, provider
calls 0. Default live heap 262.6–262.8 MiB, RSS about 458–459 MiB, startup
13.1–23.3s. Existing production soft target 300 MiB: actual live heap
262.5–262.7 MiB, RSS 332–334 MiB, startup 35.7–45.6s, full fixture
131.17–153.69s (default 21.76–35.54s). Not a reason to increase memory
or cost: reduce allocations and live heap first.

Warm CPU profile at 300 MiB: 82% CPU in runtime GC background mark/drain.
Warm allocation profile delta about 1.11 GiB, including `io.ReadAll` flat
234 MiB, `diskCity.feature` cumulative 498 MiB; `MergeBuildingClaims`
237 MiB, `markViewportInfo` 181 MiB, `photoIdentity` 287 MiB cumulative
(overlapping call stacks, not additive). Sampled retained heap dominated by
map load/legacy index, not photo bytes. Independent trial sharing existing
immutable legacy House pointers saved less than 0.4 MiB live heap,
SPB viewport p95 494ms vs 303–386 baseline, total 132.49s; **discarded**.

## Decode-buffer candidate (independent interleaved repeat completed)

Same 300 MiB, identical fixed bounds/feature counts/meaningful flags and
serialized payload sizes. Reuse the city pack decoded scratch buffers
instead of allocating them afresh for every immutable feature. At most
two retained buffers per metro, each ≤64 KiB; never retain oversized
buffers, and never share returned JSON bytes or strings. Gzip CRC, decoded
512 KiB limit, identity checks and errors unchanged.

On 300 MiB we now have three baseline runs (121.75, 131.17, 153.69s)
and two decode-only runs (109.78, 124.85s), with an immediate interleaved
baseline3→candidate2. The last pair has no total-time improvement; do not
claim universal speedup from cloud CPU variation. All runs passed and
recorded zero provider calls; decoded data and JSON bytes are identical.
Live heap 262.5–262.7 MiB and RSS 332–334 MiB for baseline and candidate.

| operation | baseline p50 / p95 range ms | candidate p50 / p95 range ms | mean allocation change |
| --- | --- | --- | --- |
| SPB viewport | 166.5–191.4 / 284.9–385.6 | 161.6–191.6 / 292.7–431.2 | +1.0%, untouched path |
| Moscow viewport | 52.1–72.6 / 126.0–165.2 | 41.9–46.0 / 106.3–117.2 | −17.2% |
| NYC viewport | 376.6–460.0 / 570.9–641.7 | 370.9–381.0 / 516.6–640.6 | −15.4% |
| Bangkok viewport | 270.3–339.2 / 474.7–686.5 | 256.8–328.5 / 367.2–478.3 | −10.1% |
| Samui viewport (18 contours) | 2.4–4.3 / 20.5–23.4 | 2.0–3.7 / 14.0–21.2 | −3.2%, untouched path |
| Moscow first page + featured | 248.0–277.2 / 406.1–443.3 | 208.0–251.9 / 370.7–528.3 | −25.5% |
| NYC first page + featured | 319.0–461.2 / 471.5–852.3 | 264.2–308.1 / 508.7–635.0 | −32.7% |
| Bangkok first page + featured | 158.0–224.1 / 230.1–389.8 | 147.0–176.2 / 220.3–327.6 | −30.0% |
| Samui first page + featured (empty local ordinary cache) | 0.7–2.7 / 9.1–19.9 | 0.6–0.7 / 8.6–16.4 | −0.5%, untouched path |

Canonical status allocation reduction: Moscow −28.6%, NYC −41.0%,
Bangkok −12.3%; SPB/Samui unaffected. P95 ranges overlap for several
operations, especially NYC viewport and home feeds; no guaranteed lower
production tail latency claim. Stable effect is lower transient allocation,
with repeatably lower Moscow viewport median/p95 and lower NYC feed median.
No change to memory configuration, auth, AI quotas, fact visibility, source
or media retrieval.

Offline gzip level1 ratios (not enabled): NYC viewport 196496→44136 B,
BKK 217880→25968 B, NYC first page 199594→13023 B, Moscow 106748→8722 B.
Compression median ~12–25ms for these large payloads under GC pressure;
verify actual edge encoding and protected Vary/no-store before considering
a separate compression change.
