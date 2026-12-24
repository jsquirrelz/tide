---
phase: quick
plan: 261007-ok6
subsystem: ui
tags: [react, accessibility, workbench, vitest, keyboard, sse]
requires:
  - phase: 261007-myf
    provides: Inventory-resolved Workbench links and stable selection/history
provides:
  - Stable selected ancestry reveal that preserves explicit collapse during polling
  - Independent selection/log/activity status announcements with polite/off controls
  - UID-aware accessible status text and matching generated dashboard bundle
affects: [stage-adoption, workbench, A17]
tech-stack:
  added: []
  patterns: [stable identity reveal dependencies, status-only live regions, independent announcement controls]
key-files:
  created:
    - dashboard/web/src/workbench/LogConsole.test.tsx
  modified:
    - dashboard/web/src/workbench/ScopeExplorer.tsx
    - dashboard/web/src/workbench/ScopeExplorer.test.tsx
    - dashboard/web/src/workbench/Workbench.tsx
    - dashboard/web/src/workbench/Workbench.test.tsx
    - dashboard/web/src/workbench/LogConsole.tsx
    - dashboard/web/src/workbench/ActivityPane.tsx
    - dashboard/web/src/workbench/ActivityPane.test.tsx
    - cmd/dashboard/embed/dist
key-decisions:
  - Reveal selected ancestors on immutable selection/path changes rather than recreated snapshot Maps
  - Keep source-state status content separate from payloads, retention counts and polling timestamps
  - Keep log announcement preference outside the keyed exact stream
  - Use verified Tailwind sr-only identity text so same-name UID replacements change announcements without visible identifier clutter
requirements-completed: []
duration: 18min
completed: 2026-10-07
status: complete
---

# Quick 261007-ok6: Workbench keyboard collapse and controlled state announcements

**Explicit tree collapse survives snapshot refreshes, and selected scope/log/activity states have independent UID-aware polite/off announcements without streamed payloads.**

## Executor scope

Tasks 1–2 are committed and verified. Parent completed Task 3 with 52 actual-browser checks, screenshots, accessibility inspection, durable evidence and an explicit record of remaining A17 coverage. The focused quick task is complete; full A17 and the broader adoption goal remain unqualified.

## Task commits

1. Task 1 — `435b88991f80a0e4522c8f080d82f3ff13854127`: `fix(261007-ok6): preserve tree collapse across snapshot refreshes`
2. Task 2 — `f65f1f9b0914afdd74d79412ad7733fece43013f`: `feat(261007-ok6): control workbench state announcements`
3. Task 3 — parent browser/evidence qualification: 24 interaction + 28 dependency/ARIA/motion/responsive checks, both EXIT 0; durable scoped receipt and acceptance/state updates.

Both code commits used ordinary repository hooks. Chart checks correctly skipped these non-chart changes. Task 2 intentionally removes the old CSS asset in favor of its rebuilt hash, rotates the JS hash, and renames `LogConsole.test.ts` to `.tsx` while preserving its buffer regression. No other tracked files were deleted. No Go, API, dependency/lockfile, Docker recipe or cluster configuration changes were made.

## Verification

Private logs: `/tmp/tide-a17-20261007/executor`.

| Check | Actual result | Log |
| --- | --- | --- |
| ScopeExplorer regression on old implementation | EXIT 1; 1 failed / 4 passed | `task1-red.log` |
| ScopeExplorer after stable ancestry effect | EXIT 0; 5/5 | `task1-green.log` |
| Missing selection/log/activity semantics on old source | EXIT 1; 11 failed / 18 passed; 3 files | `task2-red.log` |
| Initial full frontend suite | EXIT 0; 518/518; 54 files | `full-test.log` |
| Same-name resource/Pod/paused-Project UID replacement regression | EXIT 1; 3 failed / 29 passed; 3 files; Node 22 | `identity-red.log` |
| Final focused source tests | EXIT 0; 37/37; 4 files; Node 22 | `task2-green-node22.log` |
| Final lint (`tsc -b`) | EXIT 0; Node 22 | `lint-node22.log` |
| Final supported `make dashboard-frontend` | EXIT 0; production build and 519/519 tests; 54 files; tracked embed copied | `dashboard-frontend-final.log` |
| Final supported `make verify-dashboard-freshness` | EXIT 0; independent production build, 519/519 tests; 54 files; full embed diff and telemetry marker PASS | `verify-dashboard-freshness-final.log` |
| Generated sr-only utility | EXIT 0; actual emitted CSS is absolute/1px/clipped/hidden overflow; no display:none or visibility:hidden | Inspected generated CSS |
| Source diff whitespace / lock and Go scope | `git diff --check` PASS; Go/lock/recipes unchanged | Git audit |

Initial focused/red/full/build commands used explicit npm 10.9.4 but its env-node shebang resolved the host Node 26.0.0. Inspection caught that runtime distinction. All final focused/lint and both final supported targets explicitly prepend the Node 22.22.1 installation to PATH, using npm 10.9.4, Vite 6.4.2 and Make 3.81. No test results from the initial runtime are mislabeled as Node 22. Earlier 518-test target runs remain in unsuffixed logs; the `-final` logs are authoritative for the final 519-test revision.

The tests cover the observed same-UID refresh/reorder/title/state case, parent focus/roving tab stop, new selection and arriving ancestry reveal; meaningful state changes; same-name UID replacement; announcement preference preservation; log connecting/connected/reconnecting and ended/source-error/idle-timeout; explicit reconnect and malformed/bounded error data; pause while buffering; payload/counter exclusion; and independent activity loading/follow/pause/unavailability. Actual native keyboard activation, accessibility-tree results, reduced motion and responsive screenshots are parent Task 3, not inferred from unit tests.

## Generated production assets

| Path | Bytes | SHA-256 |
| --- | ---: | --- |
| `cmd/dashboard/embed/dist/index.html` | 399 | `6dc093b24353e67629a089df3803a6a5fbc55e1a204832d3d53970022be579ff` |
| `cmd/dashboard/embed/dist/assets/index-DHoebbFA.css` | 41,830 | `35bfc91786661160b0f49579ea6cf5b2027f4d80655dd42764c695c291062e1b` |
| `cmd/dashboard/embed/dist/assets/index-Rm4C0WBx.js` | 1,119,100 | `ffb67c9c29f21b7244ff96f5d950ae5040973c1270f594b662b4af6b68eeee82` |

The lockfile remains `7afab524c923285a99995281070c5b0468532003532e074267aed668d60614fe`. Generated files came only from the supported Make target; no manual bundle edits. This revision is not included in an earlier retained canonical dashboard image and has not been imported, deployed or started in the cluster.

## Decisions and limits

- Serialized primitive ancestry changes trigger reveal. Equivalent polling snapshots preserve explicit collapse and keyboard focus.
- Named atomic status regions contain state and exact hidden identity; raw log/event content, counts and times remain outside live ancestors. Explicit `aria-live="off"` overrides implicit status behavior.
- Announcement controls are ordinary native checkboxes, independent of data pause/follow/reconnect and each other. Log preference persists outside the keyed source instance; no new persistence subsystem is added.
- Installed Tailwind already registers the `sr-only` utility. Its final generated rule was inspected to ensure hidden UID text remains accessible while visually clipped.
- Source error details are bounded and malformed error values fall back to readable text, without a second live error subtree.
- No cluster reads/mutations, paid inference, Docker/shared resource/settings changes or parent planning edits were made by the executor. The temporary dependency symlink was removed before npm ci; the worktree now has its own ignored dependencies.
- Existing React act warnings and the existing large-minified-chunk warning remain nonfatal. Browser/screen-reader audible behavior and all-role runtime acceptance require their own evidence.

## Deviations from plan

No scope expansion. Final review added discriminating same-name UID coverage and accessible identity text to fulfill the stated requirement that new immutable selections change status text. The initially unpinned npm env-node runtime was corrected and all final qualification ran under Node 22. No new product stubs or security/network/auth surfaces were introduced.

## Parent browser result

Integrated as `568145a2`. Parent supported freshness exits 0 with 519/519 tests under Node22.22.1/npm10.9.4. Two final sequential actual-Chrome groups exit 0: 24 interaction checks and 28 dependency/AX/motion/responsive checks. Production embed at loopback 5174 proxies real installed fd50bfe2 APIs. Screenshots and named polite/atomic/off behavior inspected. Scope collapse/focus survives an actual poll; independent announcement/display/activity controls work. Real containment UIDs, two execution waves and one edge match backend identities. All six panes remain keyboard-reachable at 390 pixels without page overflow.

Receipt: `docs/design/tide-reimagined/evidence/workbench-accessibility-acceptance-20261007.json`; reusable observer accompanies it. Private before/results/AX/screenshots/logs are retained in `/tmp/tide-a17-20261007`. Final groups have zero application exceptions/console errors/API errors (one favicon 404 in remaining group). Native comparison retains 94 financial scopes and 39 accepted conditions exactly; installed manager/dashboard UIDs, image pins, readiness and restart counts 4/2 are unchanged.

Full A17 remains scoped: explicit separator percentage text is missing, no retained nonempty planning dependency exists, growing live log/event behavior remains unit coverage, and audible screen-reader products were not tested. Observer errors and the task-owned debugger hang/recovery are documented; final qualification is sequential in fresh isolated Chrome with bounded commands. No runtime or Docker settings changes or spending. Earlier canonical OCI/direct binary do not contain the new bundle.

Follow-up: add explicit separator percentage value text, qualify nonempty planning/live-stream cases, rebuild the changed canonical dashboard and resume guarded candidate/concurrent milestone qualification after the outstanding disk decision. Full adoption stays active.

## Self-check: PASSED

Both recorded commits exist; the renamed test and both current asset files exist; tracked source is clean; the temporary dependency symlink is gone. Parent preserved the summary before reviewing intentional deletion diffs, merging and retiring only the manifest-recorded worktree/merged branch. Other worktrees and three unrelated planning edits are untouched. Receipt and observer exist; final browser groups and integrated freshness have terminal success.
