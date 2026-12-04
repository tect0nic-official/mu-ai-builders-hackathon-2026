# CHA-BAGAN OPS AI - R&D / understanding pack

Prepared for first-phase judge questioning ("what do you understand about the problem?"). Read in order; each file stands alone. Sources are read-only: the problem statement, team notes, and the r8 implementation (`/home/tajwar/dev/mu-wt/r8`). Status claims were checked against code and test names; rehearse before claiming on stage.

| File | What it is |
|---|---|
| [01-problem-understanding.md](01-problem-understanding.md) | Problem in plain English, three hard distinctions, roles, success, R1-R17 table, scoring, Bangla summary |
| [02-domain-glossary.md](02-domain-glossary.md) | SLI/SLO/burn ladder, exclusions, Envoy flags, DestinationRule fields, GitOps, outbox, idempotency, RLS, hexagonal, CoR, Saga |
| [03-numbers-cheatsheet.md](03-numbers-cheatsheet.md) | Scenario A-H numbers computed from acceptance JSON, Appendix C budget math, errata corrections |
| [04-scenarios-A-R.md](04-scenarios-A-R.md) | Setup / trap / correct behaviour / how we handle it / honest status for A-R and R1-R17 |
| [05-architecture.md](05-architecture.md) | 12 diagrams (use case, ER, 3 sequences, state, safety chain, pipeline, C4, deployment, SLI data flow, hexagonal), PNG + Mermaid |
| [06-judge-qa.md](06-judge-qa.md) | 33 likely questions with crisp answers and honest status tags |
| [07-traps-checklist.md](07-traps-checklist.md) | Pre-demo checklist of traps and the "say it honestly" list |
| [08-diagrams-explained.md](08-diagrams-explained.md) | Every diagram explained: how to read it, 30-second script, judge Q&A, code path, Bangla summary |
| [09-architecture-patterns.md](09-architecture-patterns.md) | Section 19 patterns: code, test, 30-second judge explanation |

Diagram sources: [diagrams/](diagrams/) (`*.mmd`). Rendered images: [png/](png/). Reference figures copied from the repo: [figures/](figures/).

## Diagram index

| Diagram | Source | Image |
|---|---|---|
| a Use case | [a-usecase.mmd](diagrams/a-usecase.mmd) | [png](png/a-usecase.png) |
| b ER (Postgres) | [b-er.mmd](diagrams/b-er.mmd) | [png](png/b-er.png) |
| c Sequence: Scenario A | [c-seq-scenario-a.mmd](diagrams/c-seq-scenario-a.mmd) | [png](png/c-seq-scenario-a.png) |
| d Sequence: replay + failover | [d-seq-replay-failover.mmd](diagrams/d-seq-replay-failover.mmd) | [png](png/d-seq-replay-failover.png) |
| e Sequence: LLM | [e-seq-llm.mmd](diagrams/e-seq-llm.mmd) | [png](png/e-seq-llm.png) |
| f Lifecycle states | [f-state-lifecycle.mmd](diagrams/f-state-lifecycle.mmd) | [png](png/f-state-lifecycle.png) |
| g Safety chain | [g-safety-chain.mmd](diagrams/g-safety-chain.mmd) | [png](png/g-safety-chain.png) |
| h 8-stage pipeline | [h-pipeline.mmd](diagrams/h-pipeline.mmd) | [png](png/h-pipeline.png) |
| i C4 context / container | [i1](diagrams/i1-c4-context.mmd), [i2](diagrams/i2-c4-container.mmd) | [png](png/i1-c4-context.png), [png](png/i2-c4-container.png) |
| j Deployment | [j-deployment.mmd](diagrams/j-deployment.mmd) | [png](png/j-deployment.png) |
| k SLI data flow | [k-sli-dataflow.mmd](diagrams/k-sli-dataflow.mmd) | [png](png/k-sli-dataflow.png) |
| l Hexagonal | [l-hexagonal.mmd](diagrams/l-hexagonal.mmd) | [png](png/l-hexagonal.png) |

Re-render: `docker run --rm -u $(id -u):$(id -g) -v /home/tajwar/dev/mu-rnd:/data minlag/mermaid-cli -i /data/diagrams/X.mmd -o /data/png/X.png -b white -s 2`
