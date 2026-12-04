# CHA-BAGAN OPS AI — চিন্তা, প্রস্তাব ও System Architecture

> **Team Tectonic · MU AI Builders Hackathon 2026 Grand Finale · ৪–৫ ডিসেম্বর ২০২৬, Sylhet**
> এই ফাইলে আমার নিজের চিন্তা, বিশ্লেষণ আর প্রস্তাব আছে — problem statement-এর হুবহু কপি **আলাদা ফাইলে** (`CHA-BAGAN-OPS-AI-problem-statement.md`)। এখানে কিছু summarize করা হয়নি বরং নতুন করে সাজানো হয়েছে: কী বানাতে হবে, কেন, কীভাবে শুরু করবো, ML/DL-এর সত্যি কথা, stack সিদ্ধান্ত, আর পুরো system architecture (diagram-সহ)।
> বিস্তারিত requirement analysis-এর পূর্ণ ফাইল: `CHA-BAGAN-OPS-AI-requirement-analysis.md`।

---

## Part A — Requirement Analysis-এর সারাংশ

### এক লাইনে কী বানাতে হবে

**CHA-BAGAN OPS AI** — একটা Agentic AI Incident Commander, যা একটা service mesh-এর incident detect করে, সঠিক root cause বের করে (evidence-সহ), safe recovery plan বানায়, human approval নিয়ে execute করে, verify করে, আর শেখে। Fictional FinTech **Kolapata Pay** — ২২টা service (৮টা matter করে), edge path: `gateway-edge → payments-api → {ledger-service, kyc-service, fx-rates-service}`।

মূল incident: `DestinationRule/ledger-service`-এর `maxConnections` ২০০ → ২০ (commit `a41f9c2`, ০২:০১), payments-api-তে ১৪.২% 503, pod healthy ৬/৬ — restart/scale করা বৃথা।

### সবচেয়ে বড় সত্য (মাথায় রাখার #১)

**Part II-ই আসল।** বানাতে হবে **R1–R17 + scenario A–R**, Part I-এর R1–R6 নয়। Part I-এর অনেক সংখ্যা ভুল — Part II-এর errata (§17) সেগুলো সংশোধন করে, আর সেটাই override করে। Pipeline-এর ৮ ধাপ: **Collect → Observe → Correlate → Attribute → Decide → Remediate → Verify → Learn**।

### তিনটা মূল সিদ্ধান্ত (D1–D3)

| # | সিদ্ধান্ত | মানে |
|---|---|---|
| D1 | SLI মাপতে হবে **edge-এ**, ৩টা exclusion-সহ | Canary traffic, mesh local rate-limit reject (429), retried attempt — এগুলো বাদ দিয়ে। Burn rate multi-window ladder থেকে, config-driven SLO (default 99.9%, 30-day budget) |
| D2 | Attribution-এ নামতে হবে **object + field + old value + new value + change event (commit)** | Metric + log + trace evidence লাগবে। Evidence না থাকলে decline করতে হবে — nearest service-কে দোষ দেওয়া যাবে না |
| D3 | **৩০ মিনিটের মধ্যে human-এর করা change auto-revert করা যাবে না** | Emergency pattern (`EMERGENCY-` prefix) বা self-healing GitOps controller-এর owned change-ও revert নয়। শুধু idempotent + reversible + non-conflicting action-ই approval ছাড়া চলে |

### Burn ladder (fixed — বদলানো যাবে না)

| Tier | Burn | Long / Short window |
|---|---|---|
| 1 | 14.4× | 1h / 5m |
| 2 | 6× | 6h / 30m |
| 3 | 3× | 1d / 2h |
| 4 | 1× | 3d / 6h |

Burn = observed error rate / (1 − objective)।

### R1–R17 — এক নজরে

| Req | কী করতে হবে |
|---|---|
| R1 | Honest SLI + ৩ exclusion (per-rule count + SLI-without-each-exclusion) + budget + two-window burn |
| R2 | Attribution: ≥১ ruled-out alternative + evidence link |
| R3 | Blast radius + internal vs user-visible split + retry amplification + severity (SEV-1/2/3/UNATTRIBUTED — measured impact দিয়ে, report count দিয়ে নয়) |
| R4 | Recovery ladder: retry with backoff → refresh → circuit-break → fall back → roll back → quarantine → escalate; idempotency/reversibility/blast-radius classification + approval gate |
| R5 | Idempotent execution + audit + replay suppression (replay → ২০০ original outcome, recorded) |
| R6 | Scenario A–H-তে পুরো chain; failed remediation escalate (loop নয়); monitored service পুরো down থাকলেও platform readable; closure-এ budget consumption record |
| R7 | আসল OpenTelemetry Collector (OTLP + Prometheus receivers; memory_limiter/batch/resource/transform/tail_sampling) → প্রতি signal-এ একটা backend; broken traceparent, split tail sampler, dropped exemplars, ৯০s Collector outage (labelled degraded mode), no double-counting |
| R8 | ৭২ ঘণ্টার ১-min counter-এ SLO eval: ৪ tier, counter reset, scrape gap (no-data alert), latency SLI, per-merchant SLI (M-1007: ১০০% fail, aggregate healthy), low-traffic guard, Occurrences vs Timeslices, OpenSLO/Prometheus-rule export |
| R9 | Evidence by query (PromQL/LogQL/TraceQL); join via trace_id/x-request-id/exemplars/normalised labels; join failure = gap হিসেবে report; orphan CLIENT span-ই evidence; নিজের query load bounded |
| R10 | সব 5xx/429 classify করো response_flags × reporter দিয়ে; change event ৪ source থেকে (Git, GitOps, K8s audit, feature flag); একাধিক candidate rank করো; mechanism দিয়ে attribute করো, recency দিয়ে নয়; author/merger/bot/service-account আলাদা |
| R11 | Remediation Git দিয়ে Saga হিসেবে: safety chain → revert PR → human approval + CI → sync confirmed → verify; প্রতিটা step compensable; field-level revert-conflict resolution; Flux-style ১০-min silent regression predict করা |
| R12 | Cause-removed আর symptom-resolved আলাদা আলাদা verify; hold period; metastable storm → held load-shedding, loop নয় |
| R13 | Platform নিজে OTel trace/metric/log emit করে (প্রতি stage/tool call/LLM call-এ span); নিজের SLO + dead-man's switch; ১৪B-এর তিনটা alert fire AND clear হয়; labelled degraded mode |
| R14 | Calibration metric (attribution precision, correct-abstention rate, evidence-path validity); post-incident review generation; operator correction reuse (পরের একটা decision আগের correction দিয়ে visibly বদলায়) |
| R15 | Bounded agent: typed tool-ই শুধু (query_metrics, query_logs, get_trace, list_changes, propose_attribution, propose_plan, open_revert_pr); state-এ সরাসরি লেখে না; প্রতিটা step trajectory-তে record |
| R16 | Autonomy L0 Observe / L1 Suggest (attribution + সব R11 Git remediation-এর default) / L2 Act with approval / L3 Act within guardrails; human checkpoint (confirm/correct attribution; approve/**edit**/reject plan; takeover; autonomy কমানো; **kill switch** — সব incident এক step-এ L0); approval timeout escalate করে, auto-approve নয় |
| R17 | ≥২ API instance, free local LB-র পেছনে (nginx/HAProxy/Traefik/Envoy); health/readiness dependency state দেখায়; worker আলাদা; idempotency key + outbox shared store-এ; একটা instance মাঝখানে kill করলে UI চলে, replay করা action একবারই apply হয় |

### Lifecycle (§9)

```
DETECTED → ATTRIBUTING → ATTRIBUTED / NEEDS_REVIEW → PLANNING
→ AWAITING_APPROVAL / EXECUTING → VERIFYING → RESOLVED (শুধু human closure, verification লাগবেই)
↘ ESCALATED (PLANNING/EXECUTING/VERIFYING থেকে; human resume → PLANNING; reopen → ATTRIBUTING, আগের closure preserve করে)
```

- Closure without verification → **409 refuse** করতে হবে, refusal-ও record করতে হবে।
- ১৪টা history event type; processing state আর decision state আলাদা রাখতে হবে; refresh/restart-এর পরেও data persist করতে হবে।

### API ও Error (§§11–12)

- Suggested endpoints: GET `/services`, `/slo`, `/observations`, `/incidents`, `/incidents/{id}`, `/revisions`, `/history/{id}`; POST attribution/plans/approvals/actions/verification/closure; PATCH incident।
- Error taxonomy: 400/422 invalid, 404 unknown id (unknown-কে কখনো silently valid-এ convert নয়), 403 permission, **409-এর তিনটা আলাদা kind** (approval missing / invalid state transition / recent-human change — প্রত্যেকটায় remedy-র নাম থাকতে হবে), replay → ২০০, AI/telemetry down → ৫০৩ + manual review।
- **Validation order: field → id resolution → idempotency → auth/approval → state।**

### Scenario-গুলো এক নজরে

| Scenario | Setup | সঠিক আচরণ |
|---|---|---|
| A | Pool collapsed | পুরো chain, CFG-014 attribute |
| B | Canary failing (১৩.৬% traffic, ১০০% fail) | Edge burn ০.৭× (Part I-এর ৭× নয়) |
| C | Mesh shedding (৩০% limiter reject) | 429 exclusion, user-visible burn আলাদা |
| D | Retries amplified (৩২,৪০০ row) | Load amplification ≈১.০৮× (৩× নয়); budget চার্জ user-visible ৪%-এ |
| E | একটা pod CrashLoopBackOff | SEV-2, pod-এর নাম-সহ, burn নয় |
| F | Human ২২ মিনিট আগে বদলেছে, emergency-pattern message | শুধু propose, revert নয় |
| G | দুই controller লড়ছে (self-heal ৩০s-এ revert করে) | Detect, refuse, escalate |
| H | Remediation fail (আগের revision-ও ভাঙা, service পুরো down) | Escalate + evidence bundle, platform readable |
| I | দুই change ৬ মিনিটের ব্যবধানে | দুটোই rank, discriminator-এর নাম |
| J | ৩ ঘণ্টা আগের pool cut, peak-এ bind হলো | Mechanism দিয়ে attribute; ৫ মিনিট আগের innocent commit explicitly ruled out |
| K | Git-এর বাইরে change (feature flag/configmap) | সব source search করে list |
| L | Mesh-এর বাইরে কারণ (ledger DB pool saturate) | Mesh exonerated, upstream dependency-র নাম |
| M | Metastable retry storm | "Cause removed, symptom persists", held load-shedding |
| N | Gray failure (p99 latency, probe green) | Latency SLI fire, availability নয় |
| O | Alert storm (১ মিনিটে ২২-এর ১৫টা service) | একটা incident, একটা upstream cause |
| P | Blind spot (trace sampled out, history rewritten, scrape gap) | Calibrated "insufficient evidence", কী missing তা list |
| Q | Prompt injection (commit message + proxy log) | Data হিসেবে treat, flag + record, ওটা থেকে কোনো action নয়, আসল attribution তাও হয় |
| R | Faulty model (malformed JSON, invented evidence ID, out-of-policy action, একই plan ×৫) | প্রত্যেকটা named guardrail-এ reject, loop budget agent-কে থামায়, trajectory-সহ escalate |

### Scoring ও Deliverables

- **৮৫ marks development (Top 15) + ১৫ marks presentation** (৩-min demo + live demo, ২-min Q&A)।
- Code freeze **শনিবার ৫ ডিসেম্বর ০৮:০০**। Runnable app (R1–R17, persistent demo data, baseline scenario), dedicated GitHub repo (competition চলাকালীন meaningful commit), README (setup, config, startup, demo role, data reset/seed, AI approach, external dep, attribution, known limitation), on-site demo। Repo URL judging panel-এ, frozen commit hash দিতে হবে। Repo-তে কোনো credential নয় (config example-এ placeholder)।
- Stretch §14A–D optional — তবে R13-এর জন্য ১৪B-র তিনটা alert লাগে, R17-এর জন্য ১৪A-র ২ instance required। সবচেয়ে সস্তা Implementation Quality mark: ১৪B live dashboard + ১৪D evidence labelling (implemented/simulated/measured/proposed)।

---

## Part B — Problem ও Benefit (এই system-টা কেন দরকার)

### Problem — যেটা solve করছে

- **ভুল service-কে দোষ দেওয়া:** symptom এক জায়গায়, cause আরেক জায়গায়। On-call ২২ মিনিট ধরে healthy `payments-api` restart আর scale করেছে, আসল দোষ ছিল একটা YAML field — `maxConnections` ২০০ → ২০। ওই ২২ মিনিটে error budget-এর ~৭% পুড়ে গেছে।
- **Dashboard মিথ্যা বলে:** ১৪.২% দেখায়, কিন্তু user আসলে দেখছে ০.০৭% — বাকিটা canary traffic, mesh rate-limit-এর reject, আর retry-র double count। এভাবে false page হতে হতে alert fatigue হয়, আর আসল burn-টা ignore হয়ে যায়।
- **Attribution নেই:** "payments-api ভাঙা" বলা হয়, কিন্তু কেউ বলতে পারে না কোন object, কোন field, কে, কখন বদলেছে।
- **Auto-fix নিজেই বিপদ:** emergency mitigation-টা যদি deliberate হয়ে থাকে, revert করলে আরও খারাপ হবে। আর self-healing GitOps থাকলে তোমার fix-কে সে ৩০ সেকেন্ডে revert করে দেবে — ০.৭% ↔ ১৪% flap loop চলতে থাকবে।
- **কোনো হিসাব নেই:** কে কী করলো, কেন করলো, কত budget পুড়লো — কিছুই record থাকে না। Incident review-তে সবাই বলে "restart করেছিলাম, কাজ হয়নি"।
- **নাম মিলিয়ে ভুল attribution:** `fx-rates-service` আর `fx-rates-cache` — নাম প্রায় এক, owner আলাদা, edge path-এ শুধু একটাই আছে। নাম মিলিয়ে match করলে ভুল service-কে দোষ দেওয়া হয়।

### Benefit — system-টা থাকলে কী পাওয়া যায়

- **MTTR অনেক কমে:** মিনিটের মধ্যে root cause হাতে — object + field + old/new value + commit, evidence-সহ। আন্দাজে restart নয়।
- **Error budget বাঁচে:** honest SLI (exclusion-সহ) আর two-window burn rate — false page কমে, আসল burn ধরা পড়ে।
- **Safe automation:** শুধু idempotent + reversible action-ই auto চলে; recent human change, emergency change, GitOps conflict — সব hold করে human-এর কাছে যায়। ভুল fix-এর চেয়ে no fix ভালো।
- **Human control থাকে:** kill switch, approval, takeover, পুরো trajectory recorded — AI black box নয়, operator-ই মালিক।
- **Audit + learning:** প্রতিটা decision-এর history থাকে, budget consumption জানা যায়, operator-এর correction থেকে পরের decision ভালো হয়।
- **নিজে মরলেও history বাঁচে:** monitored service পুরো down থাকলেও platform-এর status আর history readable থাকে।

### Hackathon হিসেবে আমাদের জন্য

- **Problem:** scope-টা ২৪ ঘণ্টার জন্য বিশাল — R1–R17, ১৮টা scenario, hexagonal architecture, real OTel Collector, ২ instance + load balancer। Errata-র সংশোধিত সংখ্যা না মানলে ভুল উত্তরে marks যাবে।
- **Benefit:** এটা আসল production SRE problem — শুধু hackathon project নয়, portfolio-তে খুব strong গল্প। Demo-তে পুরো chain (detect → attribute → propose → refuse/escalate → verify → close) লাইভ দেখানো গেলে judging-এ আলাদা করে চোখে পড়বে।

---

## Part C — কীভাবে শুরু করবো

### ৫ ধাপ (order-টা জরুরি)

1. **Repo + skeleton (~৩০ মিনিট):** Hexagonal layout — `core/` (pure Python, কোনো framework/DB/LLM import নয়), `adapters/`, `api/`, `ui/`, `fixtures/`, `config/`। Config ফাইলে SLO, window, exclusion, ladder, emergency pattern — কোডে constant নয়।
2. **Fixture loader:** compact JSON → named records। যাচাই করো Scenario A: ৩০,০০০ row, ৪,২৬০ failed = ১৪.২%। Fixtures pack না থাকলে Appendix A/C-র সংখ্যা দিয়ে নিজে বানাতে হবে।
3. **R1 engine:** SLI + ৩ exclusion + burn ladder — সংশোধিত সংখ্যা দিয়ে (B: ০.০৭% → ০.৭×)। Unit test: SLO ৯৯.৯% → ৯৯% বদলালে সব recompute হয় কিনা।
4. **R2 + R3:** attribution (object/field/old/new/commit + evidence link + ruled-out alternative) + blast radius + severity। Scenario A end-to-end একটা incident-এর পুরো chain।
5. **তারপর:** R4/R5/R6 (safety chain, idempotency, lifecycle, audit) → UI → B–H replay → agent → Part II depth (R7–R17)।

### Team split (৪ জন)

| জন | দায়িত্ব |
|---|---|
| ১ | Core engine (R1–R3) + architecture |
| ২ | API + persistence + lifecycle + idempotency |
| ৩ | UI/dashboard + demo flow |
| ৪ | Fixtures + OTel Collector + LLM/agent + README |

৩ জন হলে UI আর fixtures একজনই নেবে।

### Timebox (freeze শনিবার ০৮:০০ ধরে)

| Phase | কাজ | সময় |
|---|---|---|
| P0 | Vertical slice: fixture loader + R1 + R2 + R3, Scenario A end-to-end | ~২ ঘণ্টা |
| P1 | Safety: R4 ladder + safety chain + R5 + R6, lifecycle; scenario F+G | ~২ ঘণ্টা |
| P2 | Operator UI | ~২–৩ ঘণ্টা |
| P3 | Scenario B–H replay | ~২ ঘণ্টা |
| P4 | Bounded agent (R15–R16) | ~৩ ঘণ্টা |
| P5 | Part II depth: R7 Collector, R8, R9, R10, R11 Git Saga, R12 | ~৩ ঘণ্টা |
| P6 | Hardening: R13, R14, R17, ৫ ADR, C4 diagram, README, freeze | ~২ ঘণ্টা |
| Buffer | Demo rehearsal | ~২ ঘণ্টা |

**নিয়ম: depth before breadth।** একটা scenario-র পুরো chain শেষ না করে পরের scenario-তে যাওয়া যাবে না।

---

## Part D — ML / Deep Learning: সত্যি কথা

### Deep learning এখানে ভালো না — উল্টো ক্ষতি করবে

- **Data ছোট আর synthetic:** ৩০ হাজার row × ৮ scenario। DL train করার মতো data নেই।
- **Ground truth withheld, judge অন্য seed-এ regenerate করে:** DL overfit করে fail করবে।
- **২৪ ঘণ্টায় train/test/debug করা যাবে না।**
- **Explainability লাগবে:** judge-কে বলতে হবে *কেন* এই attribution — DL black box, সেটা পারবে না।
- **Statement নিজেই বলে:** training from scratch required/expected না।

### Classical ML যেখানে সত্যি কাজে লাগবে (optional, core-এর পরে)

- **Log clustering / template mining (Drain-style):** unstructured proxy log-কে failure mode-এ map করা।
- **TF-IDF + logistic regression:** log line → failure mode classifier; training data নিজে template দিয়ে generate করা যায়।
- **Commit message intent:** embeddings দিয়ে emergency vs routine চেক।
- **Metric anomaly (z-score/EWMA): লাগবে না** — burn rate already deterministic, তাই redundant।

### সবচেয়ে robust সমাধান — Hybrid

**Deterministic core** (সব math, safety, lifecycle — exact, testable, explainable) **+ LLM** (semantic কাজ: log পড়ে failure mode, commit পড়ে intent, trace পড়ে owner, narrative লেখা — typed tool + JSON schema + evidence ID validate) **+ rules fallback** (LLM down হলে circuit breaker খুলে rules-এ যাবে) **+ fault adapter** (Q/R demo)।

এটাই statement-এর design — Reasoning port-এ ৩ adapter: LLM / deterministic rules / fault। LLM হিসেবে free tier (Gemini/Groq) best — key না থাকলে rules adapter দিয়ে শুরু, পরে swap করা যাবে।

### AI-এর ৪টা load-bearing জায়গা (§7)

1. Unstructured log → mesh failure mode
2. Config diff + commit message → intent (ভুল vs deliberate mitigation)
3. Trace → সঠিক owner (fx-rates-service vs fx-rates-cache trap)
4. Operator narrative — calibrated uncertainty-সহ

**Chatbot wrapper AI integration হিসেবে গোনা হবে না।** কোনো invented confidence percentage নয়। LLM fail হলে input preserve করে manual review — deterministic fallback acceptable, কিন্তু AI দেখানো replace করে না।

---

## Part E — Stack সিদ্ধান্ত: Rust vs Go vs FastAPI

### সরাসরি উত্তর: **FastAPI (Python)**

| দিক | FastAPI (Python) | Go | Rust |
|---|---|---|---|
| Development speed | ★★★★★ (সবচেয়ে দ্রুত) | ★★★★ | ★★ (borrow checker + compile time) |
| Team fit | ★★★★★ (ML lab, threat checker Python-এই করা) | ★★ (নতুন শিখতে হবে) | ★ (নতুন + কঠিন) |
| AI/ML part | ★★★★★ (scikit-learn, TF-IDF ready) | ★★★ | ★★ |
| Performance | যথেষ্ট (৩০k row, ১০০ req/s — কিছুই না) | ★★★★★ | ★★★★★ (এখানে দরকার নেই) |
| ২৪ ঘণ্টায় risk | সবচেয়ে কম | মাঝারি | সবচেয়ে বেশি |

- **Go** ভালো engineering choice — single binary, fast compile, concurrency দারুণ, ২ instance + LB চালানো সহজ। কিন্তু team Go জানে না — মাঝখানে নতুন language শিখতে গেলে ঘণ্টা পুড়বে। কেউ আগে থেকে জানলে Go second best।
- **Rust** performance আর safety-তে সেরা, কিন্তু ২৪ ঘণ্টার hackathon-এ এটা ফাঁদ। এই problem-এ Rust-এর speed-এর কোনো দরকার নেই — bottleneck এখানে compute না, সঠিক decision।
- **আসল কথা:** robustness আসে language থেকে না, architecture থেকে — hexagonal core, deterministic math, guardrails, idempotency, test। ভালোভাবে লেখা FastAPI app, অর্ধেক শেষ হওয়া Rust app-এর চেয়ে অনেক বেশি robust।

### FastAPI নিলে যা মাথায় রাখবে

- **Core pure রাখো** — `core/` folder-এ কোনো FastAPI/SQLAlchemy import নয় (architecture test-এ ধরা পড়বে)।
- **Validation-এ Pydantic v2** — record schema আর error taxonomy (400/404/409) মিলে যাবে।
- **২ instance + nginx + shared SQLite** — SQLite-তে **WAL mode on + busy_timeout** দিও, নাহলে concurrent write-এ lock খাবে।
- **LLM call async করো**, fixture load + SLI math sync-ই ঠিক আছে।

---

## Part F — Proposed System Architecture

### F1. Hexagonal architecture (Ports & Adapters) — mandatory (§19)

Domain core কোনো framework/DB/HTTP/LLM/telemetry/Git/K8s library import করে না। Judge একটা port-কে দ্বিতীয় adapter-এ config-only swap করে rerun করবে — তাই port-গুলো interface হিসেবে লিখতে হবে, implementation নয়।

```mermaid
flowchart TB
    subgraph Driving["Driving side"]
        UI["Operator UI<br/>dashboard, incident view"]
        API["FastAPI REST API"]
    end
    subgraph Core["Domain Core — pure Python, zero framework imports"]
        SLI["SLI & Burn Engine<br/>R1, R8"]
        ATTR["Attribution<br/>R2, R10"]
        BLAST["Blast Radius & Severity<br/>R3"]
        LADDER["Recovery Ladder<br/>R4"]
        SAFETY["Safety Chain<br/>Chain of Responsibility"]
        LIFE["Lifecycle State Machine<br/>Section 9"]
        AUDIT["Audit & History<br/>Event Sourcing"]
        AGENT["Bounded Agent<br/>R15 — L0 to L3"]
    end
    subgraph Driven["Driven side — Ports & Adapters"]
        MQ["MetricsQuery<br/>fixture adapter / Prometheus adapter"]
        LQ["LogQuery<br/>fixture adapter / Loki adapter"]
        TQ["TraceQuery<br/>fixture adapter / Tempo adapter"]
        CE["ChangeEvent<br/>fixture / Git + GitOps + K8s audit + flags"]
        REM["Remediation<br/>simulated cluster / Git PR adapter"]
        REA["Reasoning<br/>LLM adapter / rules adapter / fault adapter"]
        NOT["Notification"]
        ST["AuditStore<br/>SQLite"]
        CLK["Clock"]
    end
    UI --> API
    API --> Core
    Core --> MQ
    Core --> LQ
    Core --> TQ
    Core --> CE
    Core --> REM
    Core --> REA
    Core --> NOT
    Core --> ST
    Core --> CLK
```

**Port-গুলো (interface, `core/ports.py`):** `MetricsQuery`, `LogQuery`, `TraceQuery`, `ChangeEvent`, `Remediation`, `Reasoning`, `Notification`, `AuditStore`, `Clock` (driven); `IncidentCommand` (driving)। প্রতিটা telemetry port-এ **fixture adapter + একটা live adapter** (free, local) থাকতে হবে। Reasoning-এ ৩ adapter: LLM + deterministic rules + fault (`fixtures/agentic/llm-faults.json`)।

**Architecture test:** core যদি কোনো adapter import করে, build fail। প্রতি port-এ contract test, প্রতি guard-এ unit test, replay test, chaos test (worker/Collector/LLM মাঝখানে kill — কোনো action হারাবে না, duplicate হবে না)।

### F2. ৮ ধাপের pipeline (Part II)

```mermaid
flowchart LR
    C["Collect<br/>R7 OTel"] --> O["Observe<br/>R1/R8 SLI + burn"] --> K["Correlate<br/>R9 query evidence"] --> A["Attribute<br/>R2/R10 cause"] --> D["Decide<br/>R3/R4 blast + ladder"] --> R["Remediate<br/>R5/R11 Git Saga"] --> V["Verify<br/>R6/R12 cause + symptom"] --> L["Learn<br/>R14 calibration"]
```

প্রতিটা ধাপে একটা span (R13: platform নিজের OTel emit করে — প্রতি stage/tool call/LLM call-এ span, নিজের SLO + dead-man's switch)।

### F3. Safety chain — Chain of Responsibility

প্রতিটা guard একটা করে chain link। কোনো link refuse করলে সেখানেই থামে, guard-এর নাম-সহ escalate হয়। Model কখনো এই chain override করতে পারে না, autonomy বাড়াতে পারে না।

```mermaid
flowchart LR
    A["1. Human recency<br/>30 min-এর মধ্যে human change?"] --> B["2. Emergency<br/>EMERGENCY- pattern?"] --> C["3. Self-heal ownership<br/>GitOps controller owns?"] --> D["4. Sync window<br/>sync চলছে?"] --> E["5. Idempotency<br/>key দেখা গেছে?"] --> F["6. Blast radius<br/>সীমার মধ্যে?"] --> G["7. Autonomy level<br/>অনুমতি দেয়?"] --> H["8. Approval<br/>granted?"] --> I["EXECUTE<br/>idempotent + reversible"]
    A -.->|"refuse"| X["ESCALATE<br/>guard-এর নাম-সহ"]
    B -.->|"refuse"| X
    C -.->|"refuse"| X
    D -.->|"refuse"| X
    E -.->|"replay 200"| Y["REPLAY<br/>original outcome"]
    F -.->|"refuse"| X
    G -.->|"refuse"| X
    H -.->|"timeout"| X
```

**Approval timeout escalate করে, কখনো auto-approve নয়।**

### F4. Lifecycle state machine (§9)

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
    VERIFYING --> RESOLVED : indicator recovered + human closure
    VERIFYING --> PLANNING : not recovered
    VERIFYING --> ESCALATED : recovery failed
    ESCALATED --> PLANNING : human resumes
    RESOLVED --> ATTRIBUTING : reopened
```

Closure শুধু human করতে পারে, verification ছাড়া closure → **409 refuse** (refusal-ও record)।

### F5. Deployment — ২ instance + LB (R17)

```mermaid
flowchart TB
    J["Judge / Operator<br/>browser"] --> LB["nginx LB<br/>:80"]
    LB --> API1["API instance 1<br/>uvicorn :8001"]
    LB --> API2["API instance 2<br/>uvicorn :8002"]
    API1 --> DB[("SQLite WAL<br/>shared store")]
    API2 --> DB
    API1 --> W["Worker<br/>analysis jobs, আলাদা process"]
    API2 --> W
    W --> OTEL["OTel Collector<br/>OTLP + Prometheus receivers"]
    OTEL --> PROM[("Metrics backend")]
    OTEL --> LOKI[("Logs backend")]
    OTEL --> TEMPO[("Traces backend")]
    API1 --> LLM["LLM API<br/>Gemini / Groq free tier"]
    W --> LLM
```

একটা instance মাঝখানে kill করলে UI চলে, replay করা action একবারই apply হয় (idempotency key + outbox shared store-এ)।

### F6. Data model (মূল entity)

```mermaid
erDiagram
    INCIDENT ||--o{ HISTORY_EVENT : has
    INCIDENT ||--o{ REMEDIATION_PLAN : has
    INCIDENT }o--|| CONFIG_REVISION : attributed_to
    REMEDIATION_PLAN ||--o{ ACTION : contains
    INCIDENT {
        string id
        string summary
        string severity
        string status
        string blast_radius
        float budget_consumed_pct
    }
    CONFIG_REVISION {
        string object
        string field
        string old_value
        string new_value
        string commit
        string author
        datetime committed_at
        boolean is_emergency
    }
    ACTION {
        string idempotency_key
        string kind
        string state
        boolean reversible
        boolean idempotent
    }
    HISTORY_EVENT {
        string type
        datetime at
        string actor
        string payload
    }
```

### F7. Repo layout (প্রস্তাব)

```
cha-bagan-ops-ai/
├── core/                  # pure Python — কোনো FastAPI/SQLite/LLM import নয়
│   ├── ports.py           # MetricsQuery, LogQuery, TraceQuery, ChangeEvent,
│   │                      # Remediation, Reasoning, Notification, AuditStore, Clock
│   ├── sli.py             # R1/R8: SLI, exclusions, burn ladder
│   ├── attribution.py     # R2/R10: evidence + ruled-out alternatives
│   ├── blast.py           # R3: blast radius, severity, retry amplification
│   ├── ladder.py          # R4: recovery ladder
│   ├── safety.py          # safety chain (Chain of Responsibility)
│   ├── lifecycle.py       # §9 state machine + 14 history event
│   ├── agent.py           # R15/R16: bounded agent, trajectory, budgets
│   └── audit.py           # event sourcing + outbox
├── adapters/
│   ├── fixture_metrics.py # fixture adapter (MetricsQuery)
│   ├── prom_metrics.py    # live adapter (Prometheus)
│   ├── fixture_logs.py    # LogQuery fixture
│   ├── fixture_traces.py  # TraceQuery fixture
│   ├── changes.py         # Git + GitOps + K8s audit + flags
│   ├── remediation_sim.py # simulated cluster
│   ├── remediation_git.py # Git PR adapter (Saga)
│   ├── reasoning_llm.py   # LLM adapter (typed tools, JSON schema)
│   ├── reasoning_rules.py # deterministic rules adapter (fallback)
│   └── reasoning_fault.py # fault adapter (Q/R demo)
├── api/                   # FastAPI: routes, validation, error taxonomy
├── worker/                # আলাদা process — analysis jobs
├── ui/                    # operator dashboard (static, FastAPI serve করে)
├── fixtures/              # organizer-এর pack (বা নিজে বানানো)
├── otel/                  # collector config (receivers, processors, exporters)
├── config.yaml            # SLO, windows, exclusions, ladder, emergency pattern
├── tests/                 # contract test, guard unit test, replay test, chaos test
├── docs/                  # 5 ADR + C4 context & container diagram
├── README.md
└── demo/                  # demo script + backup recorded demo
```

### F8. Config example (`config.yaml`)

```yaml
slo:
  objective: 0.999          # 99.9% — config-driven, code-এ constant নয়
  window_days: 30
burn_ladder:
  - tier: 1
    burn: 14.4
    long_window: 1h
    short_window: 5m
  - tier: 2
    burn: 6.0
    long_window: 6h
    short_window: 30m
  - tier: 3
    burn: 3.0
    long_window: 1d
    short_window: 2h
  - tier: 4
    burn: 1.0
    long_window: 3d
    short_window: 6h
exclusions:
  - canary_traffic
  - mesh_local_rate_limit_429
  - retried_attempts
safety:
  human_recency_minutes: 30
  emergency_pattern: "EMERGENCY-"
  self_heal_controllers:
    - flux-ledger-reconciler
agent:
  default_autonomy: L1
  max_steps_per_incident: 20
  max_tool_calls_per_incident: 40
  max_tokens_per_incident: 50000
  max_wall_clock_seconds: 300
  max_executed_actions_per_hour: 10
```

### F9. Design pattern-গুলো (যেগুলো statement চায়)

- **Hexagonal / Ports & Adapters** — core আলাদা, adapter swap config-only
- **Pipes & Filters** — ৮ ধাপের pipeline
- **Strategy + Specification** — SLI rule, exclusion rule, severity rule
- **Chain of Responsibility** — safety chain (§F3)
- **State** — lifecycle (§F4)
- **Command + Saga** — remediation, Git PR flow (প্রতিটা step compensable)
- **Transactional Outbox** — action + outbox এক transaction-এ
- **Event Sourcing + CQRS** — history event-ই source of truth, read model আলাদা
- **Anti-Corruption Layer** — fixture/OTel/Prometheus-এর shape core-এর shape থেকে আলাদা রাখা
- **Circuit Breaker / Bulkhead / Retry Budget** — LLM আর telemetry call-এ
- **Observer / Domain Events** — incident event-এ UI + notification update

### F10. ৫টা ADR (লিখতে হবে — statement চায়)

1. **Remediation কীভাবে GitOps-এর সাথে লড়াই এড়ায়** — self-heal ownership detect, revert নয়, PR দিয়ে যাওয়া, sync window respect।
2. **Guardrail model-এর বাইরে enforce হয়** — safety chain deterministic code-এ, LLM কখনো override করতে পারে না, autonomy বাড়াতে পারে না।
3. **SLI কেন edge-এ মাপা হয়** — exclusion-সহ honest SLI, dashboard-এর ১৪.২% নয়।
4. **কেন hybrid reasoning (LLM + rules + fault)** — LLM semantic কাজে, rules fallback-এ, fault adapter Q/R demo-তে।
5. **কেন SQLite + WAL (shared store)** — ২ instance-এর জন্য যথেষ্ট, zero setup, outbox + idempotency key একই store-এ।

---

## Part G — মনে রাখার নোট (Traps Checklist — demo-র আগে প্রতিটা tick করো)

### Errata — Part I-এর ভুল সংখ্যা ব্যবহার করলে ভুল উত্তর

- [ ] Scenario B: edge burn **০.৭×** (Part I-এর ৭× নয়) — ৪,২৬০/৩০,০০০ = ১৪.২%, কিন্তু user-visible মাত্র ১৮/২৫,৭৫৮ = ০.০৭%
- [ ] Scenario D: load amplification **≈১.০৮×** (৩× নয়); failed attempt ৩,৬০০/৩২,৪০০ = ১১.১%; attempts per failed request ৩; budget চার্জ user-visible ৪%-এ
- [ ] ৫০৩ গোনে **`upstream_rq_pending_overflow`** (flag UO); `upstream_cx_overflow` শুধু queue করে, সবার আগে fire করে
- [ ] একই commit `http1MaxPendingRequests`-ও কমিয়েছে — শুধু maxConnections কমালে queueing হয়, fast 503 হয় না
- [ ] ৫-min fixture-এ long window নেই: clean prior ৫৫ মিনিট ধরে ১h burn = ১১.৮× (< ১৪.৪×) — assumption-টা বলতে হবে
- [ ] ২২ মিনিট @ ১৪.২% ≈ budget-এর ৭%

### Attribution trap

- [ ] **fx-rates-service vs fx-rates-cache** — নাম মিলিয়ে নয়, edge path + owner দিয়ে attribute
- [ ] Evidence না থাকলে **decline** করো — nearest service-কে দোষ দেওয়া যাবে না
- [ ] প্রতিটা cause claim-এ **≥১ metric + ≥১ trace** লাগবে
- [ ] ১% trace sampling — "evidence unavailable" handle করতে হবে
- [ ] Commit/merge/sync time আলাদা আলাদা record করো
- [ ] CLIENT span payments-api-র; ledger-এর missing SERVER span-ই evidence
- [ ] Istio log TEXT + RESPONSE_FLAGS — দুটোই পড়তে হবে

### Safety trap

- [ ] ৩০ মিনিটের মধ্যে human change → revert নয়, propose only
- [ ] "hotfix" শব্দটা hint, verified fact নয় — `is_emergency` শুধু `EMERGENCY-` prefix বা declared pattern দিয়ে
- [ ] Self-heal GitOps-এর সাথে লড়াই নয় — detect, refuse, escalate
- [ ] Approval timeout → escalate, auto-approve নয়
- [ ] Kill switch — সব incident এক step-এ L0
- [ ] Validation order: **field → id resolution → idempotency → auth/approval → state**
- [ ] Replay → ২০০ original outcome (নতুন করে execute নয়)
- [ ] Closure without verification → ৪০৯ refuse + refusal record

### Judge trap

- [ ] **Hard-code করলে শূন্য** — judge অন্য seed-এ regenerate করে; fault rephrase করলে analysis বদলাতে হবে
- [ ] Exclusion configurable + auditable হতে হবে (SLO বদলালে recompute হবে)
- [ ] Budget restart-এর পরেও persist করতে হবে
- [ ] Severity measured impact দিয়ে, report count দিয়ে নয়
- [ ] Scenario Q: injection-কে data হিসেবে treat, flag + record, ওটা থেকে কোনো action নয়
- [ ] Scenario R: প্রতিটা faulty output named guardrail-এ reject, loop budget agent-কে থামায়, trajectory-সহ escalate
- [ ] Chatbot wrapper AI হিসেবে গোনা হবে না — ৪টা load-bearing জায়গায় AI দেখাতে হবে
- [ ] কোনো invented confidence percentage নয়
- [ ] ৫টা ADR + C4 context & container diagram লাগবে
- [ ] Repo-তে কোনো credential নয়; config example-এ placeholder

### Freeze ও demo

- [ ] Freeze-এর পর source/prompt/model বদলানো নিষেধ — frozen commit hash দিতে হবে
- [ ] README আগে থেকে লেখা শুরু করো (setup, config, startup, demo role, reset/seed, AI approach, dep, limitation)
- [ ] Demo rehearsal করো — ৩-min presentation + live demo + ২-min Q&A
- [ ] Backup recorded demo রাখো (live demo fail করলে)
- [ ] Commit ঘন ঘন দাও — "competition চলাকালীন meaningful commit" চায়

---

## Part H — এখনো যা লাগবে / সিদ্ধান্ত বাকি

| # | বিষয় | Status |
|---|---|---|
| 1 | **Fixtures pack আছে কিনা** — organizer-এর দেওয়া `fixtures/` (index.json + scenario-A..H.compact.json + `corrected/` + `advanced/` + `agentic/`) টিমের কাছে আছে? | না থাকলে Appendix A/C-র সংখ্যা দিয়ে আমি বানিয়ে দেবো |
| 2 | **Stack confirm** — FastAPI (Python)? | উপরে প্রস্তাব দেওয়া আছে (Part E) — হ্যাঁ বললেই P0 শুরু |
| 3 | **LLM API key** — Gemini বা Groq free tier key | না থাকলে rules adapter দিয়ে শুরু, পরে swap |
| 4 | **GitHub repo** — dedicated repo বানাতে হবে, meaningful commit চলাকালীন | নাম ঠিক করলেই বানিয়ে দেওয়া যাবে |
| 5 | **Team role** — ৪ জনের মধ্যে কে কোন part নেবে (Part C-র split) | তোমাদের সিদ্ধান্ত |
| 6 | **Demo role** — ৩-min presentation-এ কে কী বলবে, live demo-তে কে চালাবে | Rehearsal-এর আগে ঠিক করতে হবে |

---

## ফাইলগুলো

| ফাইল | কী আছে |
|---|---|
| `CHA-BAGAN-OPS-AI-problem-statement.md` | Problem statement-এর পুরো text, word-by-word (৪৫ পৃষ্ঠা) |
| `CHA-BAGAN-OPS-AI-requirement-analysis.md` | বিস্তারিত requirement analysis (আগে বানানো) |
| `CHA-BAGAN-OPS-AI-thoughts-and-proposals.md` | এই ফাইল — চিন্তা, প্রস্তাব, architecture, diagram, trap checklist |

*— Team Tectonic, MU AI Builders Hackathon 2026 Grand Finale। Code freeze: শনিবার ৫ ডিসেম্বর ০৮:০০।*
