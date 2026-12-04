# 01 - Problem understanding (the "what do you understand?" answer)

Source: CHA-BAGAN OPS AI problem statement (Part I sections 1-16, Part II sections 17-21). Part II overrides Part I wherever they differ (errata, section 17).

## 30-second answer

Kolapata Pay (fictional Bangladeshi payments platform, 22 services on Kubernetes + service mesh, 8 matter) has all the telemetry it needs but no system that decides **which data is authoritative, which thing is actually broken, and whether it is safe to act**. We build an *incident commander*: it watches telemetry and config history, and when something breaks it works out

1. whether any **user-visible** objective is actually burning (or the dashboard is misleading us),
2. **what** caused it - a named control-plane object, field, old value, new value and the commit that changed it, with evidence (or it declines to say),
3. **what to do about it**, ordered least to most invasive, each action classified (idempotent / reversible / blast radius),
4. whether the platform may do it **alone** or a human (or another controller) owns the outcome,
5. whether the fix **worked** - closing only when the indicator recovered, and closing is a human act.

The motivating story: a GitOps sync at 02:01 drops `DestinationRule/ledger-service` `maxConnections` 200 -> 20. `payments-api` starts returning 503s at 14.2% four minutes later. All six pods are Running and ready. The on-call restarts `payments-api`, then scales it to 12 replicas. Nothing changes. 22 minutes (about 7% of the 30-day budget) are burned before anyone reads the mesh config. The answer was one field in one YAML file.

## Why it is hard: the three distinctions

| # | Naive reading | Correct reading | What goes wrong if confused |
|---|---|---|---|
| 1 | "Error rate is 14.2%, SLO is burning" | The *dashboard* rate is not the *user-visible* rate. SLI is measured at the **edge**, excluding (a) active canary traffic, (b) requests rejected by the mesh local rate limiter, (c) retried attempts of an already-failed request. Burn is judged with a **multi-window ladder** (long AND short window), not one 5-minute window. | Page on a healthy SLO (alert fatigue) or stay silent on a burning one (budget silently drains, release freezes). Scenario B: 14.2% raw is a 0.07% edge rate, burn 0.7x. |
| 2 | "payments-api returns 503, so payments-api is broken" | A 503 on a client span means *this call was rejected*, not that the callee crashed. The mesh has several 503-shaped failure modes (pool overflow UO, host ejection UH, retries exhausted URX, deadline = 504 UT, genuine upstream error) with different owners and fixes. A cause must name **object + field + current + previous value + change event**; a service name alone is not a cause. If evidence cannot support that, **decline and ask for review**. | Restart the wrong thing, burn budget, add load to a connection-starved system. Naming `fx-rates-cache` when it was `fx-rates-service` (near-identical names, different DestinationRules). |
| 3 | "Bad change -> just roll it back" | Rolling back is only safe if the change was not deliberate (an emergency mitigation by a human <30 min ago, or an `EMERGENCY-` commit), the action is idempotent and reversible, and **no other controller will fight us** (a self-healing GitOps controller reverts out-of-band fixes within ~30 s, causing a flap). | Reverting a live mitigation makes the incident worse; flapping destroys the remaining budget; the operator never trusts the platform again. |

## Users and roles (statement section 3, "Who this is for")

| Role | What they need |
|---|---|
| Site reliability engineer on call | One screen: what is burning, what is broken, what to do, what is already handled |
| Platform engineer (mesh + GitOps owner) | Exact object/field/value to change, and proof the change will not fight another controller |
| Service owner of the affected team | Enough evidence to accept or reject an attribution naming their service |
| Engineering manager | Remaining error budget and which incidents consume it |

Our demo identities: header `X-Actor` + `X-Role` in `viewer | operator | approver | admin`. Production identity is out of scope. Roles are application actions, not extra team members.

## What success looks like (from the statement)

A judge watches a config change land; sees the platform compute burn from two windows with exclusions applied; sees attribution to a named mesh object/field with the commit; sees the proposed rollback classified unsafe because a human changed it minutes ago; sees it escalate instead of acting; then sees the chain run to a **verified closure under an injected fault**. In Part II: also an agent that is bounded (typed tools, autonomy L0-L3, kill switch), guardrails outside the model, two API instances behind a load balancer with an idempotent replay.

## Pipeline

Collect -> Observe -> Correlate -> Attribute -> Decide -> Remediate -> Verify -> Learn (8 stages; any stage can end the chain with a recorded reason). Part I called it five stages (Observe, Attribute, Decide, Remediate, Verify).

![8-stage pipeline](png/h-pipeline.png)

## Scope: R1-R17

Part I says R1-R6 is "the build"; **Part II is required too** (R7-R17, scenarios I-R). Building only R1-R6 forfeits marks.

| Req | One-line meaning |
|---|---|
| R1 | Compute the edge SLI honestly with 3 exclusions shown (count removed + rate without each); 30-day budget; 4-tier multi-window burn ladder; all values in config |
| R2 | Attribute to object + field + old/new + change event with metric, log and trace evidence; separate 503 modes; decline when evidence is thin |
| R3 | Blast radius, internal vs user-visible error rate, retry amplification, severity from impact not log volume (one crashed pod = SEV-2) |
| R4 | Propose recovery ladder (retry, refresh, circuit-break, fall back, roll back, quarantine, escalate), each with idempotency class, reversibility, blast radius; hold what needs approval; detect self-heal conflict |
| R5 | Execute idempotently with audit (action, actor, time, evidence, outcome); replay recorded, not dropped; never auto-revert recent human/emergency change; verify before closing |
| R6 | Full chain on A-H under injected failure; failed remediation escalates rather than loops; platform stays readable when monitored service is down; budget consumption recorded |
| R7 | Collect: ingest all three signals via a real OpenTelemetry Collector; survive injected pipeline faults and a 90 s Collector outage in labelled degraded mode |
| R8 | Observe: SLOs over 72 h of 1-minute counters; four tiers, counter resets, scrape gaps, latency SLI, per-merchant SLI, low-traffic guard, OpenSLO/Prometheus export |
| R9 | Correlate: evidence by query (PromQL/LogQL/TraceQL), joins by trace_id/x-request-id/exemplars; report join failures as gaps; bound own query load |
| R10 | Attribute (advanced): classify every 5xx/429 by response_flags x reporter; four change-event sources (Git, GitOps, k8s audit, feature flags); rank by mechanism, not recency |
| R11 | Remediate through Git as a Saga: safety chain -> revert PR -> approval/CI -> sync confirmed -> verify, each step compensable |
| R12 | Verify: record "cause removed" and "symptom resolved" separately with a hold period; detect metastable retry storms |
| R13 | Meta: platform emits its own traces/metrics/logs, own SLO, dead-man's switch, labelled degraded mode |
| R14 | Learn: calibration (attribution precision, correct abstention, evidence-path validity), post-incident review, reuse operator corrections |
| R15 | Bounded agent: typed tools, trajectory per step, autonomy L0-L3, human checkpoints, kill switch, NEEDS_REVIEW instead of guessing |
| R16 | Guardrails as code outside the model: input (untrusted data), tool (allowlist), output (schema, evidence IDs exist), policy (safety chain), budget (steps/tokens/loops) |
| R17 | API runs as >=2 instances behind a free local LB with health/readiness reflecting dependencies; worker separate; idempotency + outbox in shared store; kill one instance mid-incident, replay still applied once |

Implementation status per requirement is in `05-architecture.md` and `04-scenarios-A-R.md`; honest limitations in `06-judge-qa.md`.

## Scoring

- **Development evaluation: 85 marks** - determines the Top 15.
- **Final presentation: 15 marks** - 3-minute presentation + live demo, then 2-minute Q&A.
- The six (really seventeen) requirements are capabilities, not separate scores; the rubric scores the **system as a whole**.
- Explicit non-targets: no required accuracy %, latency or throughput; no mandatory real cluster, mesh install, or mTLS. Honest limitations are expected.
- Disqualifying framing: an AI coding assistant during development is not "AI integration"; a chatbot over a dashboard that cannot drive the workflow satisfies nothing. AI must be load-bearing (log -> failure mode, diff -> intent, trace -> owner, narrative with calibrated uncertainty) and must not present an invented percentage as a calibrated probability.
- Judges may regenerate fixtures with another seed and rename IDs: hard-coded outcomes score nothing.

## Short Bangla summary (সংক্ষিপ্ত সারাংশ)

**সমস্যা:** Kolapata Pay-এর প্ল্যাটফর্মে ২২টি সার্ভিস আছে; ডেটার অভাব নেই, কিন্তু কোন ডেটা বিশ্বাসযোগ্য, আসলে কোনটা ভেঙেছে, আর নিজে থেকে ঠিক করা নিরাপদ কি না - এটা ঠিক করার কোনো সিস্টেম নেই। যেমন, একটি কনফিগ পরিবর্তনে `ledger-service`-এর connection pool ২০০ থেকে ২০ হয়ে যায়, `payments-api` ১৪.২% 503 দেয়, অথচ সব pod সবুজ। অন-কল ইঞ্জিনিয়ার ভুল সার্ভিস রিস্টার্ট করে ২২ মিনিট নষ্ট করেন।

**আমাদের সমাধান:** একটি "Incident Commander" যা (১) edge-এ তিনটি exclusion (canary, mesh rate-limit 429, retry) বাদ দিয়ে আসল user-visible SLI মাপে এবং দুই window একসাথে দেখে burn rate বের করে; (২) দোষটা ঠিক কোন object, field, পুরোনো/নতুন মান ও commit-এর - প্রমাণসহ বলে, প্রমাণ না থাকলে বলে "জানি না, রিভিউ দিন"; (৩) কম-ঝুঁকির থেকে বেশি-ঝুঁকির ধাপে fix প্রস্তাব করে এবং safety chain দিয়ে ঠিক করে নিজে করবে নাকি মানুষ; ৩০ মিনিটের মধ্যে মানুষের করা বা emergency পরিবর্তন, কিংবা self-heal করা GitOps controller থাকলে auto-revert করে না; (৪) সূচক আসলে ফিরে এলেই কেবল (মানুষ) incident বন্ধ করে।

**তিনটি মূল পার্থক্য:** dashboard-এর হার বনাম user-visible হার; যে সার্ভিস 503 দিচ্ছে সে-ই ভাঙা নয়; আর "revert করে দাও" - অন্য controller বা মানুষ থাকলে বিপজ্জনক।

**স্কোপ ও নম্বর:** R1-R17 এবং scenario A-R সবই বাধ্যতামূলক (শুধু R1-R6 নয়)। মার্কস: ৮৫ (ডেভেলপমেন্ট মূল্যায়ন, Top 15 নির্ধারণ) + ১৫ (৩ মিনিট উপস্থাপনা + ২ মিনিট প্রশ্নোত্তর)। Errata অনুযায়ী Scenario B-তে burn ০.৭× (৭× নয়), Scenario D-তে amplification ১.০৮× (৩× নয়)।
