#!/usr/bin/env bash
# Smoke-run baseline scenarios A-H against a running stack; one verdict line per scenario.
# Usage: BASE=http://localhost:8080 tools/e2e_scenarios.sh [A B ...]
set -uo pipefail
BASE=${BASE:-http://localhost:8080}
WAIT=${WAIT:-30}
command -v jq >/dev/null || { echo "jq required" >&2; exit 2; }
H=(-H "X-Actor: e2e-operator" -H "X-Role: operator")
rc=0
for s in "${@:-A B C D E F G H}"; do
  for sc in $s; do
    key="e2e-$sc-$(date +%s%N)"
    out=$(curl -sS -m 15 -X POST "${H[@]}" -H "Idempotency-Key: $key" "$BASE/scenarios/$sc/run") || { echo "$sc FAIL curl"; rc=1; continue; }
    id=$(jq -r '.id // empty' <<<"$out")
    [ -n "$id" ] || { echo "$sc FAIL $(jq -c . <<<"$out" 2>/dev/null || echo "$out")"; rc=1; continue; }
    inc=$out
    for _ in $(seq "$WAIT"); do
      st=$(jq -r .status <<<"$inc")
      [ "$st" != DETECTED ] && [ "$(jq -r .processing_state <<<"$inc")" != processing ] && break
      sleep 1
      inc=$(curl -sS -m 15 "${H[@]}" "$BASE/incidents/$id")
    done
    jq -r --arg sc "$sc" --arg id "$id" '
      "\($sc) \($id) status=\(.status) severity=\(.severity) burn=\(.indicator.burn_rate // 0 | . * 100 | round / 100) uv_err=\(.indicator.user_visible.errors)/\(.indicator.user_visible.requests) attribution=\(if (.attribution.object_name // "") == "" then "unknown" else "\(.attribution.object_kind)/\(.attribution.object_name).\(.attribution.field)" end)"' <<<"$inc"
    [ "$(jq -r .status <<<"$inc")" = DETECTED ] && { echo "$sc WARN attribution not completed within ${WAIT}s"; rc=1; }
  done
done
exit $rc
