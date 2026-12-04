# ADR 0001: Remediation avoids fighting the GitOps controller

Status: Accepted

## Context
A GitOps controller reconciles cluster state to Git. A direct patch is reverted at the next sync, creating a tug of war and masking who changed what. Some paths are self-healed by a controller.

## Decision
The safety chain checks self-heal ownership (`self_heal_ownership`, from `slo.yaml` safety.self_heal_controllers) and sync windows (`sync_window`) before any action. If a controller owns the target, the platform refuses with the guard named and escalates instead of patching. Preferred remediation is a reviewable revert through the source of truth, not an in-cluster edit. A recent human change (`human_recency`, 30 min) or an EMERGENCY- change is never overridden.

## Consequences
No flapping with the controller; refusals are explicit and auditable. Cost: slower than a direct patch. Limitation: the Git PR adapter is not built; v1 executes against a simulated cluster (see README). Code: `domain/safety.go`.
