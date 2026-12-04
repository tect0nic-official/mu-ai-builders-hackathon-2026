# ADR 0006: Ladder assumption, budget remaining, reopen and recurrence

Status: Accepted (issue #50)

## Context
Errata 5 (problem statement l.1436): a 5-minute fixture has no 1h/6h/1d/3d window; with a clean prior 55 minutes the 1h burn is 11.8x (< 14.4x). The platform must state the assumption it uses. Previously every tier reported `insufficient_data` while SEV-1 came from a single window, contradicting the multi-window rule (l.489-500, l.548-549).

## Decision
- `ladder.long_window_assumption` (config): `sustained` (default, "14.4x sustained", l.1161; A burn 142 fires tier 1), `clean_prior` (11.8x, does not page), `strict` (insufficient). Assumed windows are flagged per tier; the note is in the indicator.
- SEV-1 derives only from a firing `page` tier (both windows). Subset with no firing tier is SEV-2 (l.301-306). Report counts never matter.
- Error budget remaining (fraction and minutes) is computed per indicator over the configured period, assuming the rest of the period was clean; closure charges burn x incident duration.
- Blast radius adds routes, pods named by error evidence (validated against the deployment's pod list) and the retry counters behind the amplification (D: 32400 attempts / 30000 requests = 1.08x).
- `POST /incidents/{id}/reopen` (operator+, reason required, RESOLVED or ESCALATED only, idempotent) returns to ATTRIBUTING and keeps the closure. A new incident with the same object+field as an incident closed within `incidents.recurrence_window` links `recurrence_of`.

## Consequences
Judges can switch the assumption by config and see tiers change. With `sustained`, a short fixture is treated as a sustained incident; `clean_prior` shows the conservative reading. Closure budget uses the platform clock, so demo clocks decide the duration. Code: `domain/ladder.go`, `domain/blast.go`, `app/lifecycle.go` (Reopen, Close), `app/pipeline.go`. Migration 0004 adds `incidents.extra`.
