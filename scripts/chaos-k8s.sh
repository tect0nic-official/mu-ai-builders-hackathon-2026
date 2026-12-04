#!/usr/bin/env bash
# Chaos test against the k3s deployment: delete worker, otel-collector and one api pod while an
# incident (scenario A) is approved and executed. Only deletes pods; no config changes.
# Usage: scripts/chaos-k8s.sh   (needs ssh alias mu-vps; BASE, NS, SCENARIO overridable)
set -uo pipefail
BASE=${BASE:-http://160.25.5.64:8080}
NS=${NS:-mu}
SC=${SCENARIO:-A}
K="ssh mu-vps kubectl -n $NS"
FAILS=0
check() { if [ "$2" = "ok" ]; then echo "PASS  $1"; else echo "FAIL  $1 ($2)"; FAILS=$((FAILS+1)); fi; }
api() { # method path role key [body]
  curl -sS -m 30 -X "$1" "$BASE$2" -H "X-Actor: chaos" -H "X-Role: $3" ${4:+-H "Idempotency-Key: $4"} \
    -H 'Content-Type: application/json' ${5:+-d "$5"}
}
j() { python3 -c "import sys,json; d=json.load(sys.stdin); print($1)" 2>/dev/null; }
RUN=$(date +%s)

echo "== run scenario $SC"
INC=$(api POST "/scenarios/$SC/run" operator "chaos-run-$RUN" | j "d['id']")
[ -n "$INC" ] || { echo "FAIL  scenario run"; exit 1; }
echo "incident $INC"

echo "== kill worker pod before attribution drains"
$K delete pod -l app=worker --wait=false >/dev/null
for _ in $(seq 60); do
  [ "$(api GET "/incidents/$INC" viewer | j "d['status']")" = ATTRIBUTED ] && break; sleep 2
done
check "incident attributed after worker restart (outbox not lost)" \
  "$([ "$(api GET "/incidents/$INC" viewer | j "d['status']")" = ATTRIBUTED ] && echo ok || echo not-attributed)"

PLAN=$(api POST "/incidents/$INC/plans" operator "chaos-plan-$RUN")
PID=$(echo "$PLAN" | j "d['plans'][-1]['id']")
AID=$(echo "$PLAN" | j "[a['id'] for a in d['plans'][-1]['actions'] if a['kind']=='roll_back'][0]")
APPROVE="{\"plan_id\":\"$PID\",\"action_id\":\"$AID\",\"decision\":\"approve\",\"reason\":\"chaos\"}"
EXEC="{\"plan_id\":\"$PID\",\"action_id\":\"$AID\"}"
api POST "/incidents/$INC/approvals" approver "chaos-appr-$RUN" "$APPROVE" >/dev/null

echo "== delete worker, otel-collector and one api pod, then execute with retries (same key)"
$K delete pod -l app=worker --wait=false >/dev/null
$K delete pod -l app=otel-collector --wait=false >/dev/null
$K get pods -l app=api -o name | head -1 | xargs -r $K delete --wait=false >/dev/null
KEY="chaos-exec-$RUN"
CODES=""
for _ in $(seq 20); do
  C=$(curl -s -o /dev/null -w '%{http_code}' -m 30 -X POST "$BASE/incidents/$INC/actions" -H 'X-Actor: chaos' -H 'X-Role: operator' \
    -H "Idempotency-Key: $KEY" -H 'Content-Type: application/json' -d "$EXEC")
  CODES="$CODES $C"; [ "$C" = 200 ] && break; sleep 2
done
echo "execute codes:$CODES"
# parallel replays across whatever api pods are up
for _ in $(seq 10); do
  curl -s -o /dev/null -m 30 -X POST "$BASE/incidents/$INC/actions" -H 'X-Actor: chaos' -H 'X-Role: operator' \
    -H "Idempotency-Key: $KEY" -H 'Content-Type: application/json' -d "$EXEC" &
done; wait

echo "== assertions"
H=$(api GET "/history/$INC" viewer)
EXECUTED=$(echo "$H" | j "sum(1 for e in d if e['type']=='action_executed')")
DUPIDS=$(echo "$H" | j "len(d)-len({e['id'] for e in d})")
APPROVALS=$(echo "$H" | j "sum(1 for e in d if e['type']=='approval_granted')")
check "exactly one action_executed (got $EXECUTED)" "$([ "$EXECUTED" = 1 ] && echo ok || echo "$EXECUTED")"
check "exactly one approval_granted (got $APPROVALS)" "$([ "$APPROVALS" = 1 ] && echo ok || echo "$APPROVALS")"
check "no duplicate history event ids" "$([ "$DUPIDS" = 0 ] && echo ok || echo "$DUPIDS dup")"
ST=$(api GET "/incidents/$INC" viewer | j "d['status']")
check "incident state consistent (VERIFYING, got $ST)" "$([ "$ST" = VERIFYING ] && echo ok || echo "$ST")"

echo "== readyz recovers within 120s"
OK=bad; for _ in $(seq 60); do
  [ "$(curl -s -m 5 "$BASE/readyz" | j "d['status']")" = ready ] && OK=ok && break; sleep 2
done
check "readyz ready" "$OK"
PODS=$($K get pods --no-headers | awk '$3!="Running" && $3!="Completed"{print $1":"$3}')
check "all pods Running" "$([ -z "$PODS" ] && echo ok || echo "$PODS")"

echo "== verify + close"
api POST "/incidents/$INC/verification" operator "chaos-ver-$RUN" '{"cause_removed":true,"symptom_resolved":true,"notes":"chaos"}' >/dev/null
FIN=$(api POST "/incidents/$INC/closure" operator "chaos-close-$RUN" '{"summary":"chaos test"}' | j "d['status']")
check "incident RESOLVED (got $FIN)" "$([ "$FIN" = RESOLVED ] && echo ok || echo "$FIN")"

[ $FAILS -eq 0 ] && echo "CHAOS RESULT: PASS" || echo "CHAOS RESULT: FAIL ($FAILS)"
exit $((FAILS>0))
