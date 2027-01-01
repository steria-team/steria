#!/usr/bin/env bash
set -euo pipefail
WORK="$1"
REPO="$2"
EVIDENCE="$WORK/evidence"
python3 -c 'import socket; assert {n for _,n in socket.if_nameindex()}=={"lo"}'
python3 "$REPO/tool/backend-tail-repeat/tail_bc.py" \
  --b-binary "$WORK/steria-b" --c-binary "$WORK/steria-c" \
  --work "$WORK" --fixture "$REPO/tool/backend-tail-repeat/frozen-a-paths.json" --out "$EVIDENCE" \
  > "$EVIDENCE/paired-http-log.txt" 2>&1
