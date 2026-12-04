# 3-minute demo

Setup before: stack up (README quickstart), role = operator, DB reset, `REASONING_ADAPTER=llm`.

| Time | Who clicks | Say |
|---|---|---|
| 0:00 | Operator: **Run scenario A** | "Payments alert. Dashboard says 14.2% errors." |
| 0:20 | Open indicator | "Honest edge SLI is lower: canary, mesh rate-limit and retries are excluded, and each rule shows how many requests it removed. Burn ladder from config." |
| 0:40 | Attribution panel | "Cause is a specific config change, with evidence ids, author and time, plus alternatives we ruled out. The LLM wrote the narrative; the core checked every evidence id." |
| 1:00 | Create plan, then **Execute** | "Refused: human changed this 30 min ago (`human_recency`). Names the guard. The agent cannot approve." |
| 1:15 | Switch role to approver, **Approve** | "A human approves, never the agent." |
| 1:25 | Terminal: `make kill-api1` | "Killing instance 1 mid-incident." UI keeps working via LB. |
| 1:40 | Execute again (same key) | "`replayed: true`, applied once: idempotency and outbox are in shared Postgres." |
| 2:00 | Try **Close** | "409 VERIFICATION_MISSING. We refuse closing without verification." |
| 2:10 | Verify (cause removed, symptom resolved), then **Close** | "Cause removed vs symptom resolved are separate." |
| 2:25 | Admin: **Kill switch** | "Every incident drops to L0 in one step." |
| 2:35 | Run **B** | "0.7x burn: below paging, no escalation." |
| 2:45 | Run **F**, **G** | "Policy refusals: emergency change / self-heal owner." |
| 2:55 | Run **Q** | "Injection text in a commit is flagged and treated as data." |

## Q&A cheat sheet (2 min)

- **What does the AI do?** Narrative, failure mode, commit intent. All math and safety is deterministic code.
- **Can the model approve or raise autonomy?** No; `autonomy_escalation_attempt` guardrail plus approval guard outside the model.
- **LLM down or malformed?** Breaker, key pool, then rules adapter; fault adapter shows it.
- **Change the objective?** Edit `slo.yaml`; recomputed from stored data, no code change.
- **How do you avoid fighting GitOps?** `self_heal_ownership` + `sync_window` refuse and escalate (ADR 0001).
- **Two instances?** nginx, shared Postgres; idempotency + outbox in one transaction (ADR 0005).
- **What is not built?** Live Prometheus/Loki/Tempo query adapters, Git PR adapter, calibration (README limitations).
- **Evidence labels?** README requirement map: implemented / simulated / measured / proposed.
