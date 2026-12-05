# R14 calibration demo: a later decision changed by an earlier correction

## What R14 asks

Operator corrections must not vanish into a log. When an operator corrects (or declines) an
attribution, the platform records it. When a later incident has the same mechanism signature
(`object_kind | field | failure_mode`, never ids or names), the platform applies that correction to the
new proposal and says so: `attribution.applied_correction` names the source incident, the effect
(`lowered` or `raised`), and `from_confidence -> to_confidence`. Rules (`services/core/internal/domain/learn.go`):

- Confidence moves one step (low/medium/high). Evidence, the proposed cause, plans and safety never change.
- A raise needs evidence and no injection flags; anything that is not a raise lowers.
- If the shift would be a no-op (already at the floor or ceiling), nothing is applied.

## Run it

```
BASE=http://160.25.5.64:8080 scripts/calibration-demo.sh
```

Optional: `SCENARIO=A` (default), `TIMEOUT=90` seconds per incident. Needs `curl` and `python3`.

Flow: run scenario A (incident #1), drive `agent/run` until it has an attribution, POST a `correct`
decision to `/incidents/{id}/attribution` (confidence lowered, same object), run scenario A again
(incident #2), then check #2 for `applied_correction`. Exit code 0 means present; 1 means absent
(a real check); 2 means timeout. The script retries incident #2 up to 3 times because the LLM
baseline confidence can vary.

## Sample output (live run)

```
== 1. Scenario A -> incident #1 (before any correction) ==
incident: INC-5403
  status=ATTRIBUTED  object=DestinationRule/ledger-service
  confidence=high  recurrence_of=None

== 2. Operator CORRECTION on INC-5403: confidence high -> low ==

== 3. Scenario A again -> incident #2 (the recurrence) ==
incident: INC-5404 (attempt 1)
  confidence=medium  recurrence_of=None

== 4. Before / after ==
  incident #1 INC-5403   confidence: high     (proposal before our correction)
  operator correction on #1   : confidence -> low
  incident #2 INC-5404   confidence: medium   recurrence_of=none
  applied_correction: source=INC-5403 decision=corrected effect=lowered high -> medium
    link /incidents/INC-5403

PASS: an earlier correction (source INC-5403) changed the later decision on INC-5404.
```

Same incident shape, same evidence, but confidence dropped from high to medium because of the earlier correction.
`recurrence_of` may be empty here: it is a separate link, while `applied_correction` is the proof.

## Where to look afterwards

Open the web UI `/calibration` page (`apps/web/app/calibration/page.tsx`): accuracy per confidence
bucket and the Brier score, which should move as corrections accumulate. Open the incident's
attribution panel to see the applied-correction link back to the source incident.

## Notes

The deployment is shared, so older corrections may already apply to incident #1; the script prints a
note when that happens. A correction recorded on an incident that itself had a correction applied
uses the adjusted proposal as its "from".
