#!/usr/bin/env bash
set -euo pipefail
WORK="$1"
REPO="$2"
EVIDENCE="$WORK/evidence"
python3 -c 'import socket; assert {n for _,n in socket.if_nameindex()}=={"lo"}'
env -i PATH=/usr/bin:/bin HOME="$WORK" GOMAXPROCS=2 GOMEMLIMIT=300MiB MAP_NYC_ENABLED=true \
  PERF_MAP_DIR="$WORK/map-data" PERF_JOURNAL_DIR="$WORK/journals" \
  "$WORK/journal-generator.test" -test.run '^TestGenerateSyntheticJournalCalibration$' -test.v \
  > "$EVIDENCE/generator-log.txt" 2>&1
grep -q 'RECOVERY_UNKNOWN_ONLY; PROVIDERS=nil' "$EVIDENCE/generator-log.txt"
cp "$WORK/journals/journal-meta.json" "$EVIDENCE/journal-meta.json"
python3 "$REPO/tool/backend-journal-calibration/journal_calibration.py" \
  --b-binary "$WORK/steria-b" --c-binary "$WORK/steria-c" --work "$WORK" \
  > "$EVIDENCE/calibration-log.txt" 2>&1
