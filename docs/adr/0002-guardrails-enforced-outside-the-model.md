# ADR 0002: Guardrails are enforced outside the model

Status: Accepted

## Context
An LLM can hallucinate, be prompt-injected through logs or commit messages, or try to widen its own authority. Prompts are not a security boundary.

## Decision
All safety is deterministic code. The safety chain (Chain of Responsibility) runs: human_recency, emergency_pattern, self_heal_ownership, sync_window, idempotency, kill_switch, blast_radius, autonomy_level, approval. Model output is untrusted data: parsed into typed JSON, validated against schema and the evidence ids the core supplied, with eight named guardrails (`adapters/reasoning/guard`). The model cannot approve, close, or raise autonomy; approval timeout escalates. Untrusted text is flagged by `domain/injection.go`.

## Consequences
Injection and bad output are rejected with a named guardrail and a recorded reason; new guards add a link without touching others. Cost: the model's proposals are sometimes discarded and replaced by the rules adapter.
