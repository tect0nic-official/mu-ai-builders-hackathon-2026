# ADR 0003: SLI measured at the edge with explained exclusions

Status: Accepted

## Context
A dashboard showing 14.2% error rate counts canary traffic, mesh-local rate-limit rejections and retried attempts, none of which are user-visible failures. Budget decisions on it are wrong.

## Decision
The SLI is measured at the gateway edge. Exclusions (canary, mesh rate-limit, retried attempts) are config-driven Specifications in `slo.yaml`; each reports how many requests it removed and the error rate without the rule. Objective, windows and ladder are config, so changing the objective recomputes from stored data with no code change. Single-pass O(n) aggregation.

## Consequences
Numbers are defensible and explainable line by line. Cost: correctness depends on exclusion config; only the occurrences budgeting method is implemented. Code: `domain/sli.go`, `domain/ladder.go`.
