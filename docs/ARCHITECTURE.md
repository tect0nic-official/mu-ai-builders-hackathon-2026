# Architecture

Hexagonal: the domain core (`services/core/internal/domain`) is stdlib only and owns the ports (`internal/ports`). Adapters sit outside; `internal/archtest` fails the build if the core imports an adapter. See [ADRs](adr/).

## C4 context

```mermaid
flowchart LR
  Op[Operator / Approver / Admin] -->|browser| CB[CHA-BAGAN OPS AI]
  CB -->|OpenAI-compatible API| G[Gemini]
  CB -->|OTLP self-telemetry| OT[Observability stack]
  F[Organizer fixtures + OTLP replay] --> CB
  CB -.->|simulated remediation| CL[Simulated cluster]
```

## C4 container

```mermaid
flowchart TB
  B[Browser] --> W[Next.js UI :3000]
  W --> LB[nginx LB :8080]
  LB --> A1[API api-1 :8001]
  LB --> A2[API api-2 :8002]
  A1 & A2 --> PG[(Postgres: incidents, history, idempotency, outbox)]
  WK[Worker :8003] --> PG
  A1 & A2 -->|reasoning| LLM[Gemini key pool, rules fallback]
  A1 & A2 & WK -->|OTLP| OC[OTel Collector]
  OC --> P[(Prometheus)] & L[(Loki)] & T[(Tempo)]
  P & L & T --> GF[Grafana :3001]
```

## Ports and adapters (`services/core/internal`)

| Port (`ports/ports.go`) | Adapter(s) |
|---|---|
| MetricsQuery, LogQuery, TraceQuery, ChangeEvents | `adapters/fixture` |
| Reasoning | `adapters/reasoning/llm`, `.../rules`, `.../fault` (+ `guard`, `policy.go`) |
| Remediation | `adapters/remediation/sim` |
| Store / Tx (audit, outbox, idempotency) | `adapters/postgres`, `adapters/memstore` |
| Notification, Clock | wired in `bootstrap` |
| IncidentCommand (driving) | `httpapi` (REST) used by `apps/web` |

Other: `app` (pipeline, lifecycle, service), `worker` (outbox/analysis), `telemetry` (spans), `config`, `auth`, `idempotency`.

## Eight-stage pipeline (pipes and filters)

```mermaid
flowchart LR
  C[Collect] --> O[Observe] --> K[Correlate] --> A[Attribute] --> D[Decide] --> R[Remediate] --> V[Verify] --> L[Learn]
```
Each stage emits a span and can end the chain with a recorded reason. Implemented: collect through verify (`app/pipeline.go`, `app/lifecycle.go`, `app/verify.go`) and Learn (`domain/learn.go`, `app/learn.go`: calibration, corrections, review). Pattern-to-code-to-test table: [ARCHITECTURE-PATTERNS.md](ARCHITECTURE-PATTERNS.md).

## Safety chain (chain of responsibility, `domain/safety.go`)

human_recency, emergency_pattern, self_heal_ownership, sync_window, idempotency, kill_switch, blast_radius, autonomy_level, approval. First refusal stops the chain and names the guard; idempotency hit returns the original outcome.

![Safety chain and saga](figures/fig10.png)
![Hexagonal architecture](figures/fig9.png)

## Lifecycle (`domain/lifecycle.go`)

```mermaid
stateDiagram-v2
  [*] --> DETECTED
  DETECTED --> ATTRIBUTING
  ATTRIBUTING --> ATTRIBUTED
  ATTRIBUTING --> NEEDS_REVIEW
  NEEDS_REVIEW --> ATTRIBUTING
  ATTRIBUTED --> PLANNING
  PLANNING --> AWAITING_APPROVAL
  PLANNING --> EXECUTING
  PLANNING --> ESCALATED
  AWAITING_APPROVAL --> EXECUTING
  AWAITING_APPROVAL --> NEEDS_REVIEW
  EXECUTING --> VERIFYING
  EXECUTING --> ESCALATED
  VERIFYING --> RESOLVED: verified + human closure
  VERIFYING --> PLANNING: not recovered
  VERIFYING --> ESCALATED
  ESCALATED --> PLANNING: human resumes
  RESOLVED --> ATTRIBUTING: reopened
```
Closure without verification returns 409 `VERIFICATION_MISSING`.

## R17 deployment

```mermaid
flowchart LR
  U[Judge] --> LB[nginx :8080]
  LB --> A1[api-1 :8001]
  LB --> A2[api-2 :8002]
  A1 & A2 & WK[worker] --> PG[(Postgres)]
```
Kill api-1 mid-incident (`make kill-api1`): the LB routes to api-2; a replayed action returns `replayed: true` and applies once because idempotency and outbox live in the shared store.

![Hexagonal and deployment figure](figures/fig8.png)
