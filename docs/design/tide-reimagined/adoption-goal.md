# Goal: Stage adoption and the complete operational workbench

Status: goal specified; implementation completion is not claimed  
Written: 2026-09-14  
Authority: user request to specify the adoption goal and efficiency guidance  
Amended 2026-12-22: the legacy hierarchy is removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)). Stages are the only execution model. Legacy coexistence, a legacy read adapter and rollback to legacy mode are no longer goals; step 5, A18, A19 and the completion criteria are restated below. Other references to legacy projects describe the goal as written.

## Outcome

Make **Project → Stage → optional nested Stages → Tasks** the primary TIDE product and new-project runtime model. Deprecate Milestone, Phase and Plan as mandatory orchestration containers while preserving existing projects and historical evidence. Deliver the accepted dense, adjustable workbench in the production application, connected to real Stage and legacy-project data, with complete navigation, inspection, streaming, budget and evidence workflows.

A small project must execute through one Stage directly owning Tasks. A larger project must support bounded optional nesting and parallel dependency-driven execution without hidden depth-specific behavior. An operator must be able to correlate scopes, agents, dependencies, logs, events, gates, artifacts and costs from one persistent workspace.

Completion requires working runtime behavior and recorded verification. Renaming legacy containers, shipping a fixture prototype, or completing the frontend alone does not satisfy this goal.

This document makes the [Stage adoption specification](stage-adoption-spec.md), [workbench proposal](proposal.md) and [component contract](components.md) executable as one delivery objective. The Stage specification supersedes their older mandatory-hierarchy vocabulary. Record departures from accepted user-visible behavior before implementing them.

## Scope and boundaries

“Workbench in full” means all six default panes, all specified utility panes, coordinated selection, adjustable and persistent layouts, responsive and accessible interactions, and the production read services needed to make those surfaces truthful and useful. It includes a normalized dispatch roster and stream resolution across supported roles; task-only rows are not a completed Agents pane.

The browser remains read-only. Approval, resume, retry, cull, rescope, budget and delivery handoffs must resolve exact supported targets and explain their effects. Copying a command never changes observed state. Project settings expose reference names, never secret values.

Sharing access grants, browser mutations, deployment execution, collaborative presence, cross-device layouts, general delivery-bundle generation and a durable audit service remain outside this adoption, as specified in the source contracts. Their utility surfaces must expose existing evidence and supported links/handoffs, and identify unavailable capabilities explicitly. An inert button or simulated result does not fulfill a capability. Do not silently add these services to the critical path or advertise them as implemented.

Optional telemetry and unavailable historical attribution may remain explicitly unavailable. Core scope accounting, current dispatch inventory, supported live log streams, Stage inspection and current conditions must work with real data. “Unavailable” cannot substitute for implementing a required read service.

## Delivery order and gates

### 0. Establish the adoption baseline

- Record the exact patched commit and the required unit, lint and integration evidence. The latest inspected checkpoint is `cf773f38`; saved lap 19 reports `MAKE_EXIT=0`, envtest 62/62 and Kind 37/37. Verify these references against current HEAD when implementation starts.
- Preserve F-93 as unresolved: the missing lap-18 terminal condition is not recovered by passing laps. Retain Job/Pod status capture on the next relevant integration run; do not rerun solely to accumulate green samples.
- Record production gates separately. They do not require an empty backlog before contract or workbench work begins.
- Reproduce and close the recorded cross-object verification-halt recovery gap before introducing the Stage runtime. Prove that an interrupted Project-halt write eventually establishes the required hold and that the defined hold prevents applicable new dispatch. Preserve recovery and operator resume semantics. Carry that regression into Stage-mode verification.

**Exit evidence:** a baseline record with commit, commands, exit codes, executed test counts, artifact paths and outstanding finding dispositions. The halt repair is a prerequisite for runtime work, not for beginning contracts and the read UI.

### 1. Freeze the Stage contract and bounded fixtures

Specify the concrete API version, field schemas, immutable Project/parent references, Task ownership references, condition mapping, policy inheritance, explicit-disable semantics, topology mode, plan revision identity and approval binding. Select finite depth and fan-out defaults using recorded bounded fixtures; document exact limits and rejection behavior.

Define Stage child modes (`stages` or `tasks`), explicit accepted no-work outcomes, supersession and rescope behavior, planning versus execution prerequisites, and completion requirements. Behavior must follow declared policies and capabilities rather than depth or a hidden legacy subtype.

Create representative tiny, nested, parallel, gated, failed, rescoped and legacy examples. Map every legacy kind's capabilities and exceptions into the Stage read model. Review this concrete contract against the acceptance matrix before scaffolding APIs; routine engineering choices within the accepted specification do not require repeated permission.

**Exit evidence:** schema/design record, fixture inventory, policy-resolution examples and a traceable mapping from each acceptance criterion below to its intended verification.

### 2. Complete the production workbench and legacy adapter

Implement the shared Stage selection/read model and production workbench while legacy projects retain their current execution semantics. Update the interactive concept, component contract and site map to match the implemented selection and vocabulary. Clearly disclose that adapted legacy projects retain fixed runtime hierarchy until new Stage mode is available.

Deliver the following surfaces:

| Surface | Required completion behavior |
| --- | --- |
| Shell and scope | Project/namespace selection, search, connection state, snapshot freshness, meaningful run totals and stable deep links |
| Stage explorer | Outcome titles, optional nesting, flat Active Stages view, descendant counts, states, gates and executor-budget coverage; keyboard navigation |
| Workflow | Distinct containment, planning prerequisites and execution dependencies; derived waves, parallel branches, supported reducer/winner and verification state; accessible dependency list |
| Agents | Deduplicated dispatch identities across planner, executor, verifier and reducer roles; Activity, owner, attempt, state, timing and source availability |
| Logs | Exact dispatch/pod source, one-click binding, explicit pins, follow/pause/search, bounded buffers and correct reconnect/end/error states |
| Activity | Domain events independent of logs; source and time, scope filters, pause/follow, bounded retention and honest session/history coverage |
| Budget | Settled, reserved, applicable limits and derivable headroom; executor-envelope scope; ancestor constraints; attributable role/model/scope detail without invented or duplicated spend |
| Evidence and Stage inspector | Plan revision, acceptance criteria, artifact provenance, checks, gate identity, stale approval state, effective policies and inheritance sources |
| Deliverables | Revision-bound produced, vetted, exported/shared and deployed evidence as separate facts; supported handoffs and explicit capability limitations |
| Utilities | Read-only project settings, optional telemetry/trace links and project browser available without leaving the workbench |

Provide the default six-pane desktop arrangement plus Monitor, Debug and Review presets. Implement pointer and keyboard resize, minimum sizes, pane movement/type selection, hide/show, temporary focus/restore, named local saves, reset and versioned layout recovery. Keep selections and pins through layout changes. Invalid stored layouts recover safely to the default.

All unpinned panes follow one scoped selection; pins remain visibly labeled. Browser Back restores selection without resetting geometry. Cancel obsolete queries and subscriptions on scope changes. A late response from another Project must never appear as current data. Preserve graph viewport and log position during ordinary updates.

**Exit evidence:** production browser checks backed by deterministic read fixtures, real-endpoint checks, desktop/mobile screenshots and an interaction record. Prototype checks alone are insufficient.

### 3. Implement the Stage runtime and preserve invariants

Scaffold the versioned API through Kubebuilder. Implement Stage-aware Task references, controllers, watches, CLI resolution, planners, child materialization, dependency assembly, authorization, metrics and artifact readers. Introduce immutable new-project topology mode; prevent both controller families from owning the same logical work.

Enforce same-Project/namespace ownership and immutable parent UID validation, acyclic containment and expanded dependencies, finite admission limits, revision-bound approval, and exclusive child mode. Reject invalid decompositions before partial dispatch. Preserve idempotent child materialization and complete interrupted batches.

Stage success requires the current revision's permitted child dispositions, required integration and acceptance evidence. Empty children, planner exit, an artifact or approval cannot independently imply success. Failed children remain visible with a recovery path; culling cannot waive acceptance implicitly.

Resolve holds, concurrency ceilings and budgets across the full applicable ancestor chain. Preserve executor-only envelope coverage and project total-spend accounting. Maintain authoritative admission, durable execution identity, conservative unknown settlement, reservation reconstruction, atomic settlement/acknowledgement and recovery after Job TTL cleanup. Repeated reconciliation and restarts must not duplicate Jobs, charges, refunds or accepted effects.

**Exit evidence:** unit/envtest regressions for topology, policies, interrupted writes and accounting; meaningful negative/fault cases; required existing findings regressions passing.

### 4. Qualify bounded execution and connect every workbench surface

Run isolated Kind workflows through production CLI/API, planner, materialization and dispatch paths for one-level and nested Stage Projects. Use deterministic inference fixtures for structural qualification. Verify parallel progression, gates, failures, repair, rescope, budget constraints and restart recovery with observed Jobs, resource status and accounting.

Exercise those real runs from the production workbench. Verify that selection, agents, logs, events, gates, budgets and artifact evidence agree on immutable scope/revision/attempt identity. Retest legacy projects through the same UI.

**Exit evidence:** acceptance-matrix results, actual manager image identity, resource/Job evidence, accounting assertions, browser captures and complete suite exit codes. New Stage-mode creation stays gated until this step passes.

### 5. Deprecate legacy containers and finish adoption tooling

Make Stage the primary terminology in new-project creation, navigation, CLI guidance, planning contracts and documentation. Plan remains a versioned artifact; milestone may remain an optional named achievement. Legacy kind and `status.phase` remain inspectable as technical provenance.

Document Milestone/Phase/Plan container APIs as deprecated compatibility surfaces. Preserve existing project operation, legacy deep links, artifact paths, original UIDs, checks, approvals and historical spend. Do not bulk-rewrite retained native records or automatically migrate running projects.

Provide a reviewable import mapping for starting a new Stage-mode Project from retained work. Bind source Project and artifact provenance without reusing completed execution identities or charging old work again.

Rehearse the operator pause: stop new Stage admission/dispatch while retaining the controller and CRDs needed to settle or recover admitted work, then resume. The legacy hierarchy is removed rather than deprecated; stored legacy objects are refused and migrate only through reviewed `tide stage-import`.

Update README, operator/CLI guidance, concepts, site map and component documentation when corresponding behavior exists. Keep production deployment approval separate from development qualification.

**Exit evidence:** import examples with validated provenance, operator pause rehearsal, removal documentation and final acceptance report.

## Required acceptance matrix

Each row needs an exact test or procedure, observed result and retained evidence. Mark results PASS, FAIL, BLOCKED or NOT RUN; an omitted scenario is not a pass.

| ID | Scenario and required result |
| --- | --- |
| A01 | One Stage creates and completes Tasks without placeholder Milestone/Phase containers or their extra mandatory planning Jobs |
| A02 | At least two nested depths use the same explicit policy rules; independent siblings execute concurrently while dependencies hold affected work |
| A03 | Self/cyclic/cross-project/UID-mismatched references, impossible ancestor dependencies and excessive depth/fan-out are rejected without partial dispatch |
| A04 | Interrupted child reporting completes the intended revision without missing, duplicate or unrelated children |
| A05 | Material plan revision invalidates approval for future dispatch; CLI targets the exact Stage/revision and refuses ambiguous approval |
| A06 | Failed children and halted verification expose the exact blocker and recovery action; parents do not falsely succeed or lose required dispatch holds |
| A07 | Repair, infrastructure retry, integration and acceptance remain distinct; restart preserves their evidence and bounded attempts |
| A08 | Rescope preserves superseded work/provenance, revalidates affected dependencies and permits independent work to continue |
| A09 | All ancestor budget/concurrency limits bind under simultaneous dispatch and restart; unknown settlement stays conservative; each execution is attributed once |
| A10 | No duplicate Jobs, spend, refunds or accepted artifacts after injected write failures, repeated reconciliation and terminal Job cleanup |
| A11 | Desktop at 1440×960 and 1280×800 exposes all six useful panes; the eight-agent fixture remains accessible; 390×844 provides one-selection pane access without page overflow |
| A12 | Pointer/keyboard resize, pane movement, presets, hide/restore, focus/Escape, named save/reload/reset and corrupt-layout recovery preserve usable state |
| A13 | Stage, Task, agent and event selection updates matching unpinned panes in one click; pins persist visibly; rename/deep links/Back preserve identity |
| A14 | Project switching, delayed responses, missing sources, disconnect/reconnect, paused streams and ended workloads never mislabel stale logs/counts/costs as current |
| A15 | Real dispatch roster and streams cover supported roles; ancestor membership does not inflate agent totals; events are not synthesized from logs |
| A16 | Budgets show coverage and unavailable attribution honestly; artifact/check/gate/delivery states remain distinct; copying commands never reports execution |
| A17 | Keyboard tree and dependency-list inspection, named regions, visible focus, separator semantics, reduced motion and controlled stream announcements work in the browser |
| A18 | Retired 2026-12-22: it existed only to prove legacy and Stage coexistence ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)) |
| A19 | Import starts a distinct run with source lineage; the operator pause stops new work while admitted work settles, and re-enabling resumes it |

## Evidence and completion discipline

Maintain one adoption record alongside this goal, linking commits and evidence to delivery steps and acceptance IDs. For each check retain the exact command/procedure, code revision, fixture versions, result, actual executed count, relevant image identity and evidence path. Use durable summaries in the repository; temporary logs may supplement them but must not be the only surviving explanation of a finding.

Run checks required by repository guidance: after Go edits, `make lint-fix` and `make test`; regenerate manifests/DeepCopy through supported commands after API or marker changes; run applicable no-aggregate, frontend and isolated integration checks after inspecting their current commands. Read full process exit codes and plain Go test failures, not just Ginkgo summaries. A zero-match test run provides no evidence.

Visually inspect the actual application before UI changes and after implementation at the specified viewport fixtures. Record browser console errors and interaction failures. Compare real endpoint behavior with fixture assumptions. Exercise failure and recovery paths as well as the happy path.

The goal is complete only when steps 0–5 and A01–A19 (A18 retired) have passing evidence, Stage-mode runtime qualification has cleared, required production read integrations work, the legacy removal and operator pause are documented and verified, and no required capability is still represented only by a prototype. Explicitly out-of-scope production gates and future services remain separately recorded; do not use them to claim production deployment or to obscure unfinished adoption requirements.

## Efficiency reminders

1. **Work the adoption sequence, not the entire posture backlog.** Close demonstrated defects that threaten adoption invariants, especially verification-halt recovery. Record unrelated findings with severity and disposition instead of expanding the critical path automatically.
2. **Keep one primary workflow and one evidence record.** Use the repository's established artifacts; avoid competing trackers, repeated planning passes and speculative completion reports.
3. **Inspect before editing.** Read current guidance, status, scripts, tool versions, relevant logs and actual screens. Treat old handoffs and prototype assumptions as leads to verify. Preserve unrelated edits and configuration.
4. **Deliver vertical slices.** Connect one scope selection through the read model, panes and real endpoints, then generalize. Keep dock geometry independent of domain truth. Reuse existing graph, artifact, SSE, budget and condition components.
5. **Solve shared causes once.** Centralize Stage identity, policy resolution, admission and selection semantics. Do not copy three legacy reconcilers into depth-specific Stage variants or replace them with a giant depth switch.
6. **Make tests discriminate.** Reproduce defects before fixes; use focused fault injection or a meaningful mutation to show important regressions can fail. Avoid tests that merely repeat implementation logic. Check that new tests actually execute.
7. **Use the cheapest sufficient check first.** Start with focused contracts and deterministic fixtures, then broaden when changed behavior warrants it. Run one heavy Kind suite at a time. Inspect the shipped image digest before attributing unchanged behavior to a failed fix.
8. **Stop repeating uninformative experiments.** After three failed attempts reassess the hypothesis. A passing rerun does not explain an intermittent failure. Capture transient status before TTL or namespace cleanup.
9. **Bound everything that can grow.** Set concrete decomposition limits, test workloads, log/event buffers and saved-layout validation. Keep telemetry coverage honest rather than inventing totals to fill a panel.
10. **Protect momentum and user attention.** Resolve routine implementation choices within the accepted contract. Ask only for material missing decisions or environment-required approval. Do concrete reviewable work before approval requests. Do not deploy, publish or introduce browser write capabilities by implication.
11. **Use existing local tools and batch independent reads.** Prefer `rg`, direct commands and exposed integrations. Avoid new wrappers or dependencies without a demonstrated need. Delegate only when explicitly authorized and independently useful; keep context-dependent UI debugging local.
12. **Report evidence, not optimism.** Keep updates concise: what is proven, what failed, and what the next check resolves. Mark partial implementation honestly and continue until all in-scope acceptance criteria are satisfied.
