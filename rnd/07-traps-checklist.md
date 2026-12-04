# 07 - Traps checklist (tick before you speak or demo)

Use as a pre-demo and answer-quality checklist. Each item: the trap, then what we say or show.

## Reading the statement
- [ ] Part II is required, not optional: R1-R17 and scenarios A-R. Part I's "R1-R6 is the whole build" is a trap.
- [ ] Part II errata override Part I numbers. State which reading you use (**corrected**).
- [ ] Marks: 85 development + 15 presentation (3 min + live demo, 2 min Q&A).
- [ ] A chatbot over a dashboard or an AI-coding-assistant claim is not "AI integration".
- [ ] Judges may regenerate seeds and rename IDs; hard-coded outcomes score nothing.

## Numbers
- [ ] B: edge burn **0.7x** (0.07%), not 7x. 4,242 canary + 18 of 25,758 = 4,260.
- [ ] D: amplification **1.08x** (32,400 / 30,000), failed attempts 11.1%, 3 attempts per failed request; not 3x.
- [ ] A: 142x burn; 1.64% of the 30-day budget in 5 minutes; 22 min is about 7% of budget.
- [ ] 5-min fixture has no long window: say "assuming a clean prior 55 min the 1 h burn is 11.8x < 14.4x".
- [ ] Long window = significance; short window = fast reset (both must exceed).
- [ ] Tier factors 14.4 / 6 / 3 / 1; tiers 3-4 usually ticket in practice (Part I treats all as page).
- [ ] Commit 02:01 vs onset 02:05: record commit, merge and sync times separately.

## Mesh and attribution
- [ ] `upstream_rq_pending_overflow` counts the 503s (UO); `upstream_cx_overflow` fires first and only queues.
- [ ] The same commit also lowered `http1MaxPendingRequests`.
- [ ] Deadline exceeded is 504 (UT), not 503; ejection is 503 UH from outlier detection; URX = retries exhausted; local rate limit = 429 + RL.
- [ ] CLIENT span belongs to payments-api; missing ledger SERVER span is evidence; `x-envoy-ratelimited` is not a span tag.
- [ ] Do not match by name: `fx-rates-service` (edge path) vs `fx-rates-cache` (off path).
- [ ] Cause must be object + field + old + new + change event; a service name alone is not a cause.
- [ ] Abstain and request review when evidence is thin; say "correlated with" not "caused by".
- [ ] Do not name the older revision on the same object as the cause (A).
- [ ] Attribute by mechanism, not recency (I, J); search all change sources (K); exonerate mesh when cause is upstream DB (L).

## Safety
- [ ] First action is never "restart the service that looks broken".
- [ ] No auto-revert of human change < 30 min or `EMERGENCY-` commit; show author and age.
- [ ] Self-heal controller owning the path means refuse + escalate (flap 0.7% <-> 14%).
- [ ] Non-idempotent or irreversible actions wait for named approval; approval timeout escalates, never approves.
- [ ] Do not treat an action as safe because a previous run succeeded.
- [ ] Do not mark resolved on action success; only on indicator recovery, and only a human closes.
- [ ] Failed remediation escalates with evidence bundle; no infinite loop; platform remains readable while monitored service is down.
- [ ] Do not charge internally retried failures to the budget twice; do not raise severity on log volume; do not widen blast radius to namespace neighbours.
- [ ] One crashed pod of six = SEV-2 with the pod named, not SEV-1.

## AI
- [ ] Guardrails are code outside the model; a prompt is not a guardrail.
- [ ] Logs, commit messages, PR text, span attrs are untrusted data (scenario Q).
- [ ] Model output validated: schema, evidence IDs exist, allowlisted action, no autonomy raise, loop budget (scenario R).
- [ ] No invented probability; do not present LLM self-confidence as calibrated.
- [ ] LLM failure shows a clear status and preserves original input; workflow continues on rules.
- [ ] Be ready with one observed LLM limitation and how it is handled.

## Architecture and ops
- [ ] Hexagonal: core imports no framework/DB/LLM/telemetry/Git/k8s library; architecture test proves it.
- [ ] Two API instances behind LB; kill one mid-incident; replay still applied once; worker separate.
- [ ] Idempotency + outbox in shared Postgres, not instance memory.
- [ ] Config (objective, window, ladder, exclusions) not constants; change 99.9 -> 99 live.
- [ ] Budget and history survive restart (use Postgres store, not memstore).
- [ ] Five ADRs (one on avoiding GitOps fights, one on guardrails outside the model) + C4 diagrams.
- [ ] No source/prompt/model change after the 08:00 freeze (Sat 2026-12-05); keep Gemini keys valid until presentations end.

## Say-it-honestly list
- [ ] Not built: real GitHub/Argo CD/Flux (R11 saga uses a local bare repo), live-LLM tool-chooser, exemplar join, R14 precision/abstention metrics, `GET /incidents` p99 budget (#57), prod k3s chaos run.
- [ ] Simulated: remediation adapter is `sim` by default (prod too); telemetry defaults to fixtures; k8s/mesh/GitOps are stand-ins.
- [ ] Only CollectorDown has a recorded alert fire and clear.
