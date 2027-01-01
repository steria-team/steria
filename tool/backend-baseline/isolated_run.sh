#!/usr/bin/env bash
set -euo pipefail
WORK="$1"
REPO="$2"
EVIDENCE="$WORK/evidence"
# Recheck network using kernel interface enumeration, not a proxy convention.
python3 -c 'import socket; assert {n for _,n in socket.if_nameindex()}=={"lo"}'
# No inherited OAuth/Yandex/provider settings in actual binary (Python constructs
# explicit synthetic local env). Both server and load client are in this namespace.
python3 "$REPO/tool/backend-baseline/http_baseline.py" \
  --binary "$WORK/steria" --map-dir "$WORK/map-data" --out "$EVIDENCE" \
  --source-sha 6cebcc651f577ed91077a2bb90fca42d99d6eeb7 --expected-version 0.41.1 \
  > "$EVIDENCE/http-summary-log.txt" 2>&1
# Existing exact opt-in citymap benchmark uses a mock that fails any dispatch.
# It is a separate local processing profile and not included in HTTP throughput.
mkdir -p "$EVIDENCE/profiles"
env -i PATH="/usr/bin:/bin" HOME="$WORK" GOMAXPROCS=2 GOMEMLIMIT=300MiB \
  PERF_MAP_DIR="$WORK/map-data" PERF_PROFILE_DIR="$EVIDENCE/profiles" PERF_COMPRESS=1 \
  "$WORK/citymap-profile.test" -test.run '^TestReadOnlyPerformanceBaseline$' -test.v \
  > "$EVIDENCE/profile-run.txt" 2>&1
grep -q 'PROVIDER_CALLS=0' "$EVIDENCE/profile-run.txt"
