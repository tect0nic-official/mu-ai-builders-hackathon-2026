# 08 - Diagrams explained

For each diagram: what it shows, how to read it, a 30-second script, likely judge questions, and the code that implements it. Numbers follow the corrected fixtures ([03-numbers-cheatsheet.md](03-numbers-cheatsheet.md)). Status honesty: Git PR remediation (R11) and calibration (R14) are not built; the cluster is simulated. Linked from the main [README](../README.md#diagrams).

## a. Use case

![Use case](png/a-usecase.png)

**(a) What it shows.** Who can do what: viewer, operator, approver, admin and the AI agent.

**(b) How to read it.** Start at the actors on the left, follow each to its use cases, then find what the agent is not linked to (approve, close, raise autonomy).

**(c) 30-second script.** "Four human roles and one agent. Viewers only read. Operators run and plan. Approvers approve. Admin flips the kill switch. The agent can propose but never approve or close an incident."

**(d) Judge questions.**
- Q: Can the AI approve its own fix? A: No. Approval and closure are human-only; the agent cannot raise its own autonomy.
- Q: Is the role switcher real auth? A: No, it is demo identity (X-Role, X-Actor). We say this in Known limitations.

**(e) Implemented in.** `services/core/internal/auth/auth.go, services/core/internal/httpapi (role checks)`

## b. ER (Postgres)

![ER (Postgres)](png/b-er.png)

**(a) What it shows.** The Postgres tables: incidents, plans, history_events, action_executions, outbox, idempotency_keys, leases, control, users.

**(b) How to read it.** Start at incidents, then plans and history_events hanging off it, then outbox and idempotency_keys on the side.

**(c) 30-second script.** "All state lives in one shared Postgres, so both API instances and the worker see the same incidents and history. Idempotency keys and the outbox are stored there too."

**(d) Judge questions.**
- Q: Why Postgres, not in-memory? A: Two API instances need shared state; data must survive restart.
- Q: How do you avoid double execution? A: The idempotency key is stored with the response; a replay returns the stored result.

**(e) Implemented in.** `services/core/internal/adapters/postgres/postgres.go and the SQL migrations`

## c. Sequence: Scenario A

![Sequence: Scenario A](png/c-seq-scenario-a.png)

**(a) What it shows.** Scenario A end to end: detect, attribute, plan, approve, execute, verify.

**(b) How to read it.** Read top to bottom: telemetry arrives, SLI is computed, rules pick the candidate, human approves, executor acts, verifier checks.

**(c) 30-second script.** "In scenario A the pool collapsed. The user-visible error rate is 14.2 percent, which is a burn of 142 times, far above the 14.4 times page threshold. We attribute it to commit a41f9c2, which lowered maxConnections from 200 to 20, cite the evidence and list what we ruled out. A human approves the rollback and we verify recovery."

**(d) Judge questions.**
- Q: Why 142x? A: 14.2 percent divided by the 0.1 percent allowed error rate.
- Q: How do you know the commit is the cause? A: Config diff matches the field, timing and Envoy overflow flag; alternatives are listed as ruled out with evidence ids.

**(e) Implemented in.** `services/core/internal/app/pipeline.go, app/lifecycle.go, domain/sli.go, domain/ladder.go, domain/attribution.go`

## d. Sequence: replay and failover

![Sequence: replay and failover](png/d-seq-replay-failover.png)

**(a) What it shows.** Kill api-1 mid-incident; nginx fails over to api-2 and a replayed request is applied once.

**(b) How to read it.** Start with the client request, see api-1 die, then follow nginx to api-2 and the idempotency check in Postgres.

**(c) 30-second script.** "nginx passively health-checks two API instances. If api-1 dies, api-2 serves the same incident from shared Postgres. A retried request with the same Idempotency-Key returns the stored result instead of acting again."

**(d) Judge questions.**
- Q: What if the client retries after a timeout? A: Same key returns the stored response; the action runs once.
- Q: Same key, different body? A: It is rejected with 422.

**(e) Implemented in.** `infra/nginx, services/core/internal/idempotency, services/core/internal/adapters/postgres`

## e. Sequence: LLM

![Sequence: LLM](png/e-seq-llm.png)

**(a) What it shows.** How an LLM call is made, validated and replaced by rules on failure.

**(b) How to read it.** Start at the core request, then the LLM adapter, then the guard checks, then the fallback to rules.

**(c) 30-second script.** "The LLM writes narrative and classification as typed JSON. The guard checks schema and evidence ids. If it is down, slow or malformed, we fall back to the deterministic rules without blocking the incident."

**(d) Judge questions.**
- Q: What if the LLM lies? A: Output must cite evidence ids the core supplied; unknown ids are rejected (unknown_evidence_id).
- Q: What if Gemini is down? A: The key pool cools down failing keys, then the chain falls back to rules.

**(e) Implemented in.** `services/core/internal/adapters/reasoning (chain.go, llm, guard, rules, fault, replay)`

## f. State lifecycle

![State lifecycle](png/f-state-lifecycle.png)

**(a) What it shows.** Incident states and allowed transitions.

**(b) How to read it.** Start at DETECTED, follow ATTRIBUTING, ATTRIBUTED, PLANNING, AWAITING_APPROVAL, EXECUTING, VERIFYING, RESOLVED; note NEEDS_REVIEW and ESCALATED exits.

**(c) 30-second script.** "An incident moves through fixed states and illegal jumps are refused in code. Uncertain cases go to NEEDS_REVIEW and refused or failed actions go to ESCALATED. Only a human closes to RESOLVED."

**(d) Judge questions.**
- Q: Can it skip approval? A: No; CanTransition rejects it and approval timeout escalates, never auto-approves.
- Q: What if verification fails? A: The incident escalates with an evidence bundle; no retry loop.

**(e) Implemented in.** `services/core/internal/domain/lifecycle.go, domain/types.go`

## g. Safety chain

![Safety chain](png/g-safety-chain.png)

**(a) What it shows.** The ordered guards every action must pass.

**(b) How to read it.** Start at the first guard (human recency), then each next guard; the first refusal stops the chain and is named.

**(c) 30-second script.** "Guards include human recency, emergency pattern, self-heal ownership, sync window, idempotency, kill switch, blast radius, autonomy level and approval. If a human changed the thing in the last 30 minutes we refuse and escalate. In scenario F the change was 22 minutes old, so rollback is proposed, not executed."

**(d) Judge questions.**
- Q: Why 30 minutes? A: It is human_change_hold_minutes in slo.yaml; a config value, not a constant.
- Q: Can the model override a guard? A: No; the chain is plain code and runs after the model.

**(e) Implemented in.** `services/core/internal/domain/safety.go`

## h. 8-stage pipeline

![8-stage pipeline](png/h-pipeline.png)

**(a) What it shows.** Collect, Observe, Correlate, Attribute, Decide, Remediate, Verify, Learn with the R-numbers for each.

**(b) How to read it.** Read left to right; the dotted arrows show where the chain can stop with a recorded reason.

**(c) 30-second script.** "Every incident passes eight stages. At any stage we can stop with NEEDS_REVIEW or ESCALATED and a reason. The platform also emits its own telemetry (R13). Learn (R14) is not built; we say so."

**(d) Judge questions.**
- Q: Which stages are not done? A: Learn/R14 calibration and R11 Git PR remediation are proposed only.
- Q: Where is the AI? A: Only in attribution narrative and classification; maths and safety are code.

**(e) Implemented in.** `services/core/internal/app/pipeline.go`

## i1. C4 context

![C4 context](png/i1-c4-context.png)

**(a) What it shows.** The system as one box with its users and external systems.

**(b) How to read it.** Start at the operator, then our system, then Gemini and the telemetry and change sources.

**(c) 30-second script.** "Operators use our platform. It reads telemetry and change events, optionally calls Gemini, and acts on a simulated cluster."

**(d) Judge questions.**
- Q: What is external? A: Gemini API, telemetry backends, the cluster.
- Q: Is the cluster real? A: Simulated; we state that honestly.

**(e) Implemented in.** `docs/ARCHITECTURE.md`

## i2. C4 container

![C4 container](png/i2-c4-container.png)

**(a) What it shows.** The deployable pieces: web, nginx, two APIs, worker, Postgres, observability.

**(b) How to read it.** Start at web, then nginx, then api-1 and api-2, then Postgres and the OTel collector.

**(c) 30-second script.** "The web UI talks to nginx, which balances two Go API instances. The worker handles the outbox. All share Postgres and send OTLP to the collector."

**(d) Judge questions.**
- Q: Why two API instances? A: Requirement R17: survive one dying.
- Q: What does the worker do? A: Outbox processing and background work.

**(e) Implemented in.** `services/core/cmd, apps/web, infra/nginx, infra/observability`

## j. Deployment

![Deployment](png/j-deployment.png)

**(a) What it shows.** Merge to production: GitHub Actions, GHCR images, deploy job, k3s namespace mu.

**(b) How to read it.** Start at the merge, then CI, then GHCR image push, then the deploy job and the rollout check, then the VPS.

**(c) 30-second script.** "A merge runs CI and builds images tagged with the commit SHA. The deploy job applies manifests to k3s: edge nginx, api times two, worker, web and a Postgres StatefulSet. If rollout is not healthy in 180 seconds it undoes."

**(d) Judge questions.**
- Q: What if a deploy is bad? A: rollout undo runs and the job fails.
- Q: Do you build images on laptops? A: No, only GitHub Actions builds them.

**(e) Implemented in.** `infra/k8s/base, infra/k8s/overlays/vps, .github/workflows/images.yml, deploy.yml, docs/DEPLOY.md`

## k. SLI data flow

![SLI data flow](png/k-sli-dataflow.png)

**(a) What it shows.** From raw requests to an honest user-visible SLI and burn.

**(b) How to read it.** Start with raw counts, then exclusions removed, then the user-visible rate, then burn.

**(c) 30-second script.** "We start from raw errors then remove excluded traffic with reasons: canary, mesh rate-limit, retried attempts. Scenario B: canary 4,242 failures excluded leaves 0.07 percent, burn 0.7 times, no page. Scenario D: retries amplify load only 1.08 times and budget is charged on 4 percent."

**(d) Judge questions.**
- Q: Why exclude canary? A: It is not the stable user path, but we still report it separately.
- Q: What is burn? A: User-visible error rate divided by 0.001.

**(e) Implemented in.** `services/core/internal/domain/sli.go, domain/slo_counters.go, config/slo.yaml`

## l. Hexagonal

![Hexagonal](png/l-hexagonal.png)

**(a) What it shows.** The domain core in the centre, ports and adapters around it.

**(b) How to read it.** Start at the core, then the ports it owns, then the adapters you can swap.

**(c) 30-second script.** "The core imports only the standard library. Fixtures, live telemetry, LLM, rules, Postgres and the simulator are adapters chosen by config. An architecture test fails the build if the core imports an adapter."

**(d) Judge questions.**
- Q: How do you prove the core is pure? A: archtest fails the build otherwise.
- Q: Can you swap the LLM? A: Yes, by REASONING_ADAPTER config.

**(e) Implemented in.** `services/core/internal/domain, internal/ports, internal/adapters, internal/archtest/arch_test.go`

## Bangla quick summary

| Diagram | সারসংক্ষেপ |
|---|---|
| a Use case | কে কী করতে পারে; এজেন্ট কখনো অনুমোদন বা বন্ধ করে না। |
| b ER (Postgres) | একটি শেয়ার্ড Postgres-এ সব ইনসিডেন্ট, প্ল্যান ও ইতিহাস থাকে। |
| c Sequence: Scenario A | দৃশ্যপট A: ১৪.২% ত্রুটি, বার্ন ১৪২x, কমিট a41f9c2 দায়ী, মানুষ অনুমোদন দেয়। |
| d Sequence: replay and failover | api-1 বন্ধ হলে api-2 চালায়; পুনরায় পাঠানো অনুরোধ একবারই কার্যকর হয়। |
| e Sequence: LLM | LLM ব্যর্থ বা ভুল করলে নিয়মভিত্তিক (rules) বিকল্পে যায়। |
| f State lifecycle | ইনসিডেন্টের নির্দিষ্ট অবস্থা; শুধু মানুষ RESOLVED করে। |
| g Safety chain | প্রতিটি কাজ ক্রমানুসারে গার্ড পার হয়; ৩০ মিনিটের মানব-পরিবর্তন গার্ড আছে। |
| h 8-stage pipeline | ৮ ধাপ: সংগ্রহ থেকে শেখা পর্যন্ত; যেকোনো ধাপে কারণসহ থামা যায়। |
| i1 C4 context | সিস্টেম, ব্যবহারকারী ও বাইরের সিস্টেমের বড় ছবি। |
| i2 C4 container | ওয়েব, nginx, দুই API, ওয়ার্কার, Postgres ও অবজার্ভেবিলিটি। |
| j Deployment | মার্জ, CI, GHCR ইমেজ, k3s ডিপ্লয়, ব্যর্থ হলে স্বয়ংক্রিয় undo। |
| k SLI data flow | কাঁচা অনুরোধ থেকে ব্যতিক্রম বাদ দিয়ে প্রকৃত ব্যবহারকারী-SLI ও বার্ন। |
| l Hexagonal | কোর শুধু stdlib; অ্যাডাপ্টার কনফিগে বদলানো যায়। |
