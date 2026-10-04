# Stage adoption specification

Status: specified for implementation after the current findings patch is verified  
Decision date: 2026-09-13  
Scope: product vocabulary, orchestration model, workbench, compatibility, and rollout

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
- Existing projects preserve their execution and accounting semantics.
- A user can inspect any visible Stage in one click and see all related panes update.
- Approval, completion, verification, integration, and deployment remain distinct facts.

Non-goals for this adoption: implementing the entire WSI analytics corpus; replacing Task, agent, execution, or artifact identities; making the browser writable; changing provider pricing; live conversion of running legacy projects; automatically optimizing topology from telemetry.

## 3. Vocabulary

| Term | Contract |
| --- | --- |
| Project | Root goal, repository/run context, project-wide policies and limits |
| Stage | Durable outcome scope; owns child Stages or Tasks |
| Task | Executable unit of work with its existing attempt and verification semantics |
| Plan | Versioned artifact proposing how a Stage will achieve its outcome; no mandatory container |
| Milestone | Optional named achievement/checkpoint bound to outcomes; no required hierarchy level |
| Activity | Planning, implementation, review, repair, verification, integration, etc. |
| Role | Planner, executor, verifier, reducer, reporter, etc.; independent of Activity |
| Attempt | A specific try; infrastructure retry and quality iteration stay distinguishable |
| State | Observed lifecycle state; block reasons are explicit conditions |
| Wave | Derived execution grouping; not a user-authored container or sequence |

Reserve Stage for scope in the product and canonical telemetry. Map the WSI corpus's functional `stage` dimension to Activity without rewriting retained native records. Phase disappears from primary navigation; legacy kind and `status.phase` remain visible in technical provenance where applicable.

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

Resolve budget and concurrency constraints across the complete applicable ancestor chain; the tightest limit binds. Do not infer behavior from depth or a hidden Milestone/Phase/Plan subtype. Legacy adapters may retain explicit source-specific policies to preserve old behavior.

### 4.4 Lifecycle and completion

Retain separate facts for plan creation, plan validation, dispatch authorization, child materialization, execution, integration, completion verification, and acceptance. These may overlap where progressive planning is permitted. A single lifecycle enum must not erase them; use conditions and bounded current-state records.

Approval binds to the reviewed Stage identity, plan revision and relevant artifact hash. A material revision makes that approval stale for future dispatch. Previously admitted work follows the existing hold/drain or rescope policy; the interface must name its effect.

A Stage succeeds only when its current revision's required children reach their permitted terminal dispositions, required outputs are integrated, and its acceptance contract is satisfied. Culling a required child must not silently waive the original acceptance contract. A failed child produces a visible succession block with its identity and recovery path. Parent success is not inferred from an empty list, planner exit, approval, or generated artifact alone.

Keep planning prerequisites and execution prerequisites independently queryable. Preserve progressive dependency refinement with provenance from coarse requirement to resolved Task edges. Recompute waves from accepted dependencies; graph caches and aggregate child counts are not new persisted truth.

### 4.5 Budget and operational safety

The current [BudgetEnvelope contract](../../../api/v1alpha3/oversight_types.go) meters descendant leaf executor spend; planner, verifier, panel and reduce spend are outside that envelope but contribute to project accounting. Stage adoption must not relabel it as total subtree cost.

Initial Stage envelopes preserve this metered scope and label it **Executor budget**. Envelopes are independent ceilings, not partitions: child limits may sum above a parent limit, and every dispatch checks all applicable limits. Project total-spend limits remain binding. A future all-role Stage budget requires complete attribution and its own verified accounting change.

Display settled, reserved, limit and remaining headroom with coverage. Unknown settlement remains unknown/reserved according to the existing conservative contract. Never release a reservation merely because an object has been renamed, adapted or migrated. Attribute one execution once; ancestor rollups are views over that attribution, not additional spend.

Preserve durable identity, atomic settlement/acknowledgement, restart reservation reconstruction, authoritative concurrency admission, exact-once effects under repeated reconciliation, and recovery after reporter/Job TTL cleanup. The current findings regressions are mandatory protection for this work.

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
| Inspector | Effective policies, inherited source, stable IDs and legacy resource kind when present |

Example explorer row: `Checkpoint persistence · 4 agents · 7/12 Tasks verified · $18.42 executor settled · 1 gate`. Fixture values must be labeled simulated. Task verification counts do not imply Stage acceptance or deployment.

Selection is keyed by Project identity and Stage identity, with optional revision/execution/artifact. A title change does not break deep links. Old Milestone/Phase/Plan links resolve to their adapted Stage selection. Agent/log pins, layout presets and saved layouts survive vocabulary adoption; migrate stored selection schema explicitly.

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

### Read-model adoption

Adapt each existing Milestone, Phase and Plan one-to-one to a Stage view. Preserve hierarchy, underlying kind/UID, policies, costs and artifact paths. This simplifies vocabulary but does not claim flexible runtime nesting. The inspector exposes capability differences; no control should imply support the source resource lacks.

Preserve Plan's execution-specific capabilities and Milestone/Phase's existing boundary-verification behavior in the adapter. In particular, do not grant higher-level automatic repair loops merely because the UI now shares a type.

### New runtime

Introduce a versioned Stage API and Project topology mode. New-mode Projects use Stage ownership and Stage-aware Task references; existing Projects keep legacy reconcilers. Topology mode is immutable after work is admitted. Never run both controller families against the same logical work.

New APIs, CLI resolution, planners, reporters, dependency assembly, ownership watches, authorization, metrics and artifact readers must all recognize Stage. Keep the browser read-only during this adoption. Proposed Stage-targeted CLI commands must resolve an exact object and revision; ambiguous project-level approval returns candidates rather than approving an arbitrary nested Stage.

### Existing projects

No automatic in-place migration of running projects in the first release. They finish under their current model and remain inspectable through the adapter. New work can be created in a new Stage-mode Project from a reviewed import manifest, linked to the source Project and retained artifacts. This starts a new run; it does not reuse completed execution IDs or claim new spend for old work.

Historical costs, checks, approvals, plan files and source kind identities remain attached to their original records. Mapping manifests preserve provenance. Conversion between different Kubernetes kinds is explicit import logic, not a claim that a same-kind API conversion webhook can change kinds.

Rollout rollback disables new Stage-mode creation and new dispatch while retaining the Stage-capable controller needed to reconcile/settle admitted work. Do not uninstall Stage CRDs or downgrade to a controller that cannot read live Stage objects. Existing legacy work remains supported throughout. Legacy API removal requires a separate deprecation decision after inventory and export/retention verification.

## 7. Delivery sequence

| Step | Deliverable | Exit evidence |
| --- | --- | --- |
| 0. Patch baseline | Verified current findings checkpoint | Commit and required integration results recorded; outstanding gates explicit |
| 1. Contract and fixtures | Source-to-Stage mapping, policy precedence, identity/schema design, depth/fan-out defaults | Reviewed examples for tiny, nested, parallel, blocked and legacy projects |
| 2. Workbench adoption | Shared Stage read model, prototype and production read UI, updated site map/components | Visual and interaction checks; legacy links and all panes work; differences disclosed |
| 3. Runtime core | Versioned Stage/Task ownership, planner/reporter contracts, dependency resolution, completion and accounting | Unit/envtest evidence for invariants and interrupted writes; existing regressions pass |
| 4. Bounded execution | New-project topology mode, CLI targeting and isolated integration fixtures | One-level and nested workflows pass through production entry points; no duplicate dispatch/spend |
| 5. Adoption tooling | Reviewed import mapping, coexistence and rollback procedures, operator docs | Legacy/new coexistence and rollback rehearsal; retained historical lineage verified |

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
| Historical evidence | Legacy links and original artifact/check/approval bindings remain inspectable after UI adoption |
| Workbench | One Stage selection updates unpinned panes; live agent totals deduplicate identities; all eight fixture agents and dense information remain accessible |
| Rollback | New admission stops; existing Stage work can settle/recover; legacy mode continues without double ownership |

Run relevant contract tests and existing regression suites as required by repository guidance. After Go edits run `make lint-fix` and `make test`; regenerate manifests/DeepCopy via supported commands after API edits. Include the applicable no-aggregate check and isolated integration tier. Verify UI changes in an actual browser at the existing desktop and narrow viewport fixtures.

## 9. Implementation-start decisions and completion record

Before runtime coding, freeze the concrete API version, field schemas, decomposition limits, condition mapping, policy merge/disable semantics, and Task reference migration. These are bounded engineering design decisions within this specification; any departure from its user-visible behavior should be recorded explicitly.

Maintain a short adoption record linking changes and verification to each delivery step. Keep the active findings handoff owned by the patch work until step 0 clears; do not overwrite it with speculative completion. Update the design proposal, site map, component contract and README when the corresponding prototype behavior actually changes.

Complete adoption only when new Projects can use optional Stage nesting, legacy Projects remain accurate and operable, budgets and gates retain their declared semantics, and the acceptance matrix has recorded evidence. WSI comparison baselines must treat the new topology/policy version as a changed cohort rather than silently pooling it with legacy runs.

## 10. Source basis

- [Milestone API](../../../api/v1alpha3/milestone_types.go), [Phase API](../../../api/v1alpha3/phase_types.go), [Plan API](../../../api/v1alpha3/plan_types.go): current parent, verification, integration and oversight contracts.
- [Task API](../../../api/v1alpha3/task_types.go), [Project API](../../../api/v1alpha3/project_types.go), [oversight contracts](../../../api/v1alpha3/oversight_types.go): Task ownership, policy defaults and budget scope.
- [Gate documentation](../../gates.md): current operator vocabulary and approval behavior; verify against implementation when adapting it.
- [Workbench proposal](proposal.md), [component contract](components.md), [verification record](research/verification.md): accepted dense interface and current fixture limits.
- User decisions in this design session: Stage replaces the three mandatory container concepts; optional nesting; Plan becomes an artifact; Activity remains independent of scope.
