# TODO — CHA-BAGAN OPS AI

How to use: update in the same PR as the work. Format `- [ ] task (#issue) @owner`.
Freeze: **Sat 2026-12-05 08:00 BST**. Build R1-R17 on scenarios A-R (Part II overrides Part I). Use `fixtures/corrected/`.
Rule: depth before breadth. One scenario through the whole chain beats eight half-chains.

## v1 (target: 3 h) — Scenario A end-to-end, A-H replay, UI, 2 instances + LB
- [ ] Import fixtures, tools, reference stack, Makefile (#5)
- [ ] Go domain core: SLI/exclusions/burn ladder, blast/severity, recovery ladder, safety chain, lifecycle, arch test (#6)
- [ ] Infra: Postgres schema, nginx LB (api-1/api-2), observability stack + R13 alerts (#7)
- [ ] Operator UI: dashboard, incident detail, approvals, kill switch, history (#8)
- [ ] API + use cases + Postgres adapter + reasoning (LLM/rules/fault) + attribution (#9)
- [ ] Demo pass: A → attributed → plan → refuse/approve → execute (replay 200) → verify → close
- [ ] README: setup, config, demo roles, seed/reset, AI approach, limitations (statement §15)

## Final readiness (statement §15) — tick before freeze
- [ ] Teammate can follow README and start the app
- [ ] R1-R6 visible in demo; AI contribution explainable
- [ ] All 8 baseline scenarios A-H reproducible
- [ ] Incidents, budgets, history survive refresh AND restart (Postgres, not memory store)
- [ ] Repo accessible to judges (private OK; add judges as collaborators on request); frozen commit hash noted
- [ ] Every member can explain their contribution
- [ ] Checkpoint 2: give repo URL to judges
- [ ] No source/prompt/model change after 08:00 freeze. Keep Gemini keys valid until presentations end (Sat ~16:00), revoke after.

## v2 — Part II depth
- [ ] R7 Collect: replay advanced fixtures through Collector; split sampler, 90 s outage degraded mode
- [ ] R8 Observe: 72 h counters, 4 tiers, counter reset, scrape gap, latency SLI, per-merchant M-1007, timeslices, OpenSLO export
- [ ] R9 Correlate: PromQL/LogQL/TraceQL adapters, join gaps, orphan CLIENT span
- [ ] R10 Attribute: response_flags × reporter, 4 change sources, ranking, mechanism over recency (I, J, K, L)
- [ ] R11 Remediate: Git revert Saga, sync window, revert-conflict, Flux slow regression
- [ ] R12 Verify: cause-removed vs symptom-resolved, metastable storm (M)
- [ ] R13 Meta: platform OTel spans per stage/tool/LLM call, own SLO, dead-man's switch, 3 alerts fire+clear
- [ ] R14 Learn: calibration metrics, post-incident review, operator correction reuse
- [ ] R15/R16 Bounded agent: typed tools, trajectory, L0-L3, budgets; Q prompt injection, R faulty model
- [ ] Docs: 5 ADRs + C4 context/container diagrams

## Later / optional
- [ ] Observability baseline for generic services: Sentry (#2)
- [ ] Object storage (RustFS) + nginx edge (#3)
- [ ] Branch protection on main
- [ ] Backup recorded demo video

## Team split (suggested)
- Core engine R1-R3 + architecture → @owner-1
- API + persistence + lifecycle + idempotency → @owner-2
- UI + demo flow → @owner-3
- Fixtures + OTel + LLM/agent + README → @owner-4

## Done
- [x] R7 live Prometheus/Loki/Tempo adapters + degraded mode; R13 self-telemetry, alerts (CollectorDown verified fire+clear) (#31)
- [x] Bootstrap scaffold (#1)
