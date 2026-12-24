# Stage adoption implementation handoff

Note 2026-12-22: the legacy hierarchy is removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)). Where this handoff lists legacy coexistence, rollback rehearsal or deprecation guidance as open work, read it as history: Stages are the only execution model, the admission and dispatch switches are an operator pause, and A18 is retired.

## Current continuation — 2026-10-20

Read [current acceptance](current-acceptance.md), [development qualification](development-qualification.md) and the latest section of [.planning/STATE.md](../../../.planning/STATE.md) before the September snapshot below. Quick task 261020-ssx delivers bounded immutable Task proof reuse with measured admission of 26.818 → 18.237 seconds. Lint and normal tests pass; complete race qualification and full Stage/workbench adoption remain incomplete. Runtime images have not been updated to this source. Exact commands, coverage omissions, source commits and durable raw logs are linked from the current qualification record.

The remaining September 30 handoff is historical context.

Written September 30, 2026 for the next engineer or agent continuing TIDE adoption. Latest verification cited below was recorded September 23, 2026; it was not rerun for this documentation change.

The full goal remains substantially incomplete. Tested Stage execution and accounting components exist, but normal Stage Task dispatch is not composed, production dispatch remains disabled, and accepted end-to-end execution with the real workbench has not been qualified. The next recommended milestone is one real Stage executing a Task through accepted completion with matching state, costs, logs and evidence in the workbench.

## Authority and working state

- [Adoption goal](adoption-goal.md) defines the outcome, delivery steps 0–5 and acceptance criteria A01–A19. All remain part of the objective.
- [Adoption record](adoption-record.md) is the chronological evidence record. Continue it rather than introducing another tracker.
- [Acceptance verification map](acceptance-verification.md) specifies required procedures. Its initial NOT RUN labels are historical; consult subsequent evidence before assigning current status to an individual criterion.
- [Stage schema](stage-schema.md) and [adoption specification](stage-adoption-spec.md) define the runtime contract. [Proposal](proposal.md) and [components](components.md) define the workbench contract.

HEAD inspected for this handoff: `cf773f385afe5e05bf0f27724937d89cfba806bf`. The working tree contains extensive modified and untracked implementation, generated files, frontend assets and documentation. HEAD alone does not represent the implementation described here. Preserve the working tree; do not reset, clean, overwrite unrelated changes or reconstruct the work from the base commit. Recent evidence JSON includes hashes for the files it tested.

Read the repository AGENTS.md before edits. The current workspace is `/Users/justinsearles/Projects/tide`, using zsh on macOS. Inspect installed tools and scripts again before running commands. No sub-agent delegation is authorized by this handoff. Production deployment is separate from development qualification.

## Distance to the full goal

| Area | Current state and remaining work |
| --- | --- |
| Contract and fixtures | Concrete Stage schema, bounded fixtures and acceptance mapping exist. Structural checks do not establish runtime completion. |
| Runtime | Admission, identity, input, Job transport, accounting and recovery components have focused tests. Normal Task preparation, reservation, Job creation and activation still need composition. Prerequisite integration, shared worker limits and acceptance remain unfinished. |
| Workbench | A six-pane implementation and legacy work exist. Required Stage read services, complete real-data integration and runtime-backed browser qualification remain unfinished. |
| Qualification | Unit/envtest evidence exists for individual components. Simple and nested Stage workflows through the real CLI, manager, Jobs and dashboard still require isolated Kind qualification. |
| Adoption | Import with lineage, legacy coexistence, rollback rehearsal, deprecation guidance and final acceptance evidence remain unfinished. |

There is no defensible completion percentage or finish date. Recent work has concentrated on accounting and recovery details; the next engineer should prioritize an executable end-to-end slice and close demonstrated blockers along that path. Do not treat additional isolated green tests as equivalent to completing a delivery milestone.

## Implemented foundations to reuse

The following are component capabilities, not a claim that the whole dispatch path runs in production.

- Task input v2 retains original Project and Stage ancestry, execution identity, provider configuration, pinned image and caps. Current-input validation fences the live ownership and revision chain. Legacy v1 inputs lack ancestry and cannot provide the same attribution proof.
- Task Job building, binding and activation are separated. Binding records dispatch start before creating a suspended Job; activation uses identity/version checks and an activation marker. Credentials and workspace checks use authoritative resources.
- Completion observes existing attempts, publishes immutable output, conservatively handles unavailable output, settles Project usage and archives the attempt. It does not imply artifact acceptance or Stage success.
- `SettledCostCents` records the exact charge for an attempt. The pending-usage protocol coordinates Project charging and Task acknowledgement. Settlement archives preserve evidence before Task deletion or attempt replacement.
- Settlement inventory combines retained receipts with live acknowledged attempts, deduplicates them and attributes executor cost to original ancestors. Outstanding reservations combine durable sources and local coverage conservatively.
- Task dispatch input validation composes ownership, retained/current input equality, holds, executor concurrency, ancestor executor envelopes, all-role Project headroom and final freshness/Lease checks. Its callers are currently tests; normal dispatch does not yet invoke it.

Useful entry points, relative to the repository root:

| Concern | Files |
| --- | --- |
| Current Task admission and runtime hold | `internal/controller/stage_task_admission.go`, `stage_task_runtime.go` |
| Combined Task dispatch checks | `internal/controller/stage_task_dispatch_input.go` |
| Planner composition to study | `internal/controller/stage_reservation.go`, `stage_dispatch.go` |
| Task Job transport | `internal/controller/stage_task_job.go`, `stage_task_job_bind.go`, `stage_task_job_start.go` |
| Completion and cleanup | `internal/controller/stage_task_completion.go`, `stage_task_deletion.go`, `stage_task_missing_output.go` |
| Project and ancestor budgets | `internal/budget/stage_task_headroom.go`, `stage_task_executor_headroom.go`, `stage_task_executor_reservations.go` |
| Reservation publication and recovery | `internal/budget/stage_task_admission.go`, `stage_admission.go`, `stage_reservation_retention.go` |
| Retained input and cost evidence | `internal/stage/task_input.go`, `task_acknowledged_cost.go`, `task_cost_coverage.go`, `task_settlement_inventory.go` |
| Manager wiring and production gates | `cmd/manager/main.go`, `internal/controller/stage_controller.go`, `stage_root_intent.go` |

## Latest completed change and verification

The most recent change fixes recovery lowering conservative local reservations. A durable receipt of 600 cents previously replaced 900 cents of local coverage. Task and Stage-planner recovery/publication now retain the maximum under the reservation-store lock, restore the validated receipt's Project and role, and reject conflicting Project identity or negative local amounts. Ordinary reservation replacement semantics remain unchanged. Larger local coverage does not increase the durable charge.

The [reservation recovery evidence](evidence/stage-reservation-recovery-maximum.json) records the failing reproducer, corrected tests, commands, exit codes and file hashes:

- Focused race tests passed, including both roles, invalid/unscoped recovery and 128 concurrent maximum merges.
- Real API cleanup tests executed **3 of 441 available specs**, all passing. They retained 500 cents against a 250-cent receipt through interrupted settlement/archive failure, held dispatch under a 400-cent Project cap, and ultimately charged exactly zero or 250 cents as appropriate.
- `make lint-fix && GOFLAGS=-p=1 make test && make verify-no-aggregates` exited zero. Lint reported zero issues. The controller package completed in 202.954 seconds; Stage tests were cached. This is unit/envtest evidence, not Kind or browser qualification.

Preceding evidence documents [Project headroom](evidence/stage-task-project-headroom.json), [ancestor executor headroom](evidence/stage-task-executor-headroom.json), [outstanding reservation attribution](evidence/stage-task-executor-reservations.json) and [acknowledged cost attribution](evidence/stage-task-acknowledged-costs.json). Consult those records before redoing completed work.

## Recommended next milestone

Deliver one Stage-owned Task through real accepted completion and expose its execution in the production workbench. This is an intermediate milestone toward A01; the full A01 fixture requires two Tasks and remains unchanged.

1. Trace the existing Task reconcile path, planner dispatch composition, endpoint admission and worker pool. Identify the smallest missing connections between tested components before adding new abstractions.
2. Implement normal Task preparation and dispatch under the original Project Lease, including prerequisite readiness and accepted Git base, accounting protection, current-input checks, reservation, shared bypass arbitration, worker capacity, suspended Job creation and activation. Preserve completion and cleanup recovery while admission is held.
3. Connect output to the required integration and acceptance semantics. Task exit zero, an output artifact, planner completion or empty children must not independently make the Stage successful.
4. Exercise the slice in a dedicated Kind cluster using deterministic inference and the real CLI/manager/Job path. Retain manager image identity, object UIDs, revision/attempt IDs, Job/Pod status and accounting evidence. Inject an interruption at a meaningful write boundary and prove recovery.
5. Connect that run to real Stage read services and verify scope selection, agent identity, logs, budget and artifact/gate state in the production browser. Record actual browser observations, not fixture-only screenshots.

Keep new Stage-mode creation and production dispatch gated until the required qualification clears. After the first slice, expand to the full tiny fixture, nested and concurrent cases, failure/repair/rescope, the complete workbench and adoption tooling. Do not narrow the full goal to the first successful Task.

## Constraints and unresolved findings

- Do not reserve dependent Tasks before accepted prerequisites are ready: their reservations could consume the headroom needed by predecessors.
- Task bypass claiming must share one-shot arbitration with planner roles. A separate independent claim could spend the same bypass twice after interruption. Read-only headroom checks do not consume bypass.
- Project total headroom has a strict cap boundary; Stage executor envelopes permit equality. Project bypass does not waive Stage envelopes. Preserve these deliberate differences.
- Financial attribution uses retained original ancestry. Missing or conflicting evidence must hold the operation rather than invent ownership or costs. Entire deleted histories or missing trailing receipts without surviving final-attempt evidence cannot be proven complete by the current coverage reader.
- Native settlement reference scanning is bounded; that does not establish a global bound on Git object/pack decoding or the existing local reservation map.
- Started/deleting unbound Job recovery and late Jobs after an Unknown settlement remain held cases requiring further design/qualification.
- F-93's missing lap-18 terminal condition remains unresolved. Capture transient Job/Pod status on the next relevant run; additional passing laps do not explain the original failure.
- An earlier default-parallel etcd timeout remains unresolved. Serialized test success does not close it.
- Recent Stage API additions still require Helm/release packaging qualification. Generated base CRDs alone do not prove the shipped chart is current.
- The browser remains read-only. Command copying must not report an action as executed. Required current read services cannot be replaced with generic unavailable states.

## Checks when work resumes

Inspect the Makefile and local assets before using these previously successful commands. After Go changes, use the repository lint and test workflow; regenerate through `make manifests generate` after type or marker changes. Never hand-edit generated CRDs, RBAC, DeepCopy files or PROJECT.

```sh
make lint-fix
GOFLAGS=-p=1 make test
make verify-no-aggregates
```

The latest focused reservation checks were:

```sh
go test -race ./internal/budget -run '^TestStageReservation(RecoveryPreservesLocalCoverage|Retention.*)$' -count=1
KUBEBUILDER_ASSETS="$PWD/bin/k8s/1.36.2-darwin-amd64" go test ./internal/controller -run '^TestControllers$' -ginkgo.label-filter='stage-task-cleanup' -ginkgo.no-color -ginkgo.succinct -count=1 -v
```

Run checks appropriate to the actual next change, inspect full exit codes and executed counts, and retain evidence in the adoption record. Discover integration/frontend commands from current scripts; use only a dedicated Kind cluster for e2e. Inspect the actual UI before changing it and verify it visually afterward. After three failed attempts, reassess the hypothesis rather than repeat the same loop.

Completion still requires delivery steps 0–5 and A01–A19, production read integrations, qualified Stage execution, coexistence/import/rollback evidence and documentation. Leave the full goal open until those conditions are met.
