# ADR 0004: Hybrid reasoning (LLM + rules + fault adapters)

Status: Accepted

## Context
LLMs are good at narrative and reading commit intent but are unavailable, rate-limited, or wrong at times. Judges need the system to keep working and to see failure handling.

## Decision
One `Reasoning` port, three adapters chosen by `REASONING_ADAPTER`: LLM (OpenAI-compatible Gemini, API-key pool with cooldown, circuit breaker, timeout), deterministic rules (also the automatic fallback), and a fault adapter replaying `fixtures/agentic/llm-faults.json` to demo malformed output and injection. The deterministic core owns all math; the LLM only adds narrative, failure-mode and commit-intent.

## Consequences
Outage or rate limit degrades to rules without blocking other adapters; behavior is testable offline. Cost: three adapters to keep consistent through shared contract tests.
