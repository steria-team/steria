#!/usr/bin/env bash
set -euo pipefail
WORK="$1"
REPO="$2"
EVIDENCE="$WORK/evidence"
python3 -c 'import socket; assert {n for _,n in socket.if_nameindex()}=={"lo"}'
python3 "$REPO/tool/backend-paired-ab/paired_http.py" \
  --a-binary "$WORK/steria-a" --b-binary "$WORK/steria-b" \
  --work "$WORK" --fixture "$REPO/tool/backend-paired-ab/frozen-a-paths.json" --out "$EVIDENCE" \
  > "$EVIDENCE/paired-http-log.txt" 2>&1
mkdir -p "$EVIDENCE/guest-profile"
env -i PATH="/usr/bin:/bin" HOME="$WORK" GOMAXPROCS=2 GOMEMLIMIT=300MiB \
  PERF_MAP_DIR="$WORK/map-data" PERF_PROFILE_DIR="$EVIDENCE/guest-profile" \
  PERF_FIXTURE="$REPO/tool/backend-paired-ab/frozen-a-paths.json" \
  "$WORK/guest-profile.test" -test.run '^TestPairedGuestWarmProjectionProfile$' -test.v \
  > "$EVIDENCE/guest-profile-log.txt" 2>&1
grep -q 'PROVIDERS=nil' "$EVIDENCE/guest-profile-log.txt"
