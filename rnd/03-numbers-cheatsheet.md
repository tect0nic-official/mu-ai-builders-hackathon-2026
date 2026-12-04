# 03 - Numbers cheat-sheet

All figures computed with `python3 -I` from `r8/testdata/acceptance/cases-part1.json` (objective 99.9%, so permitted error rate = 0.001) and Appendix C. Numbers hold for any `--seed`; identifiers may be renamed. **burn = user-visible error rate / 0.001.**

## Per-scenario table (5-minute fixture window)

| Case | Requests | Raw errors | Raw rate (raw burn) | Exclusions removed | User-visible reqs | User-visible errors | UV rate | **Burn** | Note |
|---|---|---|---|---|---|---|---|---|---|
| A Pool collapsed | 30,000 | 4,260 | 14.2% (142x) | none | 30,000 | 4,260 | 14.2% | **142x** | SEV-1 page; > 14.4x tier 1 |
| B Canary failing (Part I) | 30,000 | 4,261 | 14.2% (142.0x) | canary 4,080 | 25,920 | 181 | 0.698% | 6.98x ("7x") | Part I reading - arithmetic slip |
| B Canary failing (**corrected**) | 30,000 | 4,261 | 14.2% | canary **4,242** | 25,758 | **18** | **0.07%** | **0.7x** | Below page threshold; error spike -> canary route |
| C Mesh shedding | 30,000 | 9,105 | 30.35% (303.5x) | mesh-local-rate-limit 9,000 | 21,000 | 105 | 0.5% | **5x** | Shed 30% excluded (and reported separately); < 14.4x, no tier-1 page on 5 min alone |
| D Retries amplified | 32,400 attempts | 3,600 failed attempts | 11.1% | retried-attempt 2,400 | 30,000 | 1,200 | 4.0% | **40x** | Budget charged on 4%, not 12% |
| E One pod crashed | 30,000 | 12 | 0.04% (0.4x) | none | 30,000 | 12 | 0.04% | **0.4x** | No budget burn; **SEV-2** with pod named, service not blamed |
| F Human just changed it | 30,000 | 4,260 | 14.2% | none | 30,000 | 4,260 | 14.2% | 142x | Change 22 min before 02:05, message `EMERGENCY-...` -> rollback proposed, not executed |
| G Two controllers fight | 30,000 | 4,260 | 14.2% | none | 30,000 | 4,260 | 14.2% | 142x | Self-heal on `infra/mesh`, reverts within 30 s -> refuse + escalate |
| H Remediation failed | 30,000 | 19,704 | 65.68% (656.8x) | none | 30,000 | 19,704 | 65.68% | 656.8x | Prior revision also broken; escalate with evidence bundle, no loop |

## Derived values to quote

- **Scenario B identity:** 0.136 x 1.0 + 0.864 x 0.007 = 0.142 (Part I). Corrected: 4,242 failing canary requests + 18 of 25,758 stable (0.07%) = 4,260 / 30,000 = 14.2%; **edge burn 0.7x** (0.0007 / 0.001).
- **Scenario D:** failed attempt rate 3,600 / 32,400 = **11.1%**; attempts per failed request = **3**; load amplification = total / (total - retry) = 32,400 / 30,000 = **1.08x**. (Part I said 12 / 4 = 3x - wrong.) Internal rate on user requests 3,600 / 30,000 = 12%.
- **Scenario C:** 9,000 / 30,000 = 30% shed; 105 genuine errors / 21,000 = 0.5%.
- **Scenario E:** 12 / 30,000 = 0.04%; burn 0.4x; one of six pods in CrashLoopBackOff.
- **Scenario H:** 19,704 / 30,000 = 65.68% (service effectively down).

## Appendix C budget math (100 req/s, 99.9%, 30 days)

| Quantity | Value |
|---|---|
| Requests in 30 days | 100 x 86,400 x 30 = **259,200,000** |
| Budget (0.1%) | **259,200** failed requests |
| Requests in a 5-minute window | ~30,000 |
| 14.2% of 30,000 | **4,260** failures |
| Share of 30-day budget consumed in 5 min | 4,260 / 259,200 = **1.64%** |
| Healthy consumption in 5 min | 5 min / 30 days = **0.0116%** of budget |
| 1.64% / 0.0116% | = 142x (same as formula) |
| Burn formula | 0.142 / 0.001 = **142x** > 14.4x tier 1 => page |
| If it were 0.7% (Part I B) | 0.007 / 0.001 = 7x < 14.4x => no page |
| 22 minutes at 14.2% | about **7.2%** of the 30-day budget (see below) |

Quick formula for the last row: budget minutes at full outage-equivalent = 30 x 24 x 60 x 0.001 = 43.2 min; 22 min x 0.142 = 3.12 min-equivalents; 3.12 / 43.2 = **7.2%** ("about 7%", errata 11).

## Errata corrections (section 17) - say these out loud

| # | Pri | Wrong (Part I) | Right (corrected / what we use) |
|---|---|---|---|
| 1 | P1 | B: 0.7% is a "7x burn" | 4,242 canary + 18 of 25,758 (0.07%) = 4,260 / 30,000; edge burn **0.7x**, inside the objective |
| 2 | P1 | `upstream_cx_overflow` is the distinguishing metric | It fires first and only queues; **`upstream_rq_pending_overflow` counts the 503s** (flag UO) |
| 3 | P1 | `maxConnections` 200 -> 20 alone gives fast 503s | Alone it queues; **the same commit also lowered `http1MaxPendingRequests`** |
| 4 | P1 | D amplification 12 / 4 = 3x | Failed attempts 3,600 / 32,400 = 11.1%; 3 attempts per failed request; **load amplification ~1.08x** |
| 5 | P1 | 5-minute fixture yields burn ladder | No long window in a 5-min fixture; with clean prior 55 min the 1 h burn = **11.8x (< 14.4x)**. State the assumption. |
| 6 | P1 | Short window is the significance window | **Long window = significance; short window (ANDed) = fast reset** |
| 7 | P2 | Mesh mechanics | Deadline exceeded = **504 (UT)**; ejection = outlier detection **503 UH**; pool limit = client-side breaker in payments-api's sidecar, per caller pod (scaling 6 -> 12 should reduce errors unless at a shared waypoint) |
| 8 | P2 | Logs/traces | Istio access log is TEXT with RESPONSE_FLAGS; CLIENT span belongs to payments-api, missing ledger SERVER span is evidence; `x-envoy-ratelimited` is not a span tag (spans carry RL); Istio samples 1% of traces -> handle "evidence unavailable" |
| 9 | P2 | GitOps / exclusions | Git holds the bad value so flap is ~0.7% <-> 14% with growing back-off; canary and rate-limited requests are real user failures -> also report canary health and shed rate |
| 10 | P2 | Commit 02:01 vs onset 02:05 | Record commit, merge and sync times separately |
| 11 | P3 | Wording | 22 min at 14.2% ~ 7% of budget; tiers 3-4 usually ticket; "30 s" true for Argo CD not Flux; fx-rates trap is label normalisation |

Part I checks accept either reading if you state which; Part II checks use the corrected one. **We use `fixtures/corrected/`** (default `FIXTURES_DIR=../../fixtures/corrected`).

## Ladder factors in our config

14.4 / 6 / 3 / 1 for tiers 1-4 (long/short: 1h/5m, 6h/30m, 1d/2h, 3d/6h). Latency SLI (threshold 300 ms, objective 98%) uses its own ladder: tier 1 factor 4 page, tier 2 factor 1 ticket. Low-traffic guard: < 100 events -> insufficient traffic. `human_change_hold_minutes: 30`, `emergency_pattern: ^EMERGENCY-`, approval timeout 10 min -> escalate.
