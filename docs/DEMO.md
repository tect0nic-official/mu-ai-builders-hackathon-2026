# CHA-BAGAN OPS AI — Judge demo runbook (≈3 minutes)

Live: **http://160.25.5.64/** (commander) · API **:8080** · Grafana **:3001**.
Run scenarios **one at a time** (~30s apart) — the LLM throttles under bursts and `/scenarios/*/run` is rate-limited.

## 0. One sentence
When a payment platform breaks, the on-call engineer blames the wrong service and loses 20+ minutes. This is an **AI incident commander**: it measures the *honest* user-facing SLI, attributes the *real* cause with evidence, proposes a fix behind **9 safety guards + human approval**, executes via a durable outbox, and verifies before closing. **AI proposes; code decides.**

## 1. Dashboard (30s)
Open `/`. Point at the KPI strip (SLO compliance, worst burn, kill switch), the **scenario categories** (A–R), **Platform health**, and the **LLM: live** badge.

## 2. The core — Scenario A (90s)
1. **Scenarios → Baseline A–H → A**. Open the incident.
2. Read the **SUMMARY** (LLM-written): *"payments-api 14.2% errors on 4,260 requests because ledger-service maxConnections was cut 200→20 (commit a41f9c2). Revert it."*
3. KPIs: **Burn 142×, SLI 85.8%** — the honest number (canary/retries/rate-limits stripped).
4. **Attribution** tab — object, field, old→new, commit, author, **evidence**, and what was **ruled out**. Not a guess.
5. **Plans & actions** — the recovery ladder (least-invasive first); each action tagged idempotent/reversible/approval/blast and gated by **9 guards**.
6. Approve → Execute → **Verify** → **Resolved**.

## 3. Safety & honesty (45s)
- **Scenario G** → **ESCALATED**: refuses to fight GitOps (would flap). Shows "self_heal_ownership".
- **Scenario H** → **NEEDS_REVIEW**: insufficient evidence → asks a human instead of guessing (use the **Correct** form — it prefills from a candidate).
- **Scenario L** → **Services** tab: ledger-service at 0% SLI / 1000× burn — the real cause is the saturated upstream DB, not payments-api.

## 4. It's real & resilient (15s)
- **R17**: nginx → **2 API pods**; kill one mid-incident, the LB reroutes (see `x-instance-id`).
- **R7/R13**: full OpenTelemetry → Prometheus/Loki/Tempo/Grafana; the platform alerts on itself (`docs/ALERTS.md` has a real **PageBurnRate** and **CollectorDown** fire/clear).
- **R14**: `/calibration` + Brier score; `scripts/calibration-demo.sh` shows a correction changing a later decision.
- Fallback: LLM down → recorded replay → deterministic rules (the **LLM** badge shows degraded, not hidden).

## 5. Bonus — closed loop with GitHub (30s)
A separate **Kolapata Pay** app (local): click **Send to AI** → POSTs live telemetry to `/scenarios/Kolapata/run` → a real incident appears here → on NEEDS_REVIEW/ESCALATED it **auto-files a GitHub issue**. Activity on the incident posts **comments** on that issue; **closing the issue resolves the incident** (signed webhook). Status changes map to incident states.

## Close
"22 minutes of blind guessing → a 30-second, evidence-backed, safe decision — human still on the button."

## Appendix — endpoints
`GET /health` (8-component), `GET /slo`, `GET /services`, `GET /incidents`, `GET /status` (public), `POST /scenarios/{A..R}/run`, `POST /scenarios/Kolapata/run` (live ingest), `POST /webhooks/github` (signed).
