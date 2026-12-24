---
phase: quick
plan: 261007-myf
type: execute
wave: 1
depends_on: []
files_modified:
  - dashboard/web/src/workbench/identity.ts
  - dashboard/web/src/workbench/identity.test.ts
  - dashboard/web/src/workbench/Workbench.tsx
  - dashboard/web/src/workbench/Workbench.test.tsx
  - docs/design/tide-reimagined/adoption-record.md
autonomous: true
must_haves:
  truths:
    - Project-only canonical and legacy links resolve from successfully fetched Project inventory into immutable namespace/UID selections
    - Ambiguous names, stale supplied UIDs, malformed resource/dispatch identity and unavailable inventory produce useful errors without name-based reassignment
    - Exact Stage/Task/dispatch links, Back navigation, pane pins and local geometry retain their established behavior
  artifacts:
    - path: dashboard/web/src/workbench/identity.test.ts
      provides: Discriminating link-resolution identity regressions
    - path: dashboard/web/src/workbench/Workbench.test.tsx
      provides: Inventory lifecycle and navigation regressions
    - path: docs/design/tide-reimagined/adoption-record.md
      provides: Chronological A13/A18 verification with real-backend browser evidence
---

<objective>
Restore Project-only workbench entry links while retaining immutable run identity and the existing coordinated pane/navigation contract. The parent observed the real installed dashboard showing all panes unselected for a Project-only URL whose exact name, namespace and UID are present in fetched inventory.
</objective>

<context>
@AGENTS.md
@CLAUDE.md
@.planning/STATE.md
@docs/design/tide-reimagined/adoption-goal.md
@docs/design/tide-reimagined/proposal.md
@docs/design/tide-reimagined/acceptance-verification.md
@dashboard/web/src/workbench/identity.ts
@dashboard/web/src/workbench/identity.test.ts
@dashboard/web/src/workbench/Workbench.tsx
@dashboard/web/src/workbench/PaneSnapshot.test.tsx
@dashboard/web/src/lib/projects.ts

The current adoption documents supersede historical fixed hierarchy guidance. The proposal's canonical route includes Project and namespace without requiring resource parameters. A13 requires canonical/legacy links and Back to preserve identity and geometry; A18 preserves legacy links. Current selectionFromURL requires a fully qualified resource, and Workbench's fallback explicitly skips any URL containing project, so Project-only links never resolve. useProjects distinguishes loading and errors but retains old rows during refetch: retained rows are not proof of a successful current fetch. Keep this a focused frontend correction; no API scaffolding, hierarchy redesign, cluster changes or new tracking system.
</context>

<tasks>

<task type="auto">
  <name>Task 1: Specify and implement inventory-backed Project-link resolution</name>
  <files>dashboard/web/src/workbench/identity.ts, dashboard/web/src/workbench/identity.test.ts</files>
  <action>
Add a small typed URL-resolution contract distinguishing unscoped, awaiting inventory, resolved and invalid/unavailable links; retain or adapt selectionFromURL so existing exact callers remain safe. Write regressions first and demonstrate that the Project-only cases fail against current behavior.

Resolve Project-only links only from successfully loaded authoritative inventory. With namespace, require matching namespace and Project name; supplied projectUid must match that live incarnation. Without namespace, require exactly one matching Project name across inventory before applying any supplied UID check; do not use a UID to excuse an ambiguous name. Require an actual inventory UID, never manufacture one. Empty inventory, absent matching run, absent UID, stale supplied UID, load failure and ambiguous matching rows have useful distinct messages. Initial loading stays pending rather than declaring not found.

Keep fully qualified Stage/Task/dispatch links on their exact identity path. Explicit resource or dispatch parameters must be complete and valid; never discard partial/invalid identity and fall back to Project-only resolution. Include orphan container/pod/job identity, unknown kinds, mismatched Project resource UID/name, and partial kind/resource/uid cases. Unscoped links remain distinguishable from invalid scoped links.

Cover exact Project name/namespace with and without UID; unique name without namespace; duplicated names across namespaces; exact namespace disambiguation; stale UID despite a same-name replacement; missing run/UID; unavailable inventory; malformed scope/dispatch; and unchanged exact resource/dispatch round trips. Use input/output assertions that prove wrong-run selection cannot occur.
  </action>
  <verify>From dashboard/web, inspect current Node/npm versions and run npm test -- src/workbench/identity.test.ts. Retain initial failing output and passing executed counts.</verify>
  <done>Project-only links resolve only under the stated inventory rules, invalid identities are explicit, and exact existing selections still round trip.</done>
</task>

<task type="auto">
  <name>Task 2: Connect URL resolution to Workbench inventory and browser history</name>
  <files>dashboard/web/src/workbench/Workbench.tsx, dashboard/web/src/workbench/Workbench.test.tsx</files>
  <action>
Use the resolver for initial entry and popstate, reacting to the current URL and inventory lifecycle without interpreting a null parse as an ordinary empty selection. Show link errors with role=alert; pending inventory has useful loading text. Errors must not auto-select the first Project. Preserve automatic first-run selection only for the genuinely unscoped workbench.

After successful Project-only resolution, bind immutable Project identity and normalize the current history entry through replaceState/selectionURL, preserving layout query data and avoiding an extra Back entry. This prevents later inventory refreshes or same-name replacement from rebinding the resolved run. Explicit user Project selection continues to push history and clears link errors. Back/Forward resolves the URL being visited, including Project-only entries; it never rewrites a later entry from stale effects. Retained inventory on loading/failure cannot establish a new link resolution. Existing exact selection continues to expose its snapshot/identity error instead of borrowing a replacement run.

Do not remount DockLayout or reset stored geometry, pane pins, search, graph state or log buffers as a side effect of resolution. Add mounted Workbench regressions with controlled inventory and pane/snapshot boundaries: delayed successful Project-only resolution; unavailable inventory followed by explicit recovery; ambiguous/stale/partial links produce alerts and no wrong snapshot request; successful normalization; exact Stage/Task/dispatch preservation; and Project switch followed by Back to the original immutable identity with layout/pins retained. Reuse existing testing patterns and keep existing PaneSnapshot pin regressions passing.
  </action>
  <verify>From dashboard/web, run focused identity/Workbench/PaneSnapshot tests, then npm test, npm run lint and npm run build. Inspect full exit codes and actual test counts.</verify>
  <done>The observed blank Project-only entry is corrected, invalid links explain the problem, and history/pins/layout preserve identity without a replacement-by-name path.</done>
</task>

<task type="auto">
  <name>Task 3: Verify production browser behavior against the installed backend and retain evidence</name>
  <files>docs/design/tide-reimagined/adoption-record.md, .planning/quick/261007-myf-resolve-legacy-workbench-project-links-t/261007-myf-SUMMARY.md</files>
  <action>
Parent owns browser observation/debugging and real-backend verification. Inspect the established frontend serving path, installed backend inventory and existing browser tools; serve the changed production frontend against the real local tide backend without substituting fixture responses. Reopen the exact previously failing Project-only URL and capture authoritative inventory name/namespace/UID plus rendered selection and panes.

Exercise canonical Project+namespace links with and without supplied UID; unique legacy name-only link; stale supplied UID and malformed dispatch link errors; exact Stage, Task and dispatch links; an explicit Project switch then Back; and pin visibility/geometry preservation through navigation. Use deterministic frontend regressions for ambiguous names when real inventory lacks duplicate names; label that scope honestly. Capture desktop at 1440×960 and 1280×800 and mobile at 390×844 for the selected Project entry and error presentation, and inspect browser console errors. Avoid creating runtime objects or mutating cluster/Docker settings merely to verify this frontend fix.

Append one chronological adoption-record entry linking A13/A18, before/after observation, exact frontend revision/build and backend identity, commands/counts/exits, browser procedure, captures and remaining limitations. Do not claim the entire adoption goal complete from this slice. Complete the existing quick summary/state bookkeeping through the parent workflow; preserve unrelated local edits and artifacts.
  </action>
  <verify>Browser interaction record and captures show matching real inventory UID, populated selected panes, useful fail-closed errors, exact links and Back/pins/layout behavior; all frontend check exits are recorded.</verify>
  <done>The demonstrated Project-only defect has real-backend browser proof and durable A13/A18 evidence; broader outstanding adoption work remains explicitly outstanding.</done>
</task>

</tasks>

<success_criteria>
The formerly blank real Project-only link selects the intended live run; wrong, ambiguous, unavailable or malformed links never select another run; exact resource/dispatch selection and history/layout/pins continue to work. Focused regressions discriminate the original defect, required frontend checks pass, and browser verification is retained against the real installed backend.
</success_criteria>
