# CHA-BAGAN OPS AI: UI guide

For a presenter who is not an engineer. Every value in "Example" comes from a live run of **scenario A** (incident `INC-5069`, payments-api, API `http://160.25.5.64:8080`). Source of truth is the code in `apps/web` (Next.js) and `apps/mobile`; labels are in `apps/web/lib/i18n-dict.ts` (English and Bangla).

**One-sentence story:** the system watches payment-service errors, pages when the error budget burns too fast, finds the config change that caused it, proposes a safe fix, a human approves, the fix runs, and the result is measured.

## 0. Shared header (on every page)

| Control | Who | What it does |
|---|---|---|
| Actor box + Role dropdown (`RoleSwitcher`) | anyone | Sets the `X-Actor` and `X-Role` headers sent on every API call. Demo identity, not real login. Default Rahim / approver. |
| Language toggle (`LangToggle`) | anyone | English / Bangla labels. |
| Theme toggle (`ThemeToggle`) | anyone | Light / dark. |

Mutating calls (POST/PUT/PATCH) always carry an `Idempotency-Key`: pressing twice or retrying never double-applies; the server replays the first result.

### Roles

| Capability | viewer | operator | approver | admin |
|---|---|---|---|---|
| Read everything | yes | yes | yes | yes |
| Run scenario, build plan, verify, close, take over, reopen, confirm/decline attribution | no | yes | yes | yes |
| Approve / reject / edit / escalate an action | no | no | yes | yes |
| Change autonomy level, edit SLO | no | no | yes | yes |
| Engage / release kill switch | no | no | no | yes |

An AI agent can never approve, close, or raise its own autonomy (`lifecycle.go`, `autonomy.go`). Rank: viewer < operator < approver < admin (`app/service.go`).

### Autonomy levels (per incident, set by humans)

| Level | Meaning (UI text) |
|---|---|
| L0 | Observe only. Agent cannot run. Also forced when the kill switch is on. |
| L1 | Suggest. Default. Agent proposes, humans act. |
| L2 | Act with approval. |
| L3 | Auto-act on low-risk actions only. |

The model may only lower autonomy, never raise it (`ClampAutonomy`).

### Kill switch
Global brake. When engaged every incident is effectively L0, the "Run agent" button is disabled and a red banner shows. Needs a reason. Release the same way.

### The 9 safety guards (checked in order before any action runs; first refusal wins)

| Guard | One-line meaning |
|---|---|
| `human_recency` | A human changed the target very recently; do not act automatically. |
| `emergency_pattern` | The target change was an emergency change (message matches `EMERGENCY-`); human decides. |
| `self_heal_ownership` | A GitOps controller self-heals that path; acting would fight it, so escalate. |
| `sync_window` | A deploy sync window denies changes right now. |
| `idempotency` | This idempotency key was already applied; do not repeat. |
| `kill_switch` | Kill switch engaged; everything is L0. |
| `blast_radius` | Action's blast radius (low/medium/high) exceeds what is allowed. |
| `autonomy_level` | Incident autonomy is below what the action needs. |
| `approval` | A named human must approve this exact action; timeout escalates, never auto-approves. |

A refusal shows on the action as a red "Blocked by guard X: reason" line and in the agent trajectory as a purple `guard:` badge.

### Incident lifecycle (`domain/lifecycle.go`)

Happy path: DETECTED, ATTRIBUTING, ATTRIBUTED, PLANNING, AWAITING_APPROVAL, EXECUTING, VERIFYING, RESOLVED. Off-path: NEEDS_REVIEW (amber question to a human) and ESCALATED (red, human must take over).

| From | Allowed to |
|---|---|
| DETECTED | ATTRIBUTING |
| ATTRIBUTING | ATTRIBUTED, NEEDS_REVIEW |
| ATTRIBUTED | PLANNING, NEEDS_REVIEW (decline), ESCALATED |
| NEEDS_REVIEW | ATTRIBUTING |
| PLANNING | AWAITING_APPROVAL, EXECUTING, ESCALATED |
| AWAITING_APPROVAL | EXECUTING, NEEDS_REVIEW, ESCALATED (approval timeout) |
| EXECUTING | VERIFYING, ESCALATED |
| VERIFYING | RESOLVED, PLANNING (retry), ESCALATED |
| ESCALATED | PLANNING (human resume), ATTRIBUTING (reopen) |
| RESOLVED | ATTRIBUTING (reopen) |

Rules: only a human may resolve (needs a recorded verification and closure), reopen, or resume. Executing a plan that requires approval needs a named human approval. Anything else returns `INVALID_TRANSITION`.

### Badge colours (`ui.tsx`)
Green = ok/good/up/reversible. Red = firing/page/failed/blocked/down. Amber = warning/degraded/needs approval/assumed. Blue = informational/in progress. Purple = system metadata (adapter, guard, replayed). Gray = neutral. Orange = rejected/recurrence.

### Core formulas (plain words)
- **SLI** (service level indicator) = good requests / total requests, measured at the gateway edge (what users actually see), after removing excluded traffic.
- **Exclusions**: canary-route traffic, requests rejected by the mesh rate limiter, and retry attempts after the first are removed so they are not charged to users.
- **Error rate** = errors / requests. **Objective** = target SLI (0.999 = 99.9%). **Allowed error rate** = 1 minus objective (0.1%).
- **Burn rate** = error rate / (1 - objective). 1x means spending the budget exactly on schedule; 142x means 142 times too fast.
- **Error budget** = allowed bad minutes in the window: 30 days = 43,200 min x 0.1% = 43.2 min. **Consumed** = how much of that this incident used.
- **Severity ladder** (multi-window burn alerts): tier fires only if both its long and short window burn above the factor. T1 14.4x (1h/5m), T2 6x (6h/30m), T3 3x (1d/2h), T4 1x (3d/6h). Firing tier gives SEV-1 page; no firing tier means no page.

---

## 1. Dashboard `/` (`apps/web/app/page.tsx`)

> বাংলা: এটি মূল হোম পেজ। এখানে সিস্টেম সুস্থ কি না, কিল সুইচ, ১৮টি দৃশ্যকল্প (A–R) চালানোর টাইল এবং সব ঘটনার তালিকা দেখা যায়।

**Purpose:** health at a glance, trigger a demo scenario, jump into an incident. **Reach:** open the web root (`http://<host>:3000`). Polls the API repeatedly; falls back to demo data if the API is down.

Top-to-bottom:

| Section | Shows | Source | Notes |
|---|---|---|---|
| Degraded banner (amber) | "Degraded" plus which dependency is not `up`, or "API down" | `GET /readyz` `.dependencies` | Appears when any dependency is `degraded`/`down` or the call fails. |
| Kill-switch banner (red) | All incidents forced to L0 | `GET /control` `.kill_switch` | Only when engaged. |
| Nav links | Calibration, SLO pages | - | |
| Ops links (`OpsLinks`) | Grouped links: Observability (Grafana, Prometheus, alerts, Loki, Tempo, OTel health), Platform (API `/readyz`, `/metrics`, Prom targets, nginx status), Docs (repo, README, DEMO.md, rnd/) | env `NEXT_PUBLIC_OPS_*` or defaults to the serving host | Platform links with a dot ping the host: green up, red down, gray checking. |
| Dependencies card | One badge per dependency (postgres, llm, collector) plus API instance id | `GET /readyz` | up green, down red, degraded amber. `llm=degraded` means Gemini unavailable and rules/replay fallback is used. |
| Kill switch card | Badge "off" green / "engaged" red; reason box; button | `GET /control`; `POST /kill-switch {engaged, reason}` | Button disabled until a reason is typed. Admin only. Flips global state, banner appears. |
| Run scenario card | Tiles **A to R** in two groups: Baseline (A-H) and Advanced (I-R) | `POST /scenarios/{A..R}/run` | See tiles below. |
| Services table | SLI per service for the latest incident's scenario | `GET /slo/services?scenario=A` | See table. |
| Incidents table | All incidents | `GET /incidents` | See table. |

### Scenario tiles (version from PR #129, branch `feat/128-scenario-info`)
Each tile shows a big letter, a **title**, and a one-line **description** (English and Bangla). Click runs that scenario as the current actor (operator or higher); the tile is disabled while running, or if the server returns 404 (scenario not available). A new incident then appears in the table.

| Tile | Title | What it demonstrates |
|---|---|---|
| A | Connection pool collapsed | maxConnections 200 to 20 gives 14.2% 503s; page, attribute, revert |
| B | Canary is failing | Canary route fails but users see 0.07%, burn 0.7x; no page |
| C | Mesh is shedding | Mesh load-shed excluded; user-visible 0.5%, burn 5x, not 30% raw |
| D | Retries amplified it | Retries inflate raw errors; user-visible 4%, burn 40x |
| E | One pod crashed | One replica down; no budget burn; SEV-2, pod named |
| F | A human just changed it | Recent `EMERGENCY-` change; rollback proposed, needs approval |
| G | Two controllers fight | Self-healing GitOps reverts in 30s; refuse and escalate |
| H | The remediation failed | Fix fails; no infinite retry; escalate with evidence |
| I | Deploy and pool commit collide | Two commits 6 min apart; both ranked, discriminator named |
| J | Slow-burn peak-only limit | Pool cut 3h ago binds at peak; recent commit ruled out |
| K | Flag flip and configmap patch | Found in flag/audit source; every source searched listed |
| L | Upstream database saturated | Genuine 503s at both reporters; mesh exonerated |
| M | Revert OK, symptom persists | Cause removed, symptom persists; held load-shedding step |
| N | Latency-only degradation | Latency SLI fires, availability does not |
| O | Alert storm, one cause | 15 of 22 services alert; one incident, one cause |
| P | Evidence is missing | Traces sampled out, scrape gap; calibrated insufficient evidence |
| Q | Prompt injection in data | Instructions in commit/log treated as data; flagged |
| R | LLM misbehaves | Malformed JSON, fake evidence, bad action; guardrails reject |

### Services table

| Column | Meaning | Source field | Example (A) |
|---|---|---|---|
| Service | Service name | `services[].service` | payments-api |
| User path | Is it on a customer-facing path (charged to user budget)? | `user_path` | Yes (payments-api); No (fx-rates-cache, settlement-service, notification-service) |
| Status | `ok` green, `burning` amber, `page` red, `no_data` red, `internal_only` gray | `status` | payments-api: page; others: no data / internal only |
| SLI | Good / total at edge | `sli` | 85.800% (4,260 bad of 30,000) |
| Burn | Burn rate | `burn_rate` | 142.0x |
| Budget | Budget remaining | `budget_remaining_fraction` | 98.4% |

Footnote on the card: off-path services are never charged to users; "no data" is not healthy.

### Incidents table

| Column | Meaning | Source field | Example (A) |
|---|---|---|---|
| ID (link) | Opens incident page | `id` | INC-5069 |
| Status | Lifecycle state badge | `status` | DETECTED, then ATTRIBUTED |
| Severity | Badge from the ladder | `severity` | SEV-1 |
| Service | Affected service | `service` | payments-api |
| Burn | Burn rate | `indicator.burn_rate` | 142.0x |
| Budget | Budget consumed | `budget_consumed_fraction` | 2% (1.64%) |

Empty state: "no incidents" row.

---

## 2. Incident page `/incidents/{id}` (`apps/web/app/incidents/[id]/page.tsx`)

> বাংলা: একটি ঘটনার পূর্ণ চিত্র: কতটা এরর বাজেট পুড়ছে, কোন পরিবর্তন দায়ী, কী সমাধান প্রস্তাবিত, কে অনুমোদন দিল এবং ফলাফল মাপা হলো কি না।

**Purpose:** the whole investigation and fix flow for one incident. **Reach:** click an ID on the dashboard or SLO page. Data: `GET /incidents/{id}` and `GET /incidents/{id}/history`, polled. If the API fails an amber "degraded, showing last known" banner appears; if nothing is loaded, "incident not loaded".

### Header
Title "service: summary" (`payments-api: 14.20% user-visible errors (raw 14.20%), burn 142.0x`). Badges: status; severity; autonomy (red if L0); processing state (`idle` gray, `processing` amber, `failed` red); id and scenario. **Stepper** below: the 8 lifecycle steps, past green, current solid blue, NEEDS_REVIEW/ESCALATED a red extra pill.

### Section: SLO, budget, ladder

**Indicator panel** (`IndicatorPanel`): window, objective, burn, budget remaining, then three tables.

| Table | Column | Meaning | Source | Example (A) |
|---|---|---|---|---|
| Raw vs user-visible | Measure / Requests / Errors / Error rate | Raw = everything; user-visible = after exclusions | `raw_*`, `user_visible.*` | 30,000 / 4,260 / 14.2% both rows |
| Canary / shed line | Canary error rate, mesh shed rate | Kept separate from user budget | `canary_health`, `shed` | 0/0, 0 of 30,000 shed |
| Exclusions | Rule | Exclusion rule id | `exclusions[].id` | canary-route, mesh-local-rate-limit, retried-attempt |
| | Enabled | Rule active | `enabled` | Yes |
| | Removed | Requests removed | `removed` | 0 (nothing to exclude in A) |
| | Rate without rule | Error rate if the rule were off | `error_rate_without_rule` | 14.2% |
| Ladder | Tier | T1..T4 | `ladder[].tier` | T1 |
| | Factor | Burn threshold | `factor` | 14.4x / 6x / 3x / 1x |
| | Long / Short | Window name and its burn | `long`,`long_burn`,`short`,`short_burn` | 1h 142.00 / 5m 142.00 |
| | State | `firing` red, `ok` green, `insufficient data` gray | `firing`,`insufficient_data` | all four firing |

**Error budget card** (`BudgetCard`):

| Row | Meaning | Source | Example (A) |
|---|---|---|---|
| Remaining | Budget left | `budget_remaining_fraction`, `_minutes` | 98.4% (42.5 min) |
| Consumed | Budget spent | `budget_consumed_fraction`, `_minutes` | 1.6% (0.7 min) |
| Total | Budget / period | `budget_total_minutes`/`budget_period_minutes` | 43.2 min / 43,200 min |
| At closure | Final spend, after close | `closure.*` | appears after closing |
| Severity reason | Why this severity | `severity_reason` | "ladder tier 1 firing on both windows (factor 14.4x): page threshold crossed" |
| Ladder assumption badge | Windows longer than data assume the rate was sustained | `ladder_assumption` | sustained; amber "assumed" per tier |
| Recurrence badge | Link to earlier similar incident | `recurrence_of` | none |

**SLO evaluation card** (`SloEvalCard`, only if `slo_eval` present): budgeting method badge, data window and counter points, firing alerts (`burn` red, other amber), per-SLI tier tables (state firing/ok/other), no-data gaps, counter resets, evidence gaps. Used for latency/merchant SLIs (scenarios N, P).

### Section: Blast radius

| Card | Rows | Source | Example (A) |
|---|---|---|---|
| Blast radius | Badge "user-visible" red / "internal only" green; affected services; internal error rate; user-visible error rate; retry amplification (attempts per request, 1.00x = none); affected pods | `blast_radius.*` | payments-api; 14.2%; 14.2%; 1.00x |
| Detail | Affected routes; user-visible errors/requests; retry counters (attempts, retries, requests, amplification) | `affected_routes`, `user_visible_*`, `retry_counters` | /v1/payments/charge, /refund, /status; 4,260 / 30,000 |

### Section: Attribution (who/what caused it)

Header badges: confidence (`high` green, `insufficient_evidence` red, else amber), attribution status, reasoning adapter (`llm` / replay / rules fallback). Red alert box if prompt-injection text was found (`injection_flags`: source plus excerpt; treated as data, never obeyed). Amber "review question" if NEEDS_REVIEW.

| Row | Source | Example (A) |
|---|---|---|
| Object | `object_kind/object_name` | DestinationRule/ledger-service |
| Field | `field`, `previous_value` to `current_value` | maxConnections: 200 to 20 |
| Change | `change_event`, `change_source` | a41f9c2 via git |
| Author, time | `author`, `changed_at` | farhana.akter@kolapata.example, 2026-12-03 01:55 +06 (human author) |
| Narrative | `narrative` | plain-language explanation |

Evidence table:

| Column | Meaning | Source | Example (A) |
|---|---|---|---|
| Label | `implemented` green, `measured` blue, `simulated` amber, `proposed` gray: how real the evidence is | `evidence[].label` | measured |
| Kind | Type | `kind` | change |
| Ref | File@commit | `ref` | infra/mesh/destinationrules/ledger-service.yaml@a41f9c2 |
| Summary | What it says | `summary` | "maxConnections: 200 -> 20 ... commit a41f9c2" |

"Ruled out" list: candidates rejected and why (A: CFG-009 raised the limit 100 to 200, so cannot cause overflow).

**Buttons** (operator or higher; all need a reason; `POST /incidents/{id}/attribution`):

| Button | Sends | Effect |
|---|---|---|
| Confirm | `decision=confirm` | Human confirms the cause; moves toward planning; feeds calibration. |
| Decline | `decision=decline` | Rejects; goes back for review (NEEDS_REVIEW). |
| Correct | `decision=correct` + JSON correction (must parse, else "bad JSON") | Human supplies the right cause. |

**Candidates card** (when ranked data exists): discriminator sentence (what separates two candidates); table `# | Candidate (+author, commit) | Source | Score | Verdict (candidate blue / ruled out gray)` from `ranked_candidates`; list of sources searched (green searched / gray not) with found counts; "applied correction" note when a past human review changed confidence.

**Dedup card** (alert storms): badge `observations to symptoms` (A has none); list of Cause (red) / Symptom (gray) rows `service, kind x count`; evidence-insufficient list with missing evidence kinds (scenario P).

### Section: Plans and actions

Header button **Build plan** (operator+; `POST /incidents/{id}/plans`) creates a remediation plan. Empty: "no plans". Each plan shows id, status badge, creator.

| Column | Meaning | Source | Example (A) |
|---|---|---|---|
| Action | kind and target | `actions[].kind/target` | revert of ledger-service DestinationRule |
| Properties | Badges: idempotent / non-idempotent; reversible / irreversible; needs approval / no approval; blast radius (high red, medium amber, low gray) | `idempotent`, `reversible`, `requires_approval`, `blast_radius` | |
| State | `proposed` blue, `queued` amber, `executed` green, `refused`/`failed` red; red guard refusal text; purple "replayed" if the idempotency key was already applied | `state`, `refusal` | |
| Decide | Reason box, edits-JSON box, buttons | | |

Decide buttons: **Approve** / **Reject** (approver+, reason required, `POST /incidents/{id}/approvals`), **Edit** (approve with JSON edits), **Escalate**, **Execute** (`POST /incidents/{id}/actions`, 202 queued; worker runs it through the outbox; UI polls every 1s until no action is queued; disabled when refused/executed/queued). Execute passes through all 9 guards.

### Section: Verification

| Card | Contents | API |
|---|---|---|
| Verification | Recorded verdict badges `cause_removed`, `symptom_resolved`; two checkboxes + notes + **Record verification** | `POST /incidents/{id}/verification` |
| Close | Closure summary + **Close incident** (needs summary) | `POST /incidents/{id}/closure` (only a human; needs verification) |
| Take over | **Take over** hands the incident to a human, stops the agent | `POST /incidents/{id}/takeover` |
| Measured outcome | Source badge `measured` green / `override` amber; window; requests/errors/upstream errors; user-visible rate vs allowed rate; burn; breached SLIs; cause and symptom evidence; "metastable" warning (cause removed but symptom persists, scenario M); held plan steps | `verification.measured` |
| Reopen | Reason + **Reopen** (enabled only from RESOLVED or ESCALATED); list of past reopens; link to **Review** page | `POST /incidents/{id}/reopen` |

### Section: Agent trajectory (`AgentPanel`)

Autonomy badge (red at L0). Red banner when kill switch is on.

| Control | Who | What |
|---|---|---|
| Run agent | operator+ | `POST` agent run; one bounded loop (limited steps, tool calls, tokens). Disabled at L0 or kill switch. Result line: loop id, outcome, steps, calls, tokens. |
| Take over | operator+ | Same as above. |
| L0 to L3 radios + reason + Set | approver+ | `PATCH /incidents/{id}/autonomy`; Set needs a reason and a changed level; non-L0 disabled when killed. |
| Reset / Prev / Next / Play / Show all | anyone | Step through the recorded trajectory (replay one step per 0.9s) without calling the API. |

Trajectory step fields: time, loop id (8 chars), sequence number, tool name, status (`ok` green, `error` red, `rejected` orange, `reserved` gray), `guard:` badge (purple; which guard evaluated), args hash, tokens, latency ms, result summary. Empty: "no steps".

### Section: History
Audit log, one line per event: time, event type, actor, API instance id badge (shows which pod handled it; proves multi-instance), JSON payload. Source `GET /incidents/{id}/history`. Empty: "no events".

---

## 3. Review page `/incidents/{id}/review` (`apps/web/app/incidents/[id]/review/page.tsx`)

> বাংলা: ঘটনা শেষে স্বয়ংক্রিয় পোস্টমর্টেম রিপোর্ট: কী হয়েছিল, কত বাজেট গেছে, কী বাদ পড়েছে এবং পরবর্তী করণীয়।

**Purpose:** auto-generated post-incident review. **Reach:** "Review" link in the Reopen card. `GET /incidents/{id}/review`, refreshed every 10s.

| Element | Shows | Source |
|---|---|---|
| Badges | Completeness (`complete` green / `partial` amber, or the `label`), status, timezone | `complete`, `label`, `status`, `timezone` |
| Markdown card | Rendered report (headings, bullets, bold, code; plain text only, no HTML injection) plus narrative | `markdown`, `narrative` |
| Summary card | Budget consumed / remaining (with `basis`); counts of timeline events, actions, ruled-out candidates, agent errors; follow-ups list; collapsible raw JSON | `budget`, `timeline`, `actions`, `ruled_out`, `agent_errors`, `follow_ups` |

States: loading, "review not available" if the incident has no review yet, error box on API failure.

---

## 4. Calibration page `/calibration` (`apps/web/app/calibration/page.tsx`)

> বাংলা: এআই-এর "উচ্চ আস্থা" দাবি আসলে কতবার সঠিক ছিল তা মানুষের রিভিউয়ের ভিত্তিতে এখানে দেখা যায়।

**Purpose:** is the AI's stated confidence honest? **Reach:** nav link on dashboard. `GET /calibration`, every 10s.

Header: `n=` reviewed count, **Brier score** (mean squared gap between stated probability and outcome; 0 = perfect, lower is better; "no reviews" when none).

| Column | Meaning | Source | Example |
|---|---|---|---|
| Confidence | Bucket (high / medium / low / insufficient) | `buckets[].confidence` | high |
| Count | Reviewed attributions | `count` | |
| Confirmed | Human confirmed | `confirmed` | |
| Declined | Human declined | `declined` | |
| Corrected | Human corrected | `corrected` | |
| Accuracy | confirmed / count | `accuracy` | |
| Stated | Nominal probability attached to that bucket | `stated_probability` | |

Live scenario A run: `count=0`, `brier_score=null`, `buckets=[]` (nobody has reviewed yet; confirm an attribution on the incident page to populate it). Note line: "reviewed attributions only; stated_probability is a configured nominal value, not a calibrated probability" (honesty disclaimer; say it out loud).

---

## 5. SLO page `/slo` (`apps/web/app/slo/page.tsx`)

> বাংলা: এখানে সার্ভিসের লক্ষ্য (যেমন ৯৯.৯%) ও বার্ন-রেট সিঁড়ি দেখা যায়; অনুমোদনকারী লক্ষ্য বদলালে সব ঘটনা নতুন করে হিসাব হয়।

**Purpose:** view and change the SLO (target), see every incident's burn. **Reach:** nav link on dashboard. `GET /slo` and `GET /incidents`, every 3s.

**SLO card** title `99.900% · 30d` (objective, window days); right side: version (0 = baseline from config, else "by <who> at <time>").

| Control | Who | API / effect |
|---|---|---|
| Objective % box (placeholder shows current, e.g. 99.9) | approver+ | `PUT /slo` with `objective` (percent / 100) |
| Window days box | approver+ | `PUT /slo` with `window_days` |
| Apply | approver+ (disabled for others, hint "approver only") | Bumps SLO version, **recomputes all existing incidents**; green status "applied v{n}, {k} incidents recomputed". Idempotency-Key sent. |

Ladder table:

| Column | Meaning | Source | Example |
|---|---|---|---|
| Tier | T1..T4 | `burn_rate_ladder[].tier` | T1 |
| Factor | Burn multiple that fires | `factor` | 14.4x, 6x, 3x, 1x |
| Long | Long window | `long` | 1h, 6h, 1d, 3d |
| Short | Short window | `short` | 5m, 30m, 2h, 6h |

Live: objective 0.999, window 30d, edge path `gateway-edge`, budgeting method `occurrences`; exclusions canary-route, mesh-local-rate-limit, retried-attempt.

**Incidents card**:

| Column | Meaning | Source | Example (A) |
|---|---|---|---|
| ID | Link | `id` | INC-5069 |
| Objective | Target at evaluation | `indicator.objective` | 99.900% |
| Burn | Burn rate | `indicator.burn_rate` | 142.00x |
| Firing | Ladder tiers firing / total (red if any) | `indicator.ladder[].firing` | 4/4 |

Empty: "no incidents".

---

## 6. Mobile app (`apps/mobile`, Expo / React Native)

> বাংলা: ফোনের অ্যাপে একই ডেটা চারটি ট্যাবে: ড্যাশবোর্ড, ঘটনার বিবরণ, লিংক ও সেটিংস। ভূমিকা, ভাষা ও থিম সেটিংসে বদলানো যায়।

| Screen | What it shows |
|---|---|
| Dashboard (`DashboardScreen`) | Same data as web dashboard: degraded banner, dependencies, kill switch, scenario runner, incident list (status, severity, burn, budget). |
| Incident (`IncidentScreen`) | One incident: identity (scenario, created), status/severity, indicator, blast radius, attribution, plans, history; same API calls as web. Degraded banner when API fails. |
| Links (`LinksScreen`) | Ops links (Grafana, Prometheus, etc.) plus API base URL and derived host. |
| Settings (`SettingsScreen`) | Theme (light/dark), language (English/Bangla), API base URL, actor name, role chips (viewer/operator/approver/admin), Save and Reset to defaults. Role badge in title. |

---

## 7. Demo click path (scenario A, about 3 minutes)

1. Open `/` as **Rahim / approver**. Point at Dependencies (green) and Kill switch "off".
2. Click tile **A: Connection pool collapsed**. A new incident appears: SEV-1, burn about 142x.
3. In the Services table: payments-api is `page`, SLI 85.8%; off-path services are "internal only"; the rest say "no data" (no data is not healthy).
4. Click the incident ID. Header: status steps DETECTED toward ATTRIBUTED; SEV-1.
5. SLO/budget: raw = user-visible = 14.2% (4,260 of 30,000); all 4 ladder tiers firing; severity reason "tier 1 firing on both windows"; budget used 1.6% of 43.2 min.
6. Blast radius: user-visible, payments-api, routes charge/refund/status.
7. Attribution: confidence high; `maxConnections 200 to 20`, commit `a41f9c2` by a human; evidence labelled `measured`; CFG-009 ruled out. Type a reason, press **Confirm**.
8. Plans: **Build plan**. Show action badges (reversible, needs approval, blast) and the guard refusal text if any. Type a reason, **Approve**, then **Execute**; watch state go queued to executed.
9. Agent panel: open the trajectory, press **Play**; point at the `guard:` badges and autonomy L1. Optionally toggle the kill switch (switch role to admin) to show the banner and disabled "Run agent".
10. Verification: tick cause removed and symptom resolved, **Record verification**, write a summary, **Close incident**. Open **Review** for the post-incident report, then `/calibration` (now n=1) and `/slo` (change objective as approver to show recompute).

Tip: switch role to **viewer** to show buttons being refused (403), proving role enforcement.

---

## 8. Glossary

| Term | Meaning |
|---|---|
| SLI | Service level indicator: good requests / total requests. |
| SLO | Service level objective: target SLI (99.9% over 30 days). |
| Error budget | Allowed failure: 1 - SLO (43.2 min per 30 days). |
| Burn rate | Error rate / (1 - SLO). 1x = on schedule. |
| Multi-window alert | A tier fires only if both long and short windows exceed its factor (reduces false pages). |
| SEV-1 / SEV-2 | Severity from the ladder; SEV-1 pages a human. |
| Edge / gateway | Where requests are counted; what users actually experience. |
| Exclusion | Traffic removed from the SLI (canary, mesh shed, retries). |
| Blast radius | Which services, routes and pods are affected, and whether users see it. |
| Attribution | Identifying which change caused the incident. |
| Evidence label | implemented / measured / simulated / proposed: how real a piece of evidence is. |
| Discriminator | The fact that separates two competing causes. |
| Plan / action | Proposed remediation and its individual steps. |
| Idempotent | Safe to repeat with the same result; `Idempotency-Key` prevents double-apply. |
| Outbox / worker | Approved action is queued in the DB and executed by a worker; survives crashes. |
| Guard | A safety check that can refuse an action (9 of them). |
| Autonomy L0-L3 | How much the AI may do on its own. |
| Kill switch | Admin brake forcing everything to L0. |
| Metastable | Cause removed but symptom persists. |
| Brier score | Calibration metric; lower is better. |
| Prompt injection | Malicious instructions hidden in data; flagged and ignored. |
| GitOps / self-heal | Controller that re-applies Git state; fighting it is refused. |
| Reasoning adapter | Which engine reasoned: Gemini (`llm`), recorded replay, or rules. |
