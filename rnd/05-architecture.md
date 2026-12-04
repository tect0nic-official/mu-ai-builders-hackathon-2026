# 05 - Architecture and diagrams
Every diagram has Mermaid source in `diagrams/*.mmd`, a rendered PNG in `png/`, and the source repeated below. Package names and guard names are from the r8 code (`services/core/internal/...`).
## Architecture in one paragraph
A Go hexagonal core: `domain` (pure rules: SLI, ladder, attribution, safety chain, lifecycle, recovery, blast radius, injection detection) and `app` use cases depend only on `ports`. Driving adapters: `httpapi` (REST) and `worker` (leader-leased outbox relay + approval-timeout sweep). Driven adapters: `postgres` / `memstore`, `fixture` (telemetry + scenarios), `reasoning` (rules, LLM, fault, guard), `remediation/sim`. Two API instances behind nginx share Postgres; idempotency, outbox and the worker lease live in the shared store. The AI is a bounded advisor: deterministic rules first, LLM selects among candidates and writes the narrative, guardrails and the safety chain live in code outside the model, humans approve and close.
## Requirement implementation status (summary)
| Area | Status |
|---|---|
| R1-R6 chain, A-H | Implemented, tested end to end |
| R8 counters/ladder/export | Implemented |
| R15/R16 guardrails, autonomy, kill switch | Implemented |
| R17 two instances + LB + replay | Implemented |
| R13 platform self-observability | Partial (stage spans, metrics, 4 alert rules: PlatformApiDown, PipelineStalled, CollectorDown, LLMDegraded) |
| R7 live Collector ingest, R9 live query adapters, R11 Git-PR Saga | Proposed (ports exist, simulated/fixture adapters only) |
| R12 hold period / metastable handling, R14 calibration + PIR | Partial / Proposed |
Full per-scenario matrix: `04-scenarios-A-R.md`.

## a) Use-case diagram

Actors and what each can do. Roles map to `X-Role`: viewer, operator, approver, admin. The GitOps controller and AI agent are system actors; the judge drives scenarios, config changes and adapter swap.

![a) Use-case diagram](png/a-usecase.png)

<details><summary>Mermaid source</summary>

```mermaid
flowchart LR
  sre([On-call SRE])
  appr([Approver])
  plat([Platform engineer])
  own([Service owner])
  mgr([Engineering manager])
  agent([AI agent / reasoning adapter])
  gitops([GitOps controller])
  judge([Judge])
  subgraph SYS[CHA-BAGAN OPS AI]
    direction TB
    uc1(R1 View honest SLI, exclusions, burn ladder)
    uc2(R2 Review attribution: object, field, old/new, commit, evidence)
    uc3(Correct or decline attribution)
    uc4(R3 View blast radius and severity)
    uc5(R4 Review ladder plan and safety refusals)
    uc6(Approve / edit / reject plan)
    uc7(R5 Execute action idempotently)
    uc8(R6 Verify recovery and close incident)
    uc9(Kill switch / take over / set autonomy)
    uc10(Error budget and incident history)
    uc11(Propose attribution within guardrails)
    uc12(Re-run scenario A-R, change objective in config)
    uc13(Swap reasoning adapter by config)
  end
  sre --- uc1 & uc2 & uc3 & uc4 & uc5 & uc7 & uc8 & uc9
  appr --- uc6 & uc9
  plat --- uc2 & uc5 & uc13
  own --- uc2 & uc3
  mgr --- uc10 & uc1
  agent --- uc11
  gitops -. self-heal may revert out-of-band fix .- uc5
  judge --- uc12 & uc13 & uc9
```

</details>

## b) ER diagram - our Postgres schema

Real columns from migrations 0001-0003. Logical FKs shown; `history_events` and `corrections` are append-only (UPDATE/DELETE revoked from `app_user`). `request_idempotency` (scope,key) is the global/per-incident idempotency claim table used by `mutate`; `action_executions` PK (incident_id, idempotency_key) guards actions. `users`, `refresh_tokens`, `idempotency_keys`, RLS and Argon2/JWT are scaffold leftovers from the template; the incident platform uses the demo `X-Actor`/`X-Role` identity. `id_counters` backs `next_id()` (INC-001 ...). Incident, indicator, attribution and plan details are JSONB documents (see API_CONTRACT.md).

![b) ER diagram - our Postgres schema](png/b-er.png)

<details><summary>Mermaid source</summary>

```mermaid
erDiagram
  users ||--o{ refresh_tokens : has
  users ||--o{ idempotency_keys : owns
  incidents ||--o{ plans : has
  incidents ||--o{ action_executions : has
  incidents ||--o{ corrections : has
  incidents ||--o{ history_events : logs
  users {
    uuid id PK
    citext email UK
    text password_hash
    timestamptz created_at
  }
  refresh_tokens {
    uuid id PK
    uuid user_id FK
    uuid family_id
    text token_hash UK
    timestamptz revoked_at
    timestamptz expires_at
  }
  idempotency_keys {
    text key PK
    uuid user_id PK
    text request_hash
    int response_status
    jsonb response_body
  }
  request_idempotency {
    text scope PK
    text key PK
    text request_hash
    int response_status
    jsonb response_body
    timestamptz created_at
  }
  incidents {
    text id PK
    text scenario
    text service
    text status
    text processing_state
    text severity
    text autonomy
    text summary
    jsonb indicator
    jsonb attribution
    jsonb blast_radius
    jsonb verification
    numeric budget_consumed_fraction
    int version
    timestamptz created_at
    timestamptz updated_at
  }
  plans {
    text id PK
    text incident_id FK
    text status
    text created_by
    jsonb actions
  }
  history_events {
    bigserial id PK
    text entity_id
    text incident_id
    text type
    text actor
    text instance_id
    jsonb payload
    timestamptz at
  }
  action_executions {
    text idempotency_key PK
    text incident_id PK
    text action_id
    text request_hash
    text status
    jsonb response
  }
  corrections {
    bigserial id PK
    text incident_id FK
    text field
    jsonb from
    jsonb to
    text actor
    text reason
    timestamptz at
  }
  outbox {
    uuid id PK
    text aggregate
    text event_type
    jsonb payload
    timestamptz published_at
    int attempts
    timestamptz locked_until
    text last_error
  }
  control {
    boolean singleton PK
    boolean kill_switch
    text default_autonomy
    text updated_by
  }
  leases {
    text name PK
    text holder
    timestamptz expires_at
  }
  id_counters {
    text prefix PK
    bigint n
  }
```

</details>

## c) Sequence - Scenario A end to end

UI -> nginx -> API -> store + outbox -> worker -> reasoning (rules compute, LLM selects) -> plan -> approval -> idempotent execute -> verify -> close. Safety chain is evaluated before any Apply. Closing is human-only and requires recorded verification.

![c) Sequence - Scenario A end to end](png/c-seq-scenario-a.png)

<details><summary>Mermaid source</summary>

```mermaid
sequenceDiagram
  autonumber
  actor Op as On-call SRE (UI)
  participant LB as nginx :8080
  participant API as api-1 / api-2
  participant PG as Postgres
  participant W as worker (lease leader)
  participant R as Reasoning (LLM then rules)
  participant S as Safety chain
  participant SIM as Remediation adapter (simulated)
  Op->>LB: POST /scenarios/A/run (Idempotency-Key)
  LB->>API: round-robin
  API->>API: collect fixture, observe SLI + exclusions, blast, severity
  API->>PG: tx: claim key, save incident DETECTED, history, outbox(attribute)
  API-->>Op: 201 incident (burn 142x, SEV-1)
  W->>PG: claim outbox (lease, SKIP locked)
  W->>R: Attribute(incident, changes, evidence)
  R->>R: rules compute candidates (object, field, 200 to 20, a41f9c2)
  R->>R: LLM picks candidate and words narrative, guard validates
  R-->>W: Attribution (proposal)
  W->>PG: status ATTRIBUTED, history cause_attributed
  Op->>LB: POST /incidents/id/attribution confirm
  Op->>LB: POST /incidents/id/plans
  API->>PG: plan = ladder retry..roll_back..escalate, each classified
  Op->>LB: POST /approvals approve (named human)
  Op->>LB: POST /actions (Idempotency-Key K)
  API->>S: evaluate chain (human_recency, emergency, self_heal, ...)
  S-->>API: allow or refusal naming the guard
  API->>SIM: Apply(action, K, dryRun=false)
  API->>PG: tx: action_executions, history action_executed, outbox(executed), store response for K
  API-->>Op: 200/201 executed
  Op->>LB: POST /verification (cause_removed, symptom_resolved)
  Op->>LB: POST /closure (human only)
  API->>PG: status RESOLVED, budget consumed recorded, history
```

</details>

## d) Sequence - idempotent replay and LB failover (api-1 killed)

nginx passive health check (`max_fails=1 fail_timeout=5s`); `proxy_next_upstream error timeout` only (never `non_idempotent`), so a POST is re-sent only if it never reached the dead instance. Duplicates are further guarded by the shared-Postgres idempotency claim, so any instance can serve any request.

![d) Sequence - idempotent replay and LB failover (api-1 killed)](png/d-seq-replay-failover.png)

<details><summary>Mermaid source</summary>

```mermaid
sequenceDiagram
  autonumber
  actor Op as Operator
  participant LB as nginx (max_fails=1, fail_timeout=5s)
  participant A1 as api-1 :8001
  participant A2 as api-2 :8002
  participant PG as Postgres (shared)
  Op->>LB: POST /incidents/I/actions  Idempotency-Key K
  LB->>A1: proxy
  A1->>PG: tx: ClaimIdempotency(scope,K,hash) -> claimed
  A1->>PG: apply action, history, PutIdempotency(response)
  A1-->>Op: 200 executed
  Note over A1: api-1 is killed
  Op->>LB: POST same body, same key K (retry)
  LB-xA1: connect error / timeout
  Note over LB: proxy_next_upstream error timeout, A1 marked down for 5s
  LB->>A2: re-send (never sent to A1)
  A2->>PG: tx: ClaimIdempotency -> exists, same hash, response stored
  A2->>PG: history action_replayed (instance_id=api-2)
  A2-->>Op: 200 same body + replayed:true (no second side effect)
  Op->>LB: POST same key K, different body
  LB->>A2: proxy
  A2->>PG: hash differs
  A2-->>Op: 422 IDEMPOTENCY_MISMATCH
```

</details>

## e) Sequence - LLM call: key pool, breaker, guardrails, fallback, injection as data

Rules run first and fix the candidate set and evidence IDs; the model may only choose among them and word the narrative. Output is untrusted: `guard.Validate` runs outside the model. Any failure returns the deterministic rules result labelled `[degraded: ...]`, so the platform never blocks on the LLM. Injection text is flagged by `domain/injection.go` before the model sees it and the guard rejects output that follows it.

![e) Sequence - LLM call: key pool, breaker, guardrails, fallback, injection as data](png/e-seq-llm.png)

<details><summary>Mermaid source</summary>

```mermaid
sequenceDiagram
  autonumber
  participant Wk as worker
  participant Ru as rules adapter (deterministic)
  participant LL as LLM adapter
  participant BR as per-provider breaker + key pool
  participant G as guard.Validate (outside model)
  participant GM as Gemini (OpenAI-compatible)
  Wk->>Ru: Compute(request)
  Ru->>Ru: scan logs, metrics, spans, changes, flag injection text as data
  Ru-->>LL: candidates[] + evidence IDs + injection flags + ruled_out
  alt no candidates
    LL-->>Wk: abstain (insufficient_evidence), model may not invent a cause
  else candidates exist
    LL->>LL: step/loop tracker (max steps, identical plans)
    LL->>BR: allow?
    BR-->>LL: closed (else: skip provider)
    loop each key in pool (sticky on working key, cooldown on 429)
      LL->>GM: chat completion (untrusted text fenced as data)
      GM-->>LL: JSON or error
    end
    LL->>G: Validate(raw JSON)
    Note over G: schema, evidence ids exist, candidate index in range, injection not followed, action allowlist, autonomy not raised, repeated output
    alt valid
      G-->>LL: Output
      LL-->>Wk: rules candidate selected, narrative composed, adapter=llm
    else rejected / LLM down / breaker open / no key
      LL-->>Wk: rules result, adapter=rules, narrative prefixed [degraded: reason]
    end
  end
  Note over Wk: result is a proposal only, human confirms, state machine unchanged by model
```

</details>

## f) State diagram - incident lifecycle

Real statuses and edges from `domain/lifecycle.go`. Invalid edges return `INVALID_TRANSITION`. RESOLVED requires a human actor, recorded verification and recorded closure. Approval timeout goes AWAITING_APPROVAL -> ESCALATED, never to EXECUTING.

![f) State diagram - incident lifecycle](png/f-state-lifecycle.png)

<details><summary>Mermaid source</summary>

```mermaid
stateDiagram-v2
  [*] --> DETECTED
  DETECTED --> ATTRIBUTING
  ATTRIBUTING --> ATTRIBUTED
  ATTRIBUTING --> NEEDS_REVIEW
  NEEDS_REVIEW --> ATTRIBUTING
  ATTRIBUTED --> PLANNING
  ATTRIBUTED --> NEEDS_REVIEW : operator declines
  PLANNING --> AWAITING_APPROVAL
  PLANNING --> EXECUTING
  PLANNING --> ESCALATED
  AWAITING_APPROVAL --> EXECUTING : named approval
  AWAITING_APPROVAL --> NEEDS_REVIEW
  AWAITING_APPROVAL --> ESCALATED : timeout, never auto-approve
  EXECUTING --> VERIFYING
  EXECUTING --> ESCALATED
  VERIFYING --> RESOLVED : human only, needs verification and closure
  VERIFYING --> PLANNING : not recovered, next rung
  VERIFYING --> ESCALATED
  ESCALATED --> PLANNING
  RESOLVED --> ATTRIBUTING : reopen
```

</details>

## g) Safety chain (Chain of Responsibility)

Guard names are the constants in `domain/safety.go`, in the order assembled by the chain builder. Guards are pure; first refusal wins and names itself; adding a guard does not edit existing ones. Statement order is human-recency -> emergency -> self-heal -> sync window -> idempotency -> blast radius -> autonomy -> approval; we add `kill_switch`.

![g) Safety chain (Chain of Responsibility)](png/g-safety-chain.png)

<details><summary>Mermaid source</summary>

```mermaid
flowchart LR
  req[Action request] --> g1[1 human_recency<br/>human change under 30 min]
  g1 --> g2[2 emergency_pattern<br/>commit matches EMERGENCY-]
  g2 --> g3[3 self_heal_ownership<br/>GitOps self-heals path]
  g3 --> g4[4 sync_window<br/>sync window denies]
  g4 --> g5[5 idempotency<br/>key already applied]
  g5 --> g6[6 kill_switch<br/>all incidents at L0]
  g6 --> g7[7 blast_radius<br/>exceeds max allowed]
  g7 --> g8[8 autonomy_level<br/>L needed vs effective]
  g8 --> g9[9 approval<br/>named human, exact action]
  g9 --> ok([Execute via Remediation port])
  g1 & g2 & g3 & g4 & g5 & g6 & g7 & g8 & g9 -. first refusal names the guard .-> ref([Refusal: held, escalated or replayed, recorded in history])
```

</details>

## h) 8-stage pipeline with R-mapping

Collect -> Observe -> Correlate -> Attribute -> Decide -> Remediate -> Verify -> Learn. R13 (meta) observes the platform itself. Our code emits stage spans named collect, observe, correlate (and later stages) via `Instrument.Stage`.

![h) 8-stage pipeline with R-mapping](png/h-pipeline.png)

<details><summary>Mermaid source</summary>

```mermaid
flowchart LR
  c[1 Collect<br/>R7] --> o[2 Observe<br/>R1 R8] --> co[3 Correlate<br/>R3 R9] --> at[4 Attribute<br/>R2 R10] --> d[5 Decide<br/>R4 R15 R16] --> r[6 Remediate<br/>R5 R11 R17] --> v[7 Verify<br/>R6 R12] --> l[8 Learn<br/>R14]
  m[[Meta R13: platform emits its own traces, metrics, logs, SLO, dead-man switch]] -.-> c
  m -.-> l
  c -. can end chain with recorded reason .-> stop([Stop / NEEDS_REVIEW / ESCALATED])
  at -.-> stop
  d -.-> stop
```

</details>

## i) C4 level 1 - system context



![i) C4 level 1 - system context](png/i1-c4-context.png)

<details><summary>Mermaid source</summary>

```mermaid
flowchart TB
  sre([On-call SRE / Approver / Platform engineer / Service owner / Manager])
  sys[CHA-BAGAN OPS AI<br/>Incident commander: observe, attribute, decide, remediate, verify]
  tel[(Telemetry: Prometheus, Loki, Tempo<br/>via fixtures or OTel Collector)]
  git[(Config repo infra/mesh + GitOps controller)]
  llm[[LLM provider: Gemini, OpenAI-compatible]]
  k8s[[Simulated cluster / mesh]]
  sre -->|review, approve, close| sys
  sys -->|query metrics, logs, traces| tel
  sys -->|read change history| git
  sys -->|reasoning calls, guarded| llm
  sys -->|apply actions via port| k8s
  git -. self-heal reverts out-of-band changes .-> k8s
```

</details>

## i) C4 level 2 - containers

Web UI sits in `apps/web`; Go services in `services/core/cmd/{api,worker,seed}`. The Node/Express `api`, MongoDB, Redis and Kafka in the repo scaffold are not part of the incident platform path.

![i) C4 level 2 - containers](png/i2-c4-container.png)

<details><summary>Mermaid source</summary>

```mermaid
flowchart TB
  user([Operator browser])
  subgraph plat[CHA-BAGAN OPS AI]
    web[Web UI<br/>Next.js :3000]
    lb[nginx LB :8080<br/>health, rate limit, request id]
    a1[API instance 1 :8001<br/>Go]
    a2[API instance 2 :8002<br/>Go]
    wk[Worker<br/>Go, lease leader<br/>outbox relay + approval sweep]
    pg[(Postgres 18<br/>incidents, history, outbox, idempotency)]
    otel[OTel Collector]
  end
  llm[[Gemini LLM]]
  obs[(Prometheus / Loki / Tempo)]
  graf[Grafana]
  user --> web --> lb
  lb --> a1 & a2
  a1 & a2 --> pg
  wk --> pg
  wk --> llm
  a1 & a2 & wk -->|OTLP| otel --> obs --> graf
```

</details>

## j) Deployment

Compose runs infra only (nginx, Postgres, observability profile `obs`); Go API instances and worker run natively on the host (nginx reaches them at `host.docker.internal:8001/8002`). No local image builds.

![j) Deployment](png/j-deployment.png)

<details><summary>Mermaid source</summary>

```mermaid
flowchart LR
  subgraph host[Single host: docker compose + native Go processes]
    subgraph native[Native processes]
      api1[api-1 :8001]
      api2[api-2 :8002]
      worker[worker]
      webui[web :3000]
    end
    subgraph dc[docker compose]
      nginx[nginx :8080]
      pg[(Postgres 18 :5432)]
      oc[otel-collector :4317 / :4318]
      prom[(Prometheus :9090)]
      loki[(Loki :3100)]
      tempo[(Tempo :3200)]
      graf[Grafana :3001]
    end
  end
  gem[[Gemini API]]
  webui --> nginx
  nginx -->|passive health check| api1 & api2
  api1 & api2 & worker --> pg
  api1 & api2 & worker -->|OTLP| oc
  oc --> prom & loki & tempo
  prom & loki & tempo --> graf
  worker -->|HTTPS, key pool| gem
```

</details>

## k) Data flow - SLI computation with exclusions

Order matters for counting: each exclusion reports how many requests it removed and the rate without it. Objective, window, exclusions and ladder come from config so a reviewer can change 99.9% to 99% and recompute from stored data.

![k) Data flow - SLI computation with exclusions](png/k-sli-dataflow.png)

<details><summary>Mermaid source</summary>

```mermaid
flowchart LR
  raw[Raw edge requests<br/>ts, route, outcome, attempt, is_canary, mesh_rejected] --> total[Raw total + errors<br/>e.g. A: 30000 / 4260]
  raw --> e1{canary-route<br/>is_canary}
  e1 -->|removed N1| e2{mesh-local-rate-limit<br/>mesh_rejected}
  e2 -->|removed N2| e3{retried-attempt<br/>attempt gt 1}
  e3 -->|removed N3| uv[User-visible requests + errors]
  e1 -.-> cf1[Rate without canary rule]
  e2 -.-> cf2[Rate without rate-limit rule]
  e3 -.-> cf3[Rate without retry rule]
  uv --> sli[SLI = ok / total user-visible]
  cfg[(slo.yaml: objective, window, exclusions, ladder)] --> sli
  sli --> burn[burn = error rate / 1 - objective]
  burn --> lad{Ladder: long AND short window >= factor<br/>14.4 / 6 / 3 / 1}
  lad --> sev[Severity + page / ticket]
  uv --> bud[30-day budget consumed]
```

</details>

## l) Hexagonal ports and adapters

Real package names under `services/core/internal`. `archtest/arch_test.go` fails the build if the core imports an adapter. Swap live by config: reasoning adapter `rules | llm | fault`; store `memory | postgres`.

![l) Hexagonal ports and adapters](png/l-hexagonal.png)

<details><summary>Mermaid source</summary>

```mermaid
flowchart LR
  subgraph driving[Driving side]
    http[httpapi<br/>REST + middleware]
    wrk[worker<br/>outbox relay, approval sweep]
    seed[cmd/seed]
  end
  subgraph core[Core: no framework imports]
    app[app<br/>use cases: pipeline, lifecycle, advanced]
    dom[domain<br/>sli, ladder, attribution, safety, lifecycle, recovery, blast, injection]
    ports[ports<br/>MetricsQuery LogQuery TraceQuery ChangeEvents<br/>Remediation Reasoning Notification Store Tx Clock ScenarioSource]
  end
  subgraph driven[Driven adapters]
    pg[adapters/postgres]
    mem[adapters/memstore]
    fix[adapters/fixture]
    rea[adapters/reasoning<br/>rules, llm, fault, guard]
    rem[adapters/remediation/sim]
  end
  http --> app
  wrk --> app
  seed --> app
  app --> dom
  app --> ports
  pg -.implements.-> ports
  mem -.implements.-> ports
  fix -.implements.-> ports
  rea -.implements.-> ports
  rem -.implements.-> ports
  arch[archtest: build fails if core imports an adapter] -.-> core
```

</details>

## Existing figures from the problem pack

Copied from the repo for reference (`figures/`): five stages, hexagonal (fig9), safety chain (fig10), bounded agent (fig11), collect/correlate (fig8).

![five-stages](figures/five-stages.png)

![fig8](figures/fig8.png)

![fig9](figures/fig9.png)

![fig10](figures/fig10.png)

![fig11](figures/fig11.png)

