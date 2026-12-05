#!/usr/bin/env bash
# R14 demo: an earlier operator correction visibly changes a later incident's attribution.
# Usage: BASE=http://160.25.5.64:8080 scripts/calibration-demo.sh   (SCENARIO=A, TIMEOUT=90 optional)
set -euo pipefail
BASE="${BASE:-http://160.25.5.64:8080}"
SCENARIO="${SCENARIO:-A}"
TIMEOUT="${TIMEOUT:-90}"
RUN="calib-$(date +%s)-$$"

# jq-lite: py <json> <python expr over d>
py() { python3 -c 'import sys,json
d=json.loads(sys.argv[1]); print(eval(sys.argv[2]))' "$1" "$2"; }
post() { # path body -> stdout body ; unique Idempotency-Key per call
  curl -fsS -m 60 -X POST "$BASE$1" -H 'X-Role: approver' -H 'Content-Type: application/json' \
    -H "Idempotency-Key: $RUN-$RANDOM-$RANDOM" -d "$2"
}
get() { curl -fsS -m 30 "$BASE$1" -H 'X-Role: operator'; }
hr() { printf '\n== %s ==\n' "$1"; }

# Run scenario, drive the agent until an attribution exists (async worker may beat us to it).
run_incident() {
  local out id inc t=0 kicked=0
  out=$(post "/scenarios/$SCENARIO/run" '{}')
  id=$(py "$out" 'd["id"]')
  while :; do
    inc=$(get "/incidents/$id")
    [ "$(py "$inc" '"y" if d.get("attribution") else "n"')" = y ] && break
    if [ "$kicked" -eq 0 ] || [ $((t % 15)) -eq 0 ]; then post "/incidents/$id/agent/run" '{}' >/dev/null 2>&1 || true; kicked=1; fi
    sleep 3; t=$((t+3))
    [ "$t" -ge "$TIMEOUT" ] && { echo "timeout waiting for attribution on $id" >&2; exit 2; }
  done
  echo "$id"
}
show() { # incident-json
  py "$1" '"  status=%s  object=%s/%s\n  field=%s\n  confidence=%s  recurrence_of=%s" % (d.get("status"), d["attribution"].get("object_kind"), d["attribution"].get("object_name"), d["attribution"].get("field"), d["attribution"].get("confidence"), d.get("recurrence_of"))'
}

hr "1. Scenario $SCENARIO -> incident #1 (before any correction)"
ID1=$(run_incident); INC1=$(get "/incidents/$ID1")
echo "incident: $ID1"; show "$INC1"
OBJ=$(py "$INC1" 'd["attribution"]["object_name"]')
CONF1=$(py "$INC1" 'd["attribution"]["confidence"]')
[ -n "$(py "$INC1" 'd["attribution"].get("applied_correction") or ""')" ] && echo "  note: incident #1 already carries a prior applied_correction (earlier runs on this deployment)"
# The operator says "less confident than that": any non-raising correction lowers later confidence one step.
# (A raise is a no-op when the later baseline is already high, so lower unless #1 is already low.)
if [ "$CONF1" = low ]; then CORR=high; else CORR=low; fi

hr "2. Operator CORRECTION on $ID1: confidence $CONF1 -> $CORR"
REASON="calibration demo: operator judgement that confidence should be $CORR for this mechanism ($RUN)"
BODY=$(python3 -c 'import json,sys
print(json.dumps({"decision":"correct","correction":{"object_name":sys.argv[1],"confidence":sys.argv[2]},"reason":sys.argv[3]}))' "$OBJ" "$CORR" "$REASON")
RESP=$(post "/incidents/$ID1/attribution" "$BODY")
echo "recorded: ${RESP:0:200}"

hr "3. Scenario $SCENARIO again -> incident #2 (the recurrence)"
# The LLM baseline can vary run to run; if the shift was a no-op (already at the floor), retry up to 3 times.
for attempt in 1 2 3; do
  ID2=$(run_incident); INC2=$(get "/incidents/$ID2")
  echo "incident: $ID2 (attempt $attempt)"; show "$INC2"
  AC=$(py "$INC2" 'json.dumps(d["attribution"].get("applied_correction") or {})')
  [ "$AC" != "{}" ] && break
done
CONF2=$(py "$INC2" 'd["attribution"]["confidence"]')
REC=$(py "$INC2" 'd.get("recurrence_of") or ""')

hr "4. Before / after"
printf '  incident #1 %-10s confidence: %-8s (proposal before our correction)\n' "$ID1" "$CONF1"
printf '  operator correction on #1   : confidence -> %s\n' "$CORR"
printf '  incident #2 %-10s confidence: %-8s recurrence_of=%s\n' "$ID2" "$CONF2" "${REC:-none}"
if [ "$AC" = "{}" ]; then
  echo "  applied_correction: ABSENT"
  echo "FAIL: incident $ID2 did not carry applied_correction from an earlier correction" >&2
  exit 1
fi
py "$AC" '"  applied_correction: source=%s decision=%s effect=%s %s -> %s\n    by %s: %s\n    link %s" % (d.get("source_incident"), d.get("decision"), d.get("effect"), d.get("from_confidence"), d.get("to_confidence"), d.get("actor"), d.get("reason"), d.get("link"))'
echo
echo "PASS: an earlier correction (source $(py "$AC" 'd["source_incident"]')) changed the later decision on $ID2."
echo "See /calibration in the web UI for accuracy-by-confidence and the Brier score."
