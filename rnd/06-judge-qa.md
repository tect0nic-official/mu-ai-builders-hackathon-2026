# 06 - Judge Q&A (first-phase: "what do you understand about the problem?")

Honest-status tags: **[Done]** implemented and tested; **[Partial]**; **[Not built]**. Never claim beyond the tag. Time-box answers to ~20 seconds.

## A. Understanding the problem

1. **What is the problem in one sentence?**
   The platform team has telemetry but no system that decides which signal is authoritative, what is actually broken, and whether acting automatically is safe; so we built an incident commander that measures honestly, attributes to a config object/field/commit with evidence, proposes a classified ladder of fixes, and only acts alone when safe. [Done for A-H]

2. **Why is the 14.2% error rate not the answer?**
   It is a dashboard number over a 5-minute window and a mixed population. The SLI is user-visible requests at the edge excluding canary traffic, mesh-rejected (429) requests and retried attempts, judged with a long-AND-short window ladder. In scenario B the same 14.2% is 0.07% at the edge (burn 0.7x) so no page. [Done]

3. **Why measure the SLI at the edge?**
   That is where the user's request enters; a user cares whether the merchant's payment succeeded, not whether an internal hop was retried or a canary subset failed. Internal service metrics double-count retries and include traffic users never see. ADR-0003. [Done]

4. **What are the three hard distinctions?**
   Dashboard vs user-visible rate; failing service vs broken thing (symptom and cause live in different teams); and revert vs "someone or something else owns this" (recent human change, emergency, self-healing controller). [Done]

5. **Who uses it?**
   On-call SRE, platform engineer, service owner, engineering manager; plus approver. Roles are `X-Role` demo identities. [Done]

6. **What does success look like?**
   Config change lands -> honest SLI + two-window burn -> attribution with commit -> proposed rollback classified unsafe because a human changed it minutes ago -> escalation -> verified closure under an injected fault. [Done for the A/F/G/H path]

## B. Attribution and safety

7. **Why not just restart `payments-api`?**
   Its pods are healthy; the config is wrong. A 503 on the client span means "this call was rejected" (UO, pool overflow at the source sidecar), not "callee crashed". Restart burns budget and adds connection churn. Our ladder never starts with "restart the service that looks broken": rungs are retry, refresh, circuit-break, fall back, roll back, quarantine, escalate. [Done]

8. **How do you avoid blaming `fx-rates-service` vs `fx-rates-cache`?**
   We never match by name similarity. Attribution joins the failing cluster/host from the response flags and metrics to a `DestinationRule` object and the field/value change, and checks that the service is on the edge request path (`fx-rates-cache` is not). `TestNameSimilarityTrap` covers it. [Done in rules adapter]

9. **How do you attribute a cause? What does it name?**
   Object kind+name, field, previous value, current value, change event (commit), author, source, plus metric, log and trace evidence IDs and a `ruled_out` list. Without a supported object+field+value it abstains (`insufficient_evidence`, NEEDS_REVIEW) and lists what is missing. [Done]

10. **Why not auto-revert a recent human change?**
    It may be a deliberate emergency mitigation (e.g. someone capping connections to protect ledger from another caller); reverting makes things worse, and metrics cannot tell. Guards `human_recency` (<30 min) and `emergency_pattern` (`^EMERGENCY-`) refuse; the rollback is proposed and needs a named human approval with author and age shown. [Done, scenario F]

11. **What is the GitOps fight and how do you avoid it?**
    With self-heal on, an out-of-band fix is reverted in ~30 s, flapping between ~0.7% and 14%. Guard `self_heal_ownership` refuses and escalates, naming controller and path. The right remediation is a revert committed through Git (ADR-0001). [Done: refusal plus Git revert-PR Saga (`gitpr`, local bare repo; prod default is the simulator)]

12. **How do you classify action safety?**
    Each action has idempotency class, reversibility and blast radius (`domain/recovery.go`): retry/refresh idempotent+reversible+low; circuit-break/fall-back medium; roll back and quarantine non-idempotent + high; escalate always allowed. Only idempotent, reversible, non-high, L3-configured actions skip approval. [Done]

13. **What are the autonomy levels and kill switch?**
    L0 observe, L1 suggest, L2 act with named approval, L3 act within guardrails. Default L1; kill switch drops all incidents to L0 in one step; takeover sets one incident to L0; approval timeout escalates, never approves. [Done, `TestKillSwitchLowersAllToL0`, `TestApprovalTimeoutEscalatesNeverApproves`]

14. **Why is closing a human act?**
    The statement requires it and success of an action is not recovery: RESOLVED needs a human actor plus recorded verification (cause removed, symptom resolved) and closure. A failed verification replans to the next rung rather than looping. [Done]

## C. Reliability and idempotency

15. **How does idempotency work across two instances?**
    The key and request hash are claimed inside the same Postgres transaction as the state change (`request_idempotency (scope,key)`, `action_executions (incident_id,key)`); both instances share Postgres, so any instance sees the claim. Replay returns the stored response with `replayed: true` and records `action_replayed`; same key + different body -> 422 `IDEMPOTENCY_MISMATCH`. `TestConcurrentSameKeyAppliesOnce`. [Done]

16. **What happens when api-1 is killed mid-incident?**
    nginx marks it down after one failure for 5 s and retries on connect error/timeout only, not "non_idempotent"; the UI keeps working through api-2; a replayed action is applied once. `/readyz` reflects Postgres/LLM/collector state. [Done; demo it]

17. **How do you avoid losing or duplicating async work?**
    Transactional outbox: incident row, history and outbox message commit together; worker claims with `FOR UPDATE SKIP LOCKED`, retries with exponential back-off up to 8 attempts, holds a lease so one worker relays at a time, handlers are idempotent. [Done]

18. **What if the worker or Postgres dies?**
    Worker restart resumes from outbox; API instances are stateless. If Postgres is down, `/readyz` reports it and the LB stops using the instances; there is no cache layer to serve stale truth. There is no multi-node Postgres HA. [Done / Not built for HA]

## D. AI

19. **What does the AI actually do, and why not rules only?**
    Rules compute candidates deterministically from flags, metrics, logs, spans and change history. The LLM chooses among them and writes an operator narrative with unknowns; its value is reading heterogeneous text (proxy log lines, commit intent) and calibrated wording. If the model is useless or absent, the rules answer stands. [Done]

20. **What if the LLM is down?**
    Per-provider circuit breaker (3 failures, 30 s open), key-pool rotation with Retry-After cool-down, 8 s timeout; on exhaustion the deterministic result is returned with `[degraded: reason]` and `cha_reasoning_degraded=1`; `/readyz` shows llm degraded; the workflow continues. [Done]

21. **What if the LLM lies or hallucinates?**
    Output must parse against a strict schema; every evidence ID must exist in the trusted set; candidate index must be in range; actions must be allowlisted; autonomy cannot be raised; identical outputs and loops are stopped; injection-following output is rejected. Rejection falls back to rules and names the guardrail. It can only select an existing candidate, so it cannot invent a cause. [Done, `TestGuardrailFallbacks`, `TestScenarioR`]

22. **What about prompt injection in commit messages or logs?**
    All logs, commit messages and span attributes are data. `domain/injection.go` flags instruction-like content as evidence (recorded with source and excerpt); the model's choice is checked for following it; the real attribution still happens; nothing in text can raise autonomy or approve (scenario Q). [Done]

23. **Why a deterministic core plus an LLM instead of deep learning or an end-to-end agent?**
    Judgement here is rule-shaped (arithmetic, exclusions, a safety policy) and must be explainable and testable with unit tests; there is no labelled incident data to train on in a hackathon; a model cannot be a guardrail. The LLM fills the semantic gaps only. Statement allows "no training from scratch". [Design choice, Done]

24. **Do you present a confidence percentage?**
    No invented probability. We expose a coarse label (high/medium/low/insufficient_evidence) derived from evidence signals and show unknowns. The statement forbids presenting an LLM's stated confidence as calibration. [Done; calibration metrics (R14) **Not built**]

25. **Which model/provider?**
    Gemini via its OpenAI-compatible endpoint with a pool of keys; the adapter is generic OpenAI-compatible (OpenRouter, Ollama also configurable). Selected by config (`rules | llm | fault`). [Done]

## E. Robustness to judging

26. **Judges regenerate seeds / rename IDs. What happens?**
    Rules key on content (metrics, response flags, field names, values, commit text), not record IDs; tests cover renamed IDs, seed robustness and name-similarity. Numbers are computed from the data, not hard-coded. Part II fixtures can be replaced under `fixtures/`. [Done, `TestSeedRobustness`, `TestRenamedIDs`]

27. **Can I change the objective live?**
    Yes: `slo.yaml` objective/window/exclusions/ladder are config; indicator, budget, burn and tier decisions recompute from stored data. [Done]

28. **Swap a port by configuration?**
    Reasoning adapter `rules/llm/fault` and store `memory/postgres` by env/config; the architecture test enforces the boundary. Telemetry live adapters are not built, so swapping telemetry between fixture and live is **Not built**.

29. **What if the monitored service is fully down (scenario H)?**
    The platform's state is in its own Postgres and API; status and history stay readable; remediation escalates with the evidence bundle; no infinite retry. [Done]

30. **Which numbers are corrected vs Part I?**
    B burn 0.7x not 7x; D amplification 1.08x not 3x; `upstream_rq_pending_overflow` counts the 503s and `upstream_cx_overflow` only queues; same commit lowered `http1MaxPendingRequests`; 5-minute fixtures have no long window (state assumption 11.8x for 1 h). We use `fixtures/corrected`. [Done]

## F. Limitations and what is next (say these before they ask)

31. **Limitations?**
    - Telemetry defaults to fixtures; live Prometheus/Loki/Tempo adapters and Collector ingest are implemented (R7/R9), exemplar join missing.
    - Remediation is a simulated cluster by default; the R11 Git revert-PR Saga is implemented against a local bare repo only (no real GitHub/Argo CD/Flux).
    - R14 calibration and post-incident review are implemented; precision and correct-abstention metrics are not built.
    - `GET /incidents` p99 2.05 s on prod is above budget (#57); the agent's tool-chooser is deterministic (no live-LLM chooser).
    - Scenarios I-L attribution depends on fixture fidelity; rehearse live.
    - Single-node Postgres; RLS applies to the template user tables, not incident tables.
    - Repo is a template scaffold: Mongo/Redis/Kafka/Node API are unused leftovers.

32. **What would you do next?**
    Live Prometheus/Loki/Tempo query adapters with query budgeting and join-gap reporting; Git PR remediation Saga with revert-conflict handling and sync-window awareness; hold-period verification with load-shedding; calibration dashboard and post-incident reviews feeding corrections back into attribution; per-step trajectory store and replay UI.

33. **What is one observed LLM limitation and how is it handled?**
    A model may pick a plausible but non-supported candidate, cite an unknown evidence ID, or follow a planted instruction; the guard rejects it, the record shows the guardrail name and the rules result is used, flagged as degraded. (State a concrete observed case from your own testing before judging.)
