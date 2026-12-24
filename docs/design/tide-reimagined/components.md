# TIDE workbench component and class contract

Current contract for the adjustable IDE-style revision. Supersedes the earlier page-first component inventory. These are proposed React component names and semantic CSS hooks; the [HTML concept](concept.html) is a self-contained fixture prototype, not proof of production integration.

## Composition

```text
WorkbenchShell .tide-workbench
  SkipLink .tide-skip
  WorkbenchToolbar .tide-toolbar
    ProjectScope .tide-toolbar__scope
    ResourceSearch .tide-toolbar__search
    LayoutMenu .tide-layout-menu
    UtilityMenu .tide-toolbar__utilities
    DataFreshness .tide-freshness
  RunSummary .tide-run-summary
  DockLayout .tide-dock
    PanelFrame .tide-panel [type=explorer]
      ProjectExplorer .tide-explorer
    ResizeSeparator .tide-resize
    PanelFrame .tide-panel [type=workflow]
      WorkflowCanvas .tide-workflow
        WorkflowModeSwitch .tide-workflow__modes
        PlanningGraph | ExecutionGraph
        DependencyList .tide-workflow__list
    PanelFrame .tide-panel [type=agents]
      AgentRoster .tide-agents
    PanelFrame .tide-panel [type=logs]
      LogConsole .tide-logs
    PanelFrame .tide-panel [type=activity]
      ActivityStream .tide-activity
    PanelFrame .tide-panel [type=budget]
      BudgetBreakdown .tide-budget
    Selectable utility PanelFrames
      EvidenceInspector .tide-evidence
      DeliverablesPanel .tide-deliverables
      ProjectSettings .tide-settings
      TelemetryInspector .tide-telemetry
  OverlayHost .tide-overlays
  StatusRegion .tide-status-region
```

Six panels are visible in the default desktop composition. Utility panes do not require leaving the workbench. Target domain containment is Project → Stage → optional nested Stages → Tasks; dock hierarchy is only layout. The Milestone → Phase → Plan hierarchy and its read adapter are removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)); the workbench refuses a legacy-topology Project. Waves are derived execution groups.

The production Evidence pane currently composes `ScopeInspector` and
`ArtifactViewer`. The inspector reads `/projects/{name}/inspector` with namespace,
Project UID and scope UID, and refreshes every five seconds. It exposes native
conditions (including observed-generation freshness), configured boundary policy
and its source, and the controller-resolved authored verification contract.
Installation verification defaults and additional runtime holds are not resolved
by this endpoint. Spec generation is not an artifact revision. The artifact
reader separately supplies branch, commit and path provenance. `ApprovalHandoff`
offers a selectable and copyable exact `tide approve stage/<name>` command only
for a pending Stage revision with the required Project UID anchor; it fences the
Stage generation, revision and plan digest. Copy feedback never changes
observed approval state; an existing signal or unavailable identity has an
explanation instead of an action. Acceptance and the remaining operator
handoffs are still required work.

## Naming and identity

Use PascalCase for React components and BEM semantic classes (`tide-block`, `tide-block__element`, `tide-block--variant`). Use native states and ARIA where applicable; use `data-state` for domain values and `data-panel-type` for pane type. Tailwind may implement layout/tokens while retaining these semantic hooks.

`ResourceKey` includes namespace, Project name/UID, native kind, resource name and immutable UID. The production identity foundation in `dashboard/web/src/workbench/identity.ts` requires UIDs; older payloads with missing identity are reported as gaps rather than assigned name-derived UIDs. `DispatchKey` additionally identifies Job name/UID, Pod name/UID as a pair when available, and attempt where available; infrastructure attempt and verification iteration are distinct. `Snapshot<T>` contains source, fetched time, coverage, freshness and error. Display titles never become query keys.

`WorkbenchSelection` coordinates selected scope/resource/dispatch across panes. A pinned pane records an explicit independent scope and shows it in its header. `DockLayoutState` stores panel identity/type, region/order, dimensions, hidden/focused state and layout version. Store geometry/preferences separately from server-owned domain state.

In production, each pinned pane owns a bounded Project snapshot read lifecycle.
It keeps the matching shared snapshot while its initial read is pending, continues
reading its original Project after shared selection changes, and surfaces its own
read failures. Unpinning cancels that read and returns the pane to the shared
snapshot. Following panes share one Project snapshot; pin labels include Project
namespace/name and selected resource. Pins remain local to the current workspace.

## Core components

The production execution view now includes `ExecutionCanvas`, using the existing
React Flow dependency. Nodes use immutable Task UIDs, columns use server-derived
waves, and directed edges use expanded Task prerequisites. It supports pan, zoom,
fit and coordinated selection highlighting. Ordinary data refreshes preserve the
viewport; changing Project identity resets it. Wave and dependency lists remain
available for keyboard inspection. This does not imply that dependency readiness
overrides gates, budgets or concurrency limits.

| Component | Class and elements | Responsibility and required states |
| --- | --- | --- |
| `WorkbenchShell` | `.tide-workbench` | Viewport shell, main landmark, scope and selection providers; no fabricated domain state; compact responsive mode when pane minimums cannot fit |
| `WorkbenchToolbar` | `.tide-toolbar`, `__scope`, `__search`, `__utilities` | Project/namespace selector, search, layout and utilities; selected scope remains visible; one-click pane access |
| `RunSummary` | `.tide-run-summary`, `__metric`, `__value`, `__label` | Immediately visible counts, gates and monetary totals with units and coverage; distinguish task-derived work counts from agent inventory; unknown never zero |
| `DockLayout` | `.tide-dock`, `--compact`, `--focused` | Resizable regions, panel minimums, ordering and saved geometry; default six visible; hide/show/focus restore preserves selection |
| `PanelFrame` | `.tide-panel`, `__header`, `__title`, `__scope`, `__actions`, `__body` | Named region, stable header and independently scrolling body; pane type, focus/hide controls, source scope, loading/stale/error states |
| `ResizeSeparator` | `.tide-resize`, `--horizontal`, `--vertical` | Pointer capture and keyboard resizing; separator role/orientation/label and current size value; min/max constraints; no accidental text selection |
| `ProjectExplorer` | `.tide-explorer`, `__tree`, `__row`, `__state` | Five-level containment tree; expansion independent from selection; keyboard tree navigation; status/gate text; selects coordinated ResourceKey |
| `WorkflowCanvas` | `.tide-workflow`, `__modes`, `__canvas`, `__controls`, `__list` | Explicit Planning/Execution mode; stable selection/viewport; typed relationships and textual alternative; fan-out/reducer/current verification/gate representations grounded in data |
| `AgentRoster` | `.tide-agents`, `__table`, `__row`, `__role`, `__state` | Dispatch identity, resource, role, state, attempt, elapsed and source availability; single click selects logs/context; task-derived and full-inventory coverage distinguished |
| `LogConsole` | `.tide-logs`, `__toolbar`, `__source`, `__viewport`, `__line` | Selected task/dispatch stream, timestamps, follow/pause/filter, bounded buffer; loading/streaming/paused/reconnecting/ended/unavailable/error; no stale source masquerading as new selection |
| `ActivityStream` | `.tide-activity`, `__toolbar`, `__event`, `__time`, `__subject` | Domain events separate from emitted logs; independent filters/follow; current-session coverage and source timestamps; select subject without resetting layout |
| `BudgetBreakdown` | `.tide-budget`, `__totals`, `__table`, `__row`, `__coverage` | Settled/reserved/allocated/cap by scope; explicit units and missing attribution; avoid parent/child double count; one-click exact envelope inspection |
| `EvidenceInspector` | `.tide-evidence`, `__provenance`, `__content`, `__verification`, `__handoff` | Artifact path/ref/commit, source conditions, current verification and exact gate scope; absent/materializing/error/stale/available; CLI handoff distinct from execution |
| `DeliverablesPanel` | `.tide-deliverables`, `__revision`, `__states`, `__manifest`, `__actions` | Produced/vetted/shared-exported/deployed dimensions; revision-bound evidence; capability-labeled vet/share/export/deploy utilities; no implied PR/merge/deploy |
| `LayoutMenu` | `.tide-layout-menu`, `__presets`, `__panels`, `__saved` | Presets, named save/restore locally, panel show/hide, reset; current layout and local persistence explicit; restore after malformed/obsolete saved schema |

## Workflow subcomponents

| Component | Class | Contract |
| --- | --- | --- |
| `WorkflowModeSwitch` | `.tide-workflow__modes` | Planning/Execution stays explicit; preserve mode in route/preferences; accessible selected state |
| `ResourceNode` | `.tide-workflow-node` | Scoped identity, role, state, source evidence; selected/focused/held/failed/unknown states |
| `DependencyEdge` | `.tide-workflow-edge` | Typed prerequisite relationship; direction clear; never use the same meaning for containment |
| `WaveGroup` | `.tide-wave` | Derived assignment and members; unassigned distinct from zero; not drag-editable scheduling |
| `FanoutGroup` | `.tide-fanout` | Group membership and independent branches; distinguish generic parallel work from qualified tidepool metadata |
| `ReducerNode` | `.tide-reducer` | Strategy/minimum success/winner when supplied; missing winner is not inferred success |
| `VerificationLoop` | `.tide-verification-loop` | Current iteration/max/decision; schematic explanation labeled separately from observed iteration history |
| `GateMarker` | `.tide-gate` | Exact condition and scope; inspection opens evidence/handoff; approval never marks unfinished children complete |
| `DependencyList` | `.tide-workflow__list` | Keyboard-readable node/prerequisite/dependent alternative with equivalent inspection capability |

## Shared primitives and utilities

- `DataFreshness` (`.tide-freshness`): separate connection and snapshot age; preserve last-known values with timestamp.
- `StatusLabel` (`.tide-status`): text/icon/color, raw state available; ordinary waiting distinct from failure.
- `CliHandoff` (`.tide-cli-handoff`): exact command, namespace/scope and effects; available/copying/copied/failed states; copied never resolves a gate.
- `VerificationSummary` (`.tide-verification`): latest reported decision/findings/iteration; absent is not pass and is not historical completeness.
- `ArtifactProvenance` (`.tide-provenance`): branch, commit, path, source and immutable identity where available.
- `CapabilityNotice` (`.tide-capability`): unavailable source/integration or future action explained inline without an inert control pretending to work.
- `ProjectSettings` (`.tide-settings`): outcome/repo/models/gates/reference names; never credential values; read-only unless a future write capability is explicit.
- `TelemetryInspector` (`.tide-telemetry`): optional history, configuration/error/no-data distinction, trace links when valid.
- `SharingControls` (`.tide-sharing`), `ExportManifest` (`.tide-export`), `DeploymentHandoff` (`.tide-deployment`): future capability-based utilities with revision, operation scope and observed status.

## Route and layout ownership

Canonical route: `/workbench?project=:project&namespace=:namespace&layout=:layout`. Optional selected resource/mode parameters must preserve full identity. Legacy detail links resolve into a pane selection; ambiguous names must not guess namespace. Old page categories are pane types/presets, not mandatory navigations.

The route owns shareable scope and selection. Dock state owns geometry; server snapshots own truth. Log/event buffers are bounded session state, not an audit store. Local layouts must not persist secrets or copied credential-bearing commands. Browser Back restores meaningful selection without resetting geometry. Scope changes cancel old queries/subscriptions and visibly reset dependent source identity before new data arrives.

The prototype can use fixture interactions and local storage to demonstrate this contract. Production layout persistence needs schema versioning, validation and a fallback default. Shared layouts and cross-device persistence require a service and user identity; local storage does not provide collaboration.

## Source capability boundaries

Existing GET routes support projects/hierarchy, execution task cards, task details, task logs, project events, artifacts, settings, current budget summaries and optional historical telemetry. Existing execution cards include tidepool provenance. These can support the first workbench without browser mutations.

A normalized agent roster across planner/executor jobs, per-agent cost ledger, complete loop history, durable event history, shared review ownership and deployment operations need additional contracts. Synthetic rows in the concept are illustrative. Do not label filtered task rows “all agents” or current-session events “audit history.”

The backend's zero-mutation contract remains in force. Native approve/resume/cancel/cull/rescope/budget/create actions require identity, authorization, version checks, audit and new routes. Current approval targets a project and discovers an awaiting child; copied commands must not imply unsupported selected-node precision.

## Existing implementation reuse

| Existing component | Workbench destination |
| --- | --- |
| `PlanningDAGView`, `ExecutionDAGView`, `GlobalExecutionDAGView` | `WorkflowCanvas` adapters with typed modes, stable selection and list equivalent |
| `TaskDetailDrawer`, `NodeDetailPanel` | `EvidenceInspector` and roster/context adapters; details no longer force separate page navigation |
| `ArtifactViewer` | Evidence body with source/absence/error states retained |
| `ApproveStrip`, `OversightSection`, `ClipboardCopyAction` | `CliHandoff` with truthful scope and effects |
| `BudgetEnvelopeSection`, `ProjectSettingsPanel` | `BudgetBreakdown` and settings utility |
| `PodLogStreamer` | Persistent `LogConsole` with bounded retention and explicit source identity |
| `StatusBadge`, `ConditionBadge` | Shared status/reason adapter |
| `TelemetryView`, `PhoenixTraceLink` | Telemetry utility and contextual trace evidence |
| `ConnectionStatusIndicator`, SSE hooks | Freshness and separate log/event stream controllers |

## Accessibility and acceptance

- Default desktop opens six visible panes and immediate counts/budget detail; no compulsory navigation to logs or events.
- One click on agent/task/event opens or updates its inspectable context; scope is always explicit.
- Panels have named regions, visible focus and independent scroll. Keyboard pane switching does not traverse every streamed line.
- Separators resize by pointer and keyboard with min/max limits, orientation and value text. Focus/hide have accessible restore actions.
- Compact mode keeps every pane reachable in one selection; no unreadable compression or page-level horizontal overflow.
- Graph/list interactions preserve equivalent resource and dependency access; motion honors reduced-motion preferences.
- Streams do not flood live regions. Critical state stays visible inline; log pause and domain pause are separate operations.
- Layout save/restore/reset is reversible and does not mutate run state; invalid local state recovers to six-pane default.
- Counts/costs expose coverage and unavailable values; task attempts and verification iterations are distinct.
- Clipboard success, operation acceptance and observed domain effect remain distinct states.
- Sharing/export/deployment bind to revision and declared capability; unknown integration state is not rendered as success.

## Production relationship diagrams — 2026-09-14

The workbench, which then read the since-removed legacy hierarchy, provided
separate Containment, Planning and Execution views. Containment draws validated native ownership; Planning draws uniquely
resolved declared prerequisites; Execution uses the controller's expanded Task
read graph. Node selection uses the immutable scoped resource key. Current native
kind/state remain visible. These diagrams do not infer scheduling authorization.

Containment/planning canvases retain their viewport across snapshot updates and
reset for a different Project identity. Their rendering is bounded at256 scopes
and1024 links with explicit truncation notice and complete textual alternatives.
Cycles remain visible with an ordering warning. Unresolved or ambiguous planning
references remain in the list and are omitted from the diagram. Dense mobile
layouts support zoom/fit plus the dependency list. Persisting relationship mode
across reload and complete Stage-specific gate/loop representations remain open.
