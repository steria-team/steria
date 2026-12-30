# Street-photo footprint geometry — offline research prototype

Status: **synthetic test only; not production; no image taken, fetched, shown,
accepted, or supplied to an AI model.** This is a manual-review ordering
heuristic, not a recognition system, source matcher, or benchmark score.
A "framed_candidate" is a geometric candidate only, not a found photo.
Do not change frozen96 Moscow / frozen80 Samui or the existing strict/display
metrics on the basis of this experiment.

## Interface and run

Python 3 standard library only. No API, filesystem reads/writes, provider,
credentials, image processing, or third-party library inside the ranker.
`rank_candidates(target_polygon, cameras, neighbors=None)` accepts a
GeoJSON Polygon (single simple exterior ring of lon/lat), a list of Camera
records, and optional neighboring **distinct** building polygons from the
same map snapshot. An explicit empty list means the caller supplied no
neighboring polygons; None means no occlusion data available.
Every row has `review_required: true` and `geometry_only: true`.
There is no "accepted" or "identity matches" state.

Run from the directory:
```sh
PYTHONDONTWRITEBYTECODE=1 python -m unittest -v
```

## Calculation

1. Approximate local tangent plane with camera as origin:
   east x = R·cos(camera latitude)·Δlongitude; north y = R·Δlatitude,
   angles in radians, R = 6,371,008.8 m. WGS84 lon/lat inputs are bounded.
   This approximation is appropriate only for short distances. Antimeridian,
   polar, holes, multipolygon, degenerate and self-intersecting input fail
   closed instead of silently repairing or merging outlines.
2. Compute nearest distance from camera to polygon edges and even-odd
   point containment. Inside/on-boundary -> not a usual exterior candidate.
   Distance <3 m or >250 m, or target vertices >500 m, abstains.
3. For each vertex use true-north-clockwise bearing atan2(east,north).
   Sort on circle and remove largest gap, recovering shortest containing
   angular arc. This handles north wrap (359°/0°). Span ≥180°, near zero,
   or <3° is ambiguous. The interval is geometric, not image pixels.
4. Input heading is explicitly **true-north camera optical axis**, not
   necessarily vehicle direction; FoV is explicitly **horizontal**
   angular width in degrees, not a pixel count or diagonal. Normal
   perspective FoV must be 0<FoV<180. Compare arc and frame interval
   heading±FoV/2. Compute fraction of target angular arc inside frame,
   center offset, angular frame fill; behind or disjoint -> not framed.
   Nominally partial -> partial candidate.
5. Dilation margin = heading uncertainty + asin(min(1,
   (position uncertainty + 2 m map margin)/nearest target distance)).
   If caller has no accuracy estimate, choose illustrative defaults
   5 m / 10° and flag assumptions. Only completely framed with margin
   can enter a framed category. These are uncalibrated review heuristics,
   not a statistical probability, and no claim of true accuracy.
6. Sample 31 evenly spaced interior bearings across the target arc. For
   each ray calculate nearest forward ray/edge intersection with target
   and each neighboring footprint. A nearer neighbor by >2 m flags
   potential plane occlusion; near tie also flags uncertainty. Any blocked
   or tied sampled ray is categorized conservatively. This is **not**
   visibility proof: building heights, pitch, terrain, trees, cars,
   overhangs, windows, interior courtyards, stale map data or narrow gaps
   are not modeled. A nonintercepting closer neighbor occupying comparable
   field and similarly near center is separately ambiguous.
7. Sort deterministically by the review category, target coverage,
   sampled occlusion, center offset, angular span, distance, and immutable
   candidate ID as final tie-breaker. No nearest-neighbor-only match.
   Panorama records are always manual (no crop, no re-projection).
   Missing heading or FoV cannot enter framed category. If neighbor data
   absent the status differs from an explicit empty list.

Fixture tests cover target centered and robustly framed despite a closer
off-axis neighbor, closer competing facade, complete and partial occlusion,
behind-camera, partial FoV, uncertain margin, camera within footprint
or boundary, missing heading/FoV, wide/panorama, geometry validation,
distance bounds, north wrap, and deterministic tie ordering.

## Future KartaView metadata adapter, not executed here

Official documentation for [Photos](https://kartaview.org/doc/photos)
lists per-photo lat/lng, heading, fieldOfView, projection, projectionYaw,
shotDate, sequenceId, sequenceIndex and visibility. [Sequences](https://kartaview.org/doc/sequences)
lists cameraParameters.hFoV and vFoV. [FAQ](https://kartaview.org/doc/faq)
documents nearby photo search; requests here are deliberately **not** made.
Use raw capture lat/lng rather than snapped matchLat/matchLng. The ranker
must not use heading as optical-axis true-north or fieldOfView as horizontal
without validating provider semantics/calibration and original projection.
Parse numeric strings strictly, reject unknown/sentinel NaN/Infinity
and unmatched units. If direction/frame alignment cannot be established,
leave missing metadata and at most manual review. Sphere/panorama retains
manual status, no derived crop or render. Never treat vehicle trajectory
or closest road point as view direction. Device/sequence-level horizontal
FoV is a possible fallback only if confirmed applicable to the actual frame.
Store source ID/date, provider metadata provenance, observed retrieval
time, exact target feature ID and geometry snapshot for any later review.
Do not expose precise incidental personal travel records.

KartaView [terms §4](https://kartaview.org/terms) state street imagery and
3D spatial data are CC BY-SA 4.0, credit Grab and contributors; this project's
approved policy is **display-original only** if exact identity, attribution,
license, source link and allowed access are independently reviewed; no
AI input or processed derivative. Do not use arbitrary provider thumbnails,
download URLs or copyrighted images as AI references. No new provider use
authorized by this prototype. Any subsequent pilot must obey provider
rate limits, stop on access restriction, cache metadatas/avoid duplicates
by ID and use fixed sample with no selective denominator change.

## Scoring and limits

A closer building, position inside the target, full angular containment,
appearing on same street, or even a clear unobstructed *projected*
footprint can all yield the wrong photographed building. A photo may be
cropped, rotated, stitched, outdated, blurred or missing the facade
vertically. Geometry merely prioritizes manual independent recognition.
It is not evidence of facade identity, copyright status, visibility,
image quality, eligible AI input or source availability. For actual photo
benchmark, independently validate exact physical target in original,
public source license/author, no proxy/AI use for BY-SA, then count
display vs AI-eligible separately. Report unavailable/unresolved/wrong
separately; don't change fixed denominators.

Code supports short-range simple exteriors and <=512 outline vertices,
<=64 optional neighboring polygons. O(n²) ring topology validation and
sampled rays are intentional for a small offline fixture, not designed
as a server hot path. Narrow occluders can fall between rays, and absence
of neighbors must not be read as absence of blockers. No actual production
data, images, paid requests, provider API calls, commits or deployments
are part of this prototype.
