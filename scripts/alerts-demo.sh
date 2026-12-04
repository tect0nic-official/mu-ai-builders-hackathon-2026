#!/usr/bin/env bash
# Trigger PageBurnRate, ActionQueueStalled, ControllerReverted against a deployment and
# record fire AND clear timestamps into docs/ALERTS.md. Usage: scripts/alerts-demo.sh [--dry-run]
set -euo pipefail
BASE="${BASE:-http://160.25.5.64:8080}"
PROM="${PROM:-http://160.25.5.64:9090}"
SSH="${SSH:-ssh mu-vps}"
OUT="${OUT:-docs/ALERTS.md}"
TIMEOUT="${TIMEOUT:-600}"
DRY=0; [ "${1:-}" = "--dry-run" ] && DRY=1

run() { if [ "$DRY" = 1 ]; then echo "DRY: $*"; else "$@"; fi; }
state() { # 0/1 whether alert is firing
  [ "$DRY" = 1 ] && { echo 0; return; }
  curl -fsS "$PROM/api/v1/alerts" | jq -r --arg n "$1" '[.data.alerts[]|select(.labels.alertname==$n and .state=="firing")]|length>0|if . then 1 else 0 end'
}
wait_state() { # alert want(1|0)
  local t=0
  while [ "$(state "$1")" != "$2" ]; do
    [ "$DRY" = 1 ] && return 0
    sleep 10; t=$((t+10)); [ $t -ge "$TIMEOUT" ] && { echo "timeout $1 want=$2" >&2; return 1; }
  done
}
now() { date -u +%FT%TZ; }
log() { printf '| %s | %s | %s | %s |\n' "$1" "$2" "$3" "$4" | { [ "$DRY" = 1 ] && cat || tee -a "$OUT"; }; }

[ "$DRY" = 1 ] || { [ -s "$OUT" ] || printf '# Alert fire/clear log\n\n| Alert | Trigger | Fired (UTC) | Cleared (UTC) |\n|---|---|---|---|\n' > "$OUT"; }

# 1. PageBurnRate: run scenario A until it fires; clears when the incident closes (burn gauge reset).
run curl -fsS -X POST "$BASE/scenarios/A/run" -H 'Content-Type: application/json' -d '{}' >/dev/null
wait_state PageBurnRate 1; f=$(now)
echo "PageBurnRate fired $f; close the incident in the UI (or POST /incidents/{id}/closure) to clear" >&2
wait_state PageBurnRate 0; log PageBurnRate "scenario A" "$f" "$(now)"

# 2. ActionQueueStalled: stop the worker so the outbox ages past 120s, then restore.
run $SSH kubectl -n mu scale deploy/worker --replicas=0
run curl -fsS -X POST "$BASE/scenarios/A/run" -H 'Content-Type: application/json' -d '{}' >/dev/null
wait_state ActionQueueStalled 1; f=$(now)
run $SSH kubectl -n mu scale deploy/worker --replicas=1
wait_state ActionQueueStalled 0; log ActionQueueStalled "worker scaled to 0 then restored" "$f" "$(now)"

# 3. ControllerReverted: scenario G (self-heal owner) executed; clears 5m after last revert.
run curl -fsS -X POST "$BASE/scenarios/G/run" -H 'Content-Type: application/json' -d '{}' >/dev/null
echo "Execute the scenario G plan in the UI to trigger the revert" >&2
wait_state ControllerReverted 1; f=$(now)
wait_state ControllerReverted 0; log ControllerReverted "scenario G execute" "$f" "$(now)"
