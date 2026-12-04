# ADR 0007: Git remediation as a Saga

Status: Accepted (issue #62)

## Context
R11 asks for remediation through Git: safety chain, revert PR, human approval and CI, sync confirmed, verify, every step compensable. Revert conflicts must resolve as a field-level change, sync windows must be recognised, and a Flux-style controller with a 10-minute interval can silently undo a fix after the check passed. The simulator applied actions in one call and could not express any of this.

## Decision
- A second Remediation adapter, `adapters/remediation/gitpr` (`REMEDIATION_ADAPTER=gitpr`, `GITOPS_REPO_DIR`), works against a local bare repository through `git` (os/exec, timeouts, no network). It embeds the simulator, so post-action telemetry is identical for both adapters; `roll_back` additionally lands as a merged field-level PR per reverted field. The repository is seeded per scenario from the fixture's mesh objects on first use.
- The Saga (`domain/saga.go`, `app/saga.go`) runs safety_chain, open_pr, approval, merge_pr, sync, verify. Each step has a compensation, run in reverse for executed steps: close PR and delete branch, field-level unmerge, restore cluster state. Every transition is a `saga_step` history event; the full state is a `saga_state` history snapshot, so persistence needs no new table and survives both stores. Adapter calls are idempotent per `<saga>:<step>` key and the API is idempotent per `Idempotency-Key`.
- Revert is field-level, never a whole-commit revert: only the attributed YAML field is edited, so concurrent unrelated edits survive. `Merge3(base=attributed value, ours=head, theirs=previous)`: head equals base reverts, head already equals the target is a no-op, anything else is a conflict that escalates with the three values. The check runs at open and again at merge.
- Approval is L1 for every R11 remediation: `advance` without a named human approval is 409 `APPROVAL_MISSING`. Recency/emergency holds are resolved by that approval, as for actions.
- A closed deny sync window (`config/saga.yaml`) sets `SyncWindowDenied` on the existing guard chain: the saga is held after merge and resumes on the next `advance`. The simulated controller (Sync/Observe) reconciles main into cluster state; if the controller interval exceeds the verification window, verification covers the full interval and records a prediction. A drift inside the window is a `regression` and compensates.

## Consequences
Saga state is only as consistent as the incident's optimistic lock: concurrent advances with different keys conflict and retry. Regressions are simulated through the adapter's drift hook (no fixture drives them yet). A `completed` saga leaves the incident VERIFYING for the existing measured verification. Compensating a merge adds a revert commit rather than rewriting history.
