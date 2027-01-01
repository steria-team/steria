#!/usr/bin/env bash
set -euo pipefail
WORK="$1"
REPO="$2"
python3 -c 'import socket; assert {n for _,n in socket.if_nameindex()}=={"lo"}'
env -i PATH=/usr/bin:/bin HOME="$WORK" GOMAXPROCS=2 GOMEMLIMIT=300MiB \
  PERF_MAP_DIR="$WORK/map-data" PERF_PROFILE_DIR="$WORK/evidence/profiles" \
  PERF_FIXTURE="$REPO/tool/backend-guest-profile/frozen-a-paths.json" \
  "$WORK/guest-profile.test" -test.run '^TestPairedGuestWarmProjectionProfile$' -test.v \
  > "$WORK/evidence/guest-profile-log.txt" 2>&1
grep -q 'PROVIDERS=nil' "$WORK/evidence/guest-profile-log.txt"
