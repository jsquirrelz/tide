# TIDE workbench proposal

Design revision · 13 September 2026 · Product and interaction proposal; the companion HTML uses illustrative data and does not connect to a cluster.

Note 2026-12-22: this proposal predates Stages. Its Project → Milestone → Phase → Plan → Task explorer and legacy links describe a hierarchy that is now removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)); the production workbench explores Project → Stage → optional nested Stages → Tasks.

[Interactive workbench](concept.html) · [Site map](sitemap.html) · [Component contract](components.md) · [Revision findings](research/workbench-revision.md)

## Direction

TIDE should be an **adjustable engineering workbench for orchestrating autonomous software delivery**. The opening workspace shows the project structure, changing workflow, agent roster, selected agent logs, event stream and budget breakdown together. These are persistent working instruments, not summaries separated across pages. Inspecting an object takes at most one click; changing panel size never discards its selection or stream position.

This revision supersedes the earlier sparse briefing and page-oriented proposal. The user explicitly requested an IDE-style interface with configurable windows and immediate operational depth. The dark mineral surfaces and sea-green accent remain; the information density, spatial model and interaction priorities change. There is no compulsory “Now” page, overview detour or hidden logs tab. Neutral operational language replaces encouraging or promotional copy.

The intended audience is technically minded systems thinkers working individually and together: steering concurrent agents, understanding dependencies, controlling investment, and vetting, sharing, exporting or deploying deliverables. Their central requirement is to correlate changing evidence across multiple surfaces without rebuilding context after each navigation.

## Process and evidence

1. Inspect TIDE's concepts, current dashboard API, domain types and CLI semantics. Preserve typed planning/execution graphs, derived waves, human gates and inspectable artifacts.
2. Observe the current interface through repository screenshots and a local fixture render. Separate source inspection and synthetic UI behavior from production evidence.
3. Develop an initial outcome/attention/evidence proposal and make it reviewable as an interactive concept.
4. Incorporate the user's rejection of sparse navigation: place operational detail in six simultaneous adjustable panes; make selection coordinated and layouts configurable.
5. Define the workbench, route/pane map, component classes and honest capability boundaries together. Keep independent research artifacts recoverable throughout.
6. Visually verify the revised prototype, exercise resizing, selection, layouts and keyboard interaction, and record results separately from this design specification. Real integrations require application implementation and isolated-cluster verification.

Research artifacts: [product model](research/product-model.md), [interface audit](research/interface-audit.md), [site map notes](research/sitemap-notes.md), and [revision record](research/workbench-revision.md). Earlier exploratory notes are historical when they conflict with this proposal. Research agents wrote findings first and updated their files as they worked; the revision uses the same recovery practice.

## Inspiration and justification

| Inspiration | Relevant property | TIDE interpretation |
| --- | --- | --- |
| An IDE workbench | Persistent project tree, editor, console and movable working regions | Adjustable panes keep workflow, logs, events and costs simultaneously observable; saved layouts support different jobs |
| Engineering instrumentation | Exact values, shared scope, timestamped signals | Counts and budgets show units, source, freshness and coverage; the event stream and log console remain distinct |
| A debugger | Selecting an execution object coordinates several inspectors | One agent/task selection highlights its workflow location, filters its logs and exposes matching spend/evidence |
| Engineering drawings | Stable structure with explicit relationship types | Containment, planning prerequisites and execution dependencies use distinct encodings; dynamic changes preserve the user's spatial reference |
| TIDE's water identity | Flow, boundaries and intervals | Restrained accent and fine flow traces convey activity; labels explain real state rather than introducing nautical navigation vocabulary |

These are interaction analogies, not claims that any specific commercial product has a particular current feature. The proposal retains outcome and evidence as semantic anchors while giving operators the density and control they requested.

## Workbench anatomy

A compact top toolbar holds project/namespace scope, resource search, layout controls and connection state. Directly below, a run summary shows the actual available counts and monetary totals: running/queued/completed/failed work, gates, settled spend, reserved spend and cap. Definitions accompany counts; an inferred task count must never be labeled a measured agent count. Unknown values use an explicit unavailable state.

The default desktop layout contains six visible panes:

| Pane | Visible immediately | One-click inspection |
| --- | --- | --- |
| Project explorer | Project → milestone → phase → plan → task tree, states and gate markers | Select a resource to focus the workflow and relevant evidence |
| Workflow | Explicit Planning/Execution switch, dependencies, parallel fan-out, derived waves, gates and supported verification/reduction structure | Select node/edge to show its reason, provenance and related running work |
| Agents | Rows with identity, assigned resource, role, state, attempt and elapsed time where known; clear aggregate counts | Select a row to bind logs and detail to that agent/run |
| Logs | Selected agent/task identity, timestamped log lines, stream state, follow/pause, search and bounded retention | Select a resource link or source reference without losing retained lines |
| Activity | Timestamped domain events, source/resource and state transition, independent of logs | Select event to highlight its subject and open source evidence |
| Budget | Project and subtree settled/reserved/allocated/cap values, remaining capacity when derivable, model/provider dimensions when supplied | Select scope to inspect its exact envelope and command handoff |

The explorer is narrow, workflow is the largest area, and roster/logs/activity/budget receive enough height to show multiple real rows immediately. Each pane has a fixed compact header and independently scrolling body. The layout fills the viewport; resizing redistributes space instead of forcing a document-length dashboard. Panel minimums prevent unusable slivers, and focus mode temporarily expands one pane with a single restore action.

## Adjustable layout contract

Panel headers offer focus, hide and pane-type selection. Separators resize adjacent regions with pointer or keyboard. The Layout menu offers a default all-six arrangement and job-oriented presets Monitor, Debug and Review; these presets change geometry and selected utilities, not domain state. Users can save named layouts, restore and reset layouts locally. Hidden panels remain reachable through persistent panel shortcuts in one action and retain selection when restored.

The initial six panes are never hidden behind tabs on a desktop viewport large enough to meet minimums. At smaller widths, explicitly switch to a compact workspace with a visible panel selector; do not shrink text or present clipped faux windows. The prototype stacks independently scrollable panes on mobile and provides persistent one-click panel shortcuts plus optional focus mode. A production compact mode can show one pane at a time with all six choices always reachable. Desktop simultaneity and mobile one-click access are distinct responsive contracts.

The prototype saves panel regions/order, relative dimensions, hidden state and preset identity. Focus is temporary and excluded from persistence. Scoped selection is reflected in the illustrative URL; persisting additional scope/mode preferences is part of the production contract. It does not store credentials, authoritative run status, or unbounded log/event buffers. Device-local saves must be labeled as such. Shared durable layouts and collaborative presence require a persistence and identity service.

## Coordinated selection and dynamic workflows

Selecting an agent row, task node, event or explorer item updates a shared, scoped selection. Related panes show the same resource, namespace and run/attempt identity. The log header always identifies its source; an unavailable source produces an explicit state rather than silently showing another agent's output. Optional pane pinning allows comparison without losing the primary selection; pinned scope remains labeled.

Planning and Execution are explicit modes within the Workflow pane. The planning hierarchy is not itself proof of planning prerequisite edges. Only available edges are drawn as dependencies; containment uses its own visual relation. Execution waves are computed groups, never an editable sixth hierarchy level. Cross-scope prerequisites remain inspectable.

Dynamic workflow rendering should express ordinary serial work, parallel fan-out, tidepool siblings, a reducer and selected winner, human gates, and verify/repair cycles where evidence supports them. Existing execution responses expose tidepool group/role/winner/reduction metadata. Current task verification data provides the latest iteration summary, not a complete historical loop. A schematic “verify → repair → verify” may explain the contract, but a purported observed iteration trace needs new history data.

Graph updates should preserve viewport and node positions where possible. Highlight changed state without stealing focus, resetting zoom or sorting selected rows away. A paused view continues to label data freshness. Dependency lists provide a keyboard-readable equivalent to the graph.

## Logs, activity and agent identity

Logs and activity answer different questions. Logs expose the selected workload's emitted text; activity explains domain changes across the project. Both remain visible by default and each has its own pause/follow/filter controls and bounded retention. Domain events are not reconstructed from arbitrary log text.

The current backend supports per-task pod-log SSE and project event SSE, plus snapshots and execution details. It does not establish a complete agent-presence inventory, planner-wide log service or durable activity ledger. The first implementation must label task/pod-derived rows precisely. A richer Agents pane needs a normalized read model linking agent dispatch, role, job/pod, resource, attempt, model/provider, start/finish and stream availability. The fixture roster demonstrates the intended model, not an existing integration.

Connection state, data freshness and workload health remain separate. Preserve last-known data with timestamps during reconnects; refresh authoritative snapshots before claiming that copied commands or arriving events changed a gate.

## Budget depth

Display project cap and current spend alongside subtree envelopes. Distinguish settled costs, outstanding reservations and allocations; do not add overlapping parent/child totals. Remaining capacity is computed only when the applicable cap and spending semantics are known. Monetary units come from the source contract, and unavailable history never becomes zero.

Per-agent/per-model breakdowns are useful in the destination design, but need reliable attribution. Existing project/child budget reads support useful envelope accounting; they do not guarantee a complete per-agent cost ledger. Historical charts depend on optional Prometheus and should be selectable additions to the Budget pane. Its default numeric breakdown remains useful without telemetry.

Inspecting a row opens exact scope, source fields and the applicable CLI handoff in one click. Editing or moving budget from the browser is future write-API work; a copied command is not a completed allocation.

## Evidence and deliverable utilities

Evidence Inspector and Deliverables are selectable pane types, available from the toolbar or a relevant object in one click. Opening them can replace a chosen pane or use a temporary inspector; the previous layout is recoverable. Users can save a review layout with workflow, evidence, deliverables and budget together.

Evidence includes artifact path, branch/commit, conditions, available verification summary and trace destination. Review context identifies the exact gate and scope. The current control is “Copy approval command”; successful copying leaves the gate pending. Current project approval discovers an awaiting child, so the interface must disclose ambiguity rather than promise unsupported selected-node approval.

Deliverables supports vetting, sharing, export and deployment as distinct operations. Produced, vetted, shared/exported and deployed are independent states. Existing completion/push evidence can expose a branch/commit; it does not prove a PR exists, code merged or an application deployed.

Future shared review binds decisions to an immutable revision and explicit reviewer identity. Future sharing specifies access and recipient scope; a copied existing link grants no new access. General delivery-bundle export requires a manifest and exclusion contract and is distinct from the existing planner-envelope export/import workflow. Deployment requires an adapter, target environment, immutable artifact/revision, prerequisites, approval and observed operation status. These utilities may be designed now but cannot be presented as working integrations without corresponding services.

## High-fidelity site and pane map

The canonical route is `/workbench?project=:project&namespace=:namespace&layout=:layout`. Project and namespace are required for a scoped run; the unscoped workbench provides project selection. Layout is a local identifier until shared layouts exist. Optional selection parameters must include resource kind/name and run identity where available.

```text
/workbench
  Toolbar: Project scope · Search · Layout · Utilities · Connection
  Run summary: Work/agent counts · Gates · Settled · Reserved · Cap
  Dock layout [default: six simultaneous panes]
    Project explorer
      Project / Milestone / Phase / Plan / Task selection
    Workflow
      Planning | Execution
      Dependencies / Waves / Fan-out / Reducer / Verification / Gates
    Agents
      Roster / Selected dispatch / Source availability
    Logs
      Selected stream / Follow / Pause / Filter
    Activity
      Project events / Resource filter / Current-session coverage
    Budget
      Project total / Subtree envelopes / Attribution when available
  Selectable utility panes
    Evidence inspector: Artifact / Provenance / Verification / Gate handoff
    Deliverables: Vet / Share / Export / Deploy [capability-dependent]
    Project settings: Outcome / Repo / Models / Gates / Secret reference names
    Telemetry: Optional historical metrics / Trace links
    Project browser: Cross-project scope selection
  Layout menu
    Presets / Save locally / Restore / Hide-show / Focus / Reset
```

Former Overview, Reviews, Artifacts, Activity, Budget and Delivery pages become selectable pane compositions rather than navigation prerequisites. Legacy links should resolve into the equivalent scoped selection and pane; ambiguous namespace/name links require explicit resolution. Browser Back restores scope/selection without resetting the user's dock geometry. The companion site-map artifact should be read against this current route contract; earlier page-oriented research notes remain historical.

## Component vocabulary

The canonical implementation names are `WorkbenchShell`, `WorkbenchToolbar`, `RunSummary`, `DockLayout`, `PanelFrame`, `ResizeSeparator`, `ProjectExplorer`, `WorkflowCanvas`, `AgentRoster`, `LogConsole`, `ActivityStream`, `BudgetBreakdown`, `EvidenceInspector`, `DeliverablesPanel` and `LayoutMenu`.

Their semantic classes are respectively `.tide-workbench`, `.tide-toolbar`, `.tide-run-summary`, `.tide-dock`, `.tide-panel`, `.tide-resize`, `.tide-explorer`, `.tide-workflow`, `.tide-agents`, `.tide-logs`, `.tide-activity`, `.tide-budget`, `.tide-evidence`, `.tide-deliverables` and `.tide-layout-menu`. Detailed composition, state and accessibility contracts are in [components.md](components.md).

## Visual system and accessibility

Keep dark mineral backgrounds, subtle borders, a sea-green interaction accent, clear status colors with text/icon support, and tabular numeric values. Use compact spacing and restrained headings. Main data text should remain comfortably readable; density comes from efficient structure rather than tiny type. Logs use a monospace face and independent horizontal scrolling where wrapping would destroy meaning.

Pane headers and toolbar remain visually stable. Use visible focus rings, named region landmarks, keyboard-operable tree rows, graph/list equivalence and proper separator semantics. Resize controls need accessible orientation/value text and keyboard increments. Moving focus between panes must not require tabbing through every log line. Streaming additions should not flood screen-reader announcements; announce stream state and selected summaries instead.

Reduced motion disables decorative flow movement and nonessential transitions. Color never solely communicates failure, gate or completion. Hide/focus/reset actions preserve a keyboard path to restore panels. Empty, loading, stale, reconnecting, unsupported and failed states remain distinguishable in every pane.

## Capability and implementation stages

| Stage | Deliverable | Boundary |
| --- | --- | --- |
| 1: Adjustable read-only workbench | Six panes, shared resource selection, logs/events, current budget envelopes, typed workflow, local layouts, evidence and truthful CLI handoff | Existing reads plus frontend work; roster must honestly describe task/pod-derived coverage |
| 2: Complete operational read models | Normalized agent inventory, planner/executor streams, reliable per-agent spend, retained workflow/verification history, scalable activity and attribution | New read endpoints, correlation, persistence and source contracts |
| 3: Shared control and delivery | Shared layouts/review ownership, native decisions/budgets/rescope, version-bound sharing/export, deployment adapters | Identity, authorization, write APIs, conflict handling, audit, idempotency and observed operation lifecycle |

The current dashboard is GET-only with a route test enforcing zero mutations. Native controls require an explicit architecture change. Reject parks new dispatch and drains in-flight work; cancel deletes; cull is irreversible; rescope may terminate and replace a subtree; resume and retry-failed are distinct. A common-looking button must not erase these differences.

Reuse the existing React/TypeScript/Tailwind and graph stack. Separate dock geometry from domain queries; keep query keys scoped and cancel stale selection requests. Adapt current artifact, logs, budget, conditions and graph components rather than rewriting their domain behavior. Implement resize/focus/layout persistence as a bounded frontend concern; avoid introducing a second source of domain truth in local storage.

## Validation and acceptance

The prototype is a design artifact with illustrative values, not runtime evidence. Verify desktop renders with all six panes visible; inspect the revised responsive layout and interactions separately. Before production, use an isolated environment with real read endpoints and deliberately missing/stale/failed sources.

| Task | Proposed acceptance criterion |
| --- | --- |
| Open a run | Agent/work counts, workflow, logs, events and budget detail visible immediately on desktop |
| Inspect an agent or task | One click binds the correct scoped logs and contextual evidence |
| Explain a changing workflow | Can distinguish parallel siblings, prerequisite edges, reducer, gate and current verification state |
| Compare signals | Logs and domain events remain simultaneously readable and independently controllable |
| Inspect investment | One click reaches exact scope; settled/reserved/allocated are understood; missing attribution is explicit |
| Adjust workspace | Pointer and keyboard resize; hide/show/focus restore; local saved layout survives reload |
| Switch projects | No stale prior-project logs, counts or costs appear as current |
| Review or hand off delivery | Copy never implies execution; vet/share/export/deploy retain distinct meanings and capability labels |
| Recover a small-screen layout | All panes reachable in one selection; no unreadable compressed windows |

Assess time to evidence, selection errors, misread state, accidental scope changes and comprehension with individual operators and collaborating pairs. This workbench prioritizes operational density and spatial continuity; its success depends on truthful correlation, usable minimum pane sizes and stable updates, not on the number of numbers shown.

## Prototype verification scope

The current HTML demonstrates geometry changes, panel swapping, named local saves, coordinated log selection, pinning, filters, bounded simulated streams, three budget dimensions and inline evidence/delivery previews. It does not implement real agent or cluster subscriptions. See [verification record](research/verification.md) for measured browser checks and limitations.
