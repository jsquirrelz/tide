# Stage adoption specification

Status: specified for implementation after the current findings patch is verified  
Decision date: 2026-09-13  
Scope: product vocabulary, orchestration model, workbench, compatibility, and rollout  
Amended 2026-12-22: the Milestone → Phase → Plan → Task → Wave hierarchy is removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)). Stages are the only execution model. Sections 2, 3, 4.3, 5, 6, 7, 8, 9 and 10 are restated for Stages only; no legacy mode runs, coexists or serves as a rollback target.

## 1. Decision and sequencing

Replace the mandatory Project → Milestone → Phase → Plan → Task hierarchy with **Project → Stage → optional nested Stages → Tasks**. A Stage is a durable, bounded outcome with context, acceptance criteria, operating policies, and owned work. Nesting is optional; dependency edges determine ordering and permit parallel execution.

The user accepted this direction. This document specifies the next adoption work; it does not authorize deploying it or declare the existing findings resolved. The current interactive concept remains a fixture until its dedicated implementation step.

**Entry gate:** finish the current findings patch and record its verified integration baseline before changing runtime hierarchy. Consult the latest [continuation handoff](../../../.planning/.continue-here.md), [findings register](../../development-findings.md), and [posture backlog](../../../.planning/posture-backlog-260913.md). At specification time the handoff records F-93 open and integration blocked after lap 18, with lap 19 pending. This is a dated observation, not a permanent prerequisite identifier: re-read the latest evidence at implementation start.

Record the patched commit, required check results, unresolved findings, and their disposition. Do not incorporate hierarchy changes into the active defect patch or reset its evidence. Production deployment gates remain independent of this development entry gate.

## 2. Intended outcome

Users organize work around outcomes instead of choosing among three prescribed container types. A small project can run with one Stage and Tasks. A larger project can introduce additional boundaries wherever separate planning, ownership, budget, integration, or acceptance is useful. Agents may propose decomposition; configured policies govern its admission.

The workbench must expose the resulting complexity immediately: active agents, live logs and events, dependencies, gates, progress, and budget coverage. Removing hierarchy vocabulary must not remove operational information.

Success means:

- One resource concept serves both broad outcomes and concrete execution scopes.
- Behavior follows declared capabilities and policies, never an implicit depth number.
- Stored legacy Projects keep their recorded spend and evidence. They are refused, never executed or converted.
- A user can inspect any visible Stage in one click and see all related panes update.
- Approval, completion, verification, integration, and deployment remain distinct facts.

Non-goals for this adoption: implementing the entire WSI analytics corpus; replacing Task, agent, execution, or artifact identities; making the browser writable; changing provider pricing; automatic conversion of stored legacy Projects; automatically optimizing topology from telemetry.

## 3. Vocabulary

| Term | Contract |
| --- | --- |
| Project | Root goal, repository/run context, project-wide policies and limits |
| Stage | Durable outcome scope; owns child Stages or Tasks |
| Task | Executable unit of work with its existing attempt and verification semantics |
| Plan | Versioned artifact proposing how a Stage will achieve its outcome; no mandatory container |
| Milestone | Optional named achievement/checkpoint bound to outcomes; no required hierarchy level |
| Activity | Planning, implementation, review, repair, verification, integration, etc. |
| Role | Planner, executor, verifier, reducer, etc.; independent of Activity |
| Attempt | A specific try; infrastructure retry and quality iteration stay distinguishable |
| State | Observed lifecycle state; block reasons are explicit conditions |
| Wave | Derived execution grouping; not a user-authored container or sequence |

Reserve Stage for scope in the product and canonical telemetry. Map the WSI corpus's functional `stage` dimension to Activity without rewriting retained native records. Phase is not a product term. Removed kinds have no read adapter: the workbench refuses a Project without `topologyMode: stages`.

## 4. Domain contract

### 4.1 Ownership and identity

Each Stage belongs to exactly one Project and has one immutable parent: that Project or another Stage in the same namespace and Project. Validate parent UID as well as name; Project name reuse must never reattribute historical work. Containment must be acyclic. Tasks belong to exactly one executable Stage in the new model.

Each Stage has a stable identity independent of title, tree position, display order, and plan revision. Renaming does not rewrite lineage. Reparenting an existing Stage is not supported in the first release; rescope creates a new revision/subtree with explicit supersession.

Hierarchy is not a timeline. Siblings can run concurrently. A Stage may have dependency edges to other scopes or Tasks within its Project; dependencies do not grant ownership. Reject self-dependencies, expanded dependency cycles, cross-project references, and dependencies whose ancestor/descendant relationship makes completion impossible.

### 4.2 Decomposition

A Stage begins undecomposed. Its approved/admitted plan revision selects one child mode:

- `stages`: children are Stages, with explicit goals and acceptance boundaries.
- `tasks`: children are executable Tasks; this Stage owns their integration boundary.

Do not mix Tasks and Stages under one active revision in the first release. Child mode is locked once children are admitted. Changing it requires rescope, preserving the previous revision and its work. A deliberately empty decomposition requires an explicit accepted no-work outcome; absence of children alone never establishes success.

There is no mandatory depth. Add configurable finite depth and fan-out limits for admission, with explicit rejection reasons. Choose and document defaults from bounded fixtures before runtime enablement; rejected decomposition must not silently truncate work or dispatch a partial batch.

### 4.3 Stage fields and policy resolution

The implementation must provide these semantic fields; this table is not a directly applicable CRD manifest. Scaffold the eventual versioned API with Kubebuilder after the schema review.

| Area | Required information |
| --- | --- |
| Identity | Project/parent references with UID validation, stable ID, title |
| Intent | Goal/context artifact references, current plan revision, acceptance contract |
| Topology | Child mode, planning prerequisites, execution dependencies |
| Planning | Planning strategy/profile, permitted decomposition bounds |
| Dispatch | Approval/hold policy, concurrency policy, inherited constraints |
| Verification | Planning checks, completion checks, bounded repair/escalation policy |
| Integration | Task-output integration policy for executable Stages; completion evidence for container Stages |
| Budget | Optional envelope, explicitly declared metered scope, effective ancestor limits |
| Oversight | Cull/rescope markers and revision-bound decisions |
| Status | Conditions, bounded current execution/repair state, durable reconciliation markers |
| Evidence | Revision, execution, artifact, check, decision and outcome references |

Resolve behavioral defaults from Project → ancestor Stage defaults → explicit local policy. An explicit disabled policy must differ from an absent policy. Display the effective policy and where it came from. Local overrides cannot bypass mandatory ancestor holds, concurrency ceilings, project limits, or admission constraints. Gate authorization at a parent does not implicitly authorize a separately gated child.

Resolve budget and concurrency constraints across the complete applicable ancestor chain; the tightest limit binds. Do not infer behavior from depth or a hidden Milestone/Phase/Plan subtype.

### 4.4 Lifecycle and completion

Retain separate facts for plan creation, plan validation, dispatch authorization, child materialization, execution, integration, completion verification, and acceptance. These may overlap where progressive planning is permitted. A single lifecycle enum must not erase them; use conditions and bounded current-state records.

Approval binds to the reviewed Stage identity, plan revision and relevant artifact hash. A material revision makes that approval stale for future dispatch. Previously admitted work follows the existing hold/drain or rescope policy; the interface must name its effect.

A Stage succeeds only when its current revision's required children reach their permitted terminal dispositions, required outputs are integrated, and its acceptance contract is satisfied. Culling a required child must not silently waive the original acceptance contract. A failed child produces a visible succession block with its identity and recovery path. Parent success is not inferred from an empty list, planner exit, approval, or generated artifact alone.

Keep planning prerequisites and execution prerequisites independently queryable. Preserve progressive dependency refinement with provenance from coarse requirement to resolved Task edges. Recompute waves from accepted dependencies; graph caches and aggregate child counts are not new persisted truth.

### 4.5 Budget and operational safety

The current [BudgetEnvelope contract](../../../api/v1alpha3/oversight_types.go) meters descendant leaf executor spend; planner, verifier, panel and reduce spend are outside that envelope but contribute to project accounting. Stage adoption must not relabel it as total subtree cost.

Initial Stage envelopes preserve this metered scope and label it **Executor budget**. Envelopes are independent ceilings, not partitions: child limits may sum above a parent limit, and every dispatch checks all applicable limits. Project total-spend limits remain binding. A future all-role Stage budget requires complete attribution and its own verified accounting change.

Display settled, reserved, limit and remaining headroom with coverage. Unknown settlement remains unknown/reserved according to the existing conservative contract. Never release a reservation merely because an object has been renamed, adapted or migrated. Attribute one execution once; ancestor rollups are views over that attribution, not additional spend.

Preserve durable identity, atomic settlement/acknowledgement, restart reservation reconstruction, authoritative concurrency admission, exact-once effects under repeated reconciliation, and recovery after Job TTL cleanup. The current findings regressions are mandatory protection for this work.

## 5. Workbench contract

Keep the accepted dense, adjustable six-pane workbench. Stage adoption changes its shared selection model and labels, not its information density.

| Surface | Required behavior |
| --- | --- |
| Explorer | Outcome titles, optional nesting, compact descendant counts, running agents, verified Tasks, block/gate count, budget scope |
| Active Stages | Flat filterable list across the project so hidden ancestors do not require repeated expansion |
| Workflow | Containment and dependency views with distinct edge semantics; selected Stage scopes planning/execution graphs |
| Agents | Current role, Activity, Task/Stage, attempt, live state; no agent count inflation from ancestor membership |
| Logs/activity | Stage selection scopes descendant streams in one click; pinned log source remains pinned and visibly labeled |
| Budget | Own vs descendant usage distinguished; role/model/scope breakdown only where attribution supports it |
| Evidence/review | Plan revision, acceptance criteria, exact artifacts, required checks, gate scope and stale approval state |
| Inspector | Effective policies, inherited source and stable IDs |

Example explorer row: `Checkpoint persistence · 4 agents · 7/12 Tasks verified · $18.42 executor settled · 1 gate`. Fixture values must be labeled simulated. Task verification counts do not imply Stage acceptance or deployment.

Selection is keyed by Project identity and Stage identity, with optional revision/execution/artifact. A title change does not break deep links. Links to removed Milestone/Phase/Plan scopes resolve to nothing; no adapted selection exists. Agent/log pins, layout presets and saved layouts survive vocabulary adoption; migrate stored selection schema explicitly.

Show outcome names in breadcrumbs. Do not show three unnamed Stage levels or imply sequential execution with numbered Stage columns. Keep persistent one-click pane restoration, keyboard resizing and accessible text alternatives to graph-only information.

Proposed component/class contract:

| Component | CSS class | Responsibility |
| --- | --- | --- |
| StageExplorer | `.stage-explorer` | Containment and active-scope navigation |
| StageRow | `.stage-row` | Dense identity, counts and operating state |
| StageBreadcrumbs | `.stage-breadcrumbs` | Stable scope path |
| StageInspector | `.stage-inspector` | Identity, effective policy and provenance |
| StagePolicySummary | `.stage-policy-summary` | Inheritance, overrides and binding limits |
| StagePlanReview | `.stage-plan-review` | Revision-bound plan evidence and gate |
| StageBudgetLedger | `.stage-budget-ledger` | Explicit coverage and non-duplicated usage |
| StageDependencyView | `.stage-dependency-view` | Planning/execution dependency projection |

Continue using existing dock/panel components for layout. Do not introduce separate page frameworks for each Stage type.

## 6. Compatibility and migration

Stages are the only execution model. The decision record for the removal is [legacy-hierarchy-removal.md](legacy-hierarchy-removal.md); this section states the contract it leaves.

### One controller family

Every new Project declares `topologyMode: stages`; admission rejects any other value, absence included. Topology mode is immutable. The Stage, Stage Task and Stage outcome reconcilers are the only controllers that claim work; no legacy reconciler exists, so no two controller families can own the same logical work.

New APIs, CLI resolution, planners, child materialization, dependency assembly, ownership watches, authorization, metrics and artifact readers recognize Stage. Keep the browser read-only. Stage-targeted CLI commands resolve an exact object and revision; ambiguous project-level approval returns candidates rather than approving an arbitrary nested Stage.

### Stored legacy objects

A stored Project without `topologyMode: stages`, and a stored Task without `spec.stageRef`, reports `Ready=False` with reason `LegacyTopologyUnsupported` and is never dispatched. Its finalizer is released on deletion. Milestone, Phase, Plan and Wave are not served. Nothing is converted in place.

The migration path is explicit: `tide stage-import` reviews a manifest of the source Project's committed artifacts and, on a second explicit command, creates a new Stage Project linked to that source. The import starts a new run; it does not reuse execution IDs or claim new spend for old work. Historical costs, checks, approvals, plan files and source identities stay attached to their original records. Conversion between Kubernetes kinds is import logic, not a same-kind conversion webhook.

### Operator pause

Two manager switches, `stageAdmissionEnabled` and `stageDispatchEnabled`, pause Stage work. The chart enables both by default and runs Projects in one watched namespace, the release namespace unless `controllerManager.manager.env.watchNamespace` names another; [legacy-hierarchy-removal.md](legacy-hierarchy-removal.md#configuration) records the alternatives rejected for that default. Disabling admission blocks new Projects and new revision seals; disabling dispatch blocks new billable Jobs. Neither stops reconciliation, settlement, observation, cancellation or required recovery of admitted work, and re-enabling them resumes it. They are a pause, not a rollback: no other execution model exists to roll back to. Do not uninstall Stage CRDs or replace the manager with a binary that cannot read live Stage objects.

Rejected alternatives:

- **Keep legacy mode as a rollback target.** Disabling Stage admission would have handed new work back to the Milestone/Phase/Plan reconcilers. That keeps two controller families, two accounting paths and every dual-mode branch alive to serve a path no run uses, and a rollback that is never exercised is not a safe one. The switches pause Stage work instead.
- **Keep legacy and Stage Projects coexisting until a later deprecation date.** Coexistence was the original plan: legacy work would finish under its own reconcilers while new work used Stages. It doubles the qualification surface (coexistence, browser continuity and legacy execution under each switch setting) and defers the removal without a criterion for ending it. Stored legacy work is refused at the shared Project and Task entry points instead, and `tide stage-import` carries forward what is worth keeping.
- **Adapt legacy kinds into a read-only Stage view.** A one-to-one adapter would keep removed kinds visible in the workbench and keep their read paths alive. Refusal with a named migration path is simpler and cannot imply capabilities the removed kinds lack.

## 7. Delivery sequence

| Step | Deliverable | Exit evidence |
| --- | --- | --- |
| 0. Patch baseline | Verified current findings checkpoint | Commit and required integration results recorded; outstanding gates explicit |
| 1. Contract and fixtures | Source-to-Stage mapping, policy precedence, identity/schema design, depth/fan-out defaults | Reviewed examples for tiny, nested, parallel and blocked projects (the legacy fixture is historical) |
| 2. Workbench adoption | Shared Stage read model, prototype and production read UI, updated site map/components | Visual and interaction checks; all panes work; differences disclosed |
| 3. Runtime core | Versioned Stage/Task ownership, planner and child-materialization contracts, dependency resolution, completion and accounting | Unit/envtest evidence for invariants and interrupted writes; existing regressions pass |
| 4. Bounded execution | New-project topology mode, CLI targeting and isolated integration fixtures | One-level and nested workflows pass through production entry points; no duplicate dispatch/spend |
| 5. Adoption tooling | Reviewed import mapping, operator pause procedure, operator docs | Import and pause rehearsal; retained historical lineage verified |

Do not declare adoption complete at step 2. New runtime creation stays gated until step 4 qualifies. Prefer scripted inference fixtures for deterministic structural tests; any live model execution follows the then-current authorization and budget. All E2E work uses an isolated Kind cluster, never an ambient development/production context.

## 8. Acceptance matrix

| Scenario | Required observable result |
| --- | --- |
| Small project | One Stage produces Tasks directly; no placeholder Milestone/Phase layers or extra mandatory planning Jobs |
| Nested project | Two and deeper bounded levels work under the same explicit policy contract; depth does not change behavior |
| Parallel work | Independent sibling Stages progress concurrently; actual dependencies hold only affected work |
| Invalid topology | Self/cyclic/cross-project/UID-mismatched references and over-limit decomposition are rejected without partial dispatch |
| Partial reporting | Interrupted child materialization resumes the intended revision without duplicate or missing children |
| Approval revision | New material plan revision is not dispatched under stale approval; exact pending target is visible |
| Failed child | Parent exposes the blocking child and recovery action without false completion or automatic destructive propagation |
| Repair and integration | Quality iteration, infrastructure retry, wave integration and acceptance remain distinct and restart-safe |
| Rescope | Selected revision is superseded explicitly; affected dependents are revalidated/held; independent work remains intact |
| Budget | Full ancestor chain enforced; executor-only scope labeled; unknown costs conservative; concurrency/restart cannot overspend through duplicate admission |
| Reconcile interruption | Repeated/restarted reconciliation does not duplicate Jobs, spend, refunds, decisions, or accepted artifacts |
| Historical evidence | Original artifact/check/approval bindings remain inspectable; an imported Project keeps its source provenance; stored legacy Projects keep their recorded spend and are refused |
| Workbench | One Stage selection updates unpinned panes; live agent totals deduplicate identities; all eight fixture agents and dense information remain accessible |
| Operator pause | Admission off stops new Projects and seals; dispatch off stops new Jobs; admitted Stage work settles and recovers; re-enabling resumes it |

Run relevant contract tests and existing regression suites as required by repository guidance. After Go edits run `make lint-fix` and `make test`; regenerate manifests/DeepCopy via supported commands after API edits. Include the applicable no-aggregate check and isolated integration tier. Verify UI changes in an actual browser at the existing desktop and narrow viewport fixtures.

## 9. Implementation-start decisions and completion record

Before runtime coding, freeze the concrete API version, field schemas, decomposition limits, condition mapping, policy merge/disable semantics, and Task reference migration. These are bounded engineering design decisions within this specification; any departure from its user-visible behavior should be recorded explicitly.

Maintain a short adoption record linking changes and verification to each delivery step. Keep the active findings handoff owned by the patch work until step 0 clears; do not overwrite it with speculative completion. Update the design proposal, site map, component contract and README when the corresponding prototype behavior actually changes.

Complete adoption only when new Projects can use optional Stage nesting, stored legacy Projects are refused without loss of recorded spend, budgets and gates retain their declared semantics, and the acceptance matrix has recorded evidence. WSI comparison baselines must treat the new topology/policy version as a changed cohort rather than silently pooling it with legacy runs.

## 10. Source basis

- [Stage API](../../../api/v1alpha3/stage_types.go): parent, verification, integration and oversight contracts. The Milestone, Phase and Plan APIs this specification replaced were removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)).
- [Task API](../../../api/v1alpha3/task_types.go), [Project API](../../../api/v1alpha3/project_types.go), [oversight contracts](../../../api/v1alpha3/oversight_types.go): Task ownership, policy defaults and budget scope.
- [Gate documentation](../../gates.md): current operator vocabulary and approval behavior; verify against implementation when adapting it.
- [Workbench proposal](proposal.md), [component contract](components.md), [verification record](research/verification.md): accepted dense interface and current fixture limits.
- User decisions in this design session: Stage replaces the three mandatory container concepts; optional nesting; Plan becomes an artifact; Activity remains independent of scope.
