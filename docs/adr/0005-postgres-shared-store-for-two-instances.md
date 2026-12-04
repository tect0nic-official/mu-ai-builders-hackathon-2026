# ADR 0005: Postgres as shared store for two instances (idempotency + outbox + history)

Status: Accepted

## Context
R17 requires two API instances behind a load balancer, with one killable mid-incident and no action lost or duplicated. State cannot live in process memory.

## Decision
Both API instances and the worker use one Postgres. Incident state, append-only history events, idempotency keys and the transactional outbox are written in the same transaction. nginx routes to api-1/api-2; a replayed action returns the original outcome (`replayed: true`) and is applied once. `STORE=memory` exists only for single-process dev. (Supersedes the earlier SQLite/WAL proposal: Postgres gives real concurrent writers.)

## Consequences
Failover verified by killing api-1 (`make kill-api1`). Cost: requires Docker/Postgres for the full demo; Postgres is a single point of failure in this deployment.
