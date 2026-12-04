# TODO — CHA-BAGAN OPS AI

How to use: update in the same PR as the work. Format `- [ ] task (#issue) @owner`.
Freeze: **Sat 2026-12-05 08:00 BST**. Build R1-R17 on scenarios A-R (Part II overrides Part I). Use `fixtures/corrected/`.
Rule: depth before breadth. One scenario through the whole chain beats eight half-chains.

## In progress
- [ ] VPS deployment (#39)
- [ ] R7 live Collector + Prometheus/Loki/Tempo adapters, degraded mode; R13 platform self-telemetry, own SLO, dead-man's switch, alerts fire + clear (#31)
- [ ] R10 all four change sources, candidate ranking + discriminator (I, J, K, L), authorship roles (#32)

## Next (open an issue before starting)
- [ ] R12 scenario M: cause removed vs symptom persists, held load-shedding
- [ ] R11 Git revert-PR Saga (sync window, revert conflict, Flux slow regression)
- [ ] R14 calibration metrics, post-incident review generation, operator-correction reuse
- [ ] P: detect rewritten history; list what evidence is missing
- [ ] UI: show `slo_eval` and ranked candidates
- [ ] Backup recorded demo video
- [ ] Fill team submission form
- [ ] Checkpoint 2: give repo URL to judges

## Final readiness (statement §15) — tick before freeze
- [ ] Teammate can follow README and start the app
- [x] R1-R6 visible in demo; AI contribution explainable
- [x] All 8 baseline scenarios A-H reproducible
- [x] Incidents, budgets, history survive refresh AND restart (Postgres)
- [ ] Repo accessible to judges (private OK; add judges on request); frozen commit hash noted
- [ ] Every member can explain their contribution (study `rnd/06-judge-qa.md`)
- [ ] No source/prompt/model change after 08:00 freeze. Keep Gemini keys valid until presentations end, revoke after.

## Team split (suggested)
- Core engine R1-R3 + architecture → @owner-1
- API + persistence + lifecycle + idempotency → @owner-2
- UI + demo flow → @owner-3
- Fixtures + OTel + LLM/agent + README → @owner-4

## Done
- [x] Edge rate limit on /scenarios/*/run; alert fire/clear log in docs/ALERTS.md (#143)
- [x] Review question skips ruled-out changes (#141)
- [x] Scenario/e2e/lifecycle tests run on both Postgres and in-memory stores in CI (#139)
- [x] Part II slo_eval persisted; N/R/H outcomes per acceptance (#136)
- [x] Console UI: sidebar, KPI header, tabs, SVG charts, scenario category cards (#135)
- [x] Web UI layout + deslop pass (#131)
- [x] UI guide: every page, panel and column explained (#130)
- [x] Scenario G: flap 0.7%↔14% with growing self-heal backoff, contention evidence, escalates (#126)
- [x] Scenario buttons show title + description, en/bn (#128)
- [x] Demo fallback mirrors statement scenario A (#125)
- [x] Web actions work on plain HTTP (idempotency key fallback), CORS allows PUT /slo (#123)
- [x] Cloud-style architecture + request-flow diagrams with tech icons (#121)
- [x] Android APK built on merge to main + GitHub Release (#79)
- [x] Scenario R runnable: faulty model outputs rejected, step budget stops loop (#99)

- [x] Live SLO change (PUT /slo + hot reload), errata 9/10, single NEEDS_REVIEW question (#84)
- [x] NEEDS_REVIEW question handles changes without field/values (#114)
- [x] Remediation dispatched via transactional outbox + worker, exactly-once (#83)
- [x] R11 Git revert-PR Saga + gitpr remediation adapter (#62)
- [x] Per-service SLIs at the edge + R6 monitored-service-down demo (#85)
- [x] Alerts fire/clear (PageBurnRate, ActionQueueStalled, ControllerReverted), collector prometheus receiver, LLM spans, platform SLO (#86)
- [x] §19 patterns explicit + tested (#81)
- [x] EN/বাংলা toggle in web and mobile (#100)
- [x] Rules of evidence doc + errata map + README requirement map refresh (#88)
- [x] Live telemetry adapters in the pipeline, per-port swap + fallback (#63)
- [x] Chaos test: worker/collector/LLM killed mid-incident, no lost or duplicated action (#61)
- [x] Mobile: saved localhost URLs reset to production API, prod preset in Settings (#96)
- [x] next_id no-truncate + versioned migrations on deploy (#75)
- [x] Bounded agent loop, typed tools, trajectory, budgets, autonomy (#51)
- [x] Ladder tiers, budget remaining, blast radius detail, reopen/recurrence (#50)
- [x] Web UI shows budget, ladder, candidates, trajectory, autonomy, PIR, calibration, scenarios A-R (#64)
- [x] Measured verification + scenario M hold (#49)
- [x] README team + all diagrams + diagram explainer (#54)
- [x] R14 correction reuse, calibration, post-incident review (#52)
- [x] Light theme for web + mobile (#46); prod host for ops links + mobile default (#55)
- [x] Offline mock-AI replay + fallback chain llm → replay → rules (#47)
- [x] Mobile operator app, Expo/React Native (#35)
- [x] Ops links panel on home page (#36)
- [x] R7 live Prometheus/Loki/Tempo adapters + degraded mode; R13 self-telemetry, alerts (CollectorDown verified fire+clear) (#31)
- [x] R10 all four change sources, candidate ranking + discriminator (I, J, K, L), authorship roles (#32)
- [x] Bootstrap scaffold, CI/CD, agent rules (#1)
- [x] Organizer fixtures, tools, reference stack, Makefile; Rust removed (#5)
- [x] Go hexagonal domain: SLI, burn ladder, blast/severity, recovery ladder, safety chain, lifecycle (#6)
- [x] Postgres schema, nginx LB for 2 API instances, observability profile + alerts (#7)
- [x] Operator UI (#8)
- [x] API, Postgres store, outbox worker, simulator (#9)
- [x] Attribution + reasoning: Gemini key pool → rules, fault adapter, 8 guardrails, injection flagging (#14)
- [x] README, 5 ADRs, C4, demo script (#21)
- [x] A-H acceptance through API, plus regenerated seed 11 (#22)
- [x] R8 72h SLO evaluation, SLO export, scenarios I-Q via API (#24)
- [x] LLM cannot override deterministic attribution (#26)
- [x] R&D pack `rnd/`: understanding, numbers, scenarios, 13 diagrams, judge Q&A (#29)
- [x] v1 demo verified live: scenario A end-to-end, api-1 killed mid-incident, replay applied once, data survives restart
- [x] Observation dedup (§8), scenario O one-incident, P history-rewrite → evidence insufficient, R10 variants tested (#87)
- [x] R&D + docs refresh after Part II completion (#82, #88)
