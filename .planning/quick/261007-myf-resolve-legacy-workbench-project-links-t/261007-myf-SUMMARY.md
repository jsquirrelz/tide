---
quick_id: 261007-myf
status: complete
code_tasks: complete
browser_verification: scoped_pass
date: 2026-10-07
---

# Workbench Project-link resolution

All three tasks are complete. The parent verified the built production frontend against the real retained qualification backend and recorded the scoped result. The broader Stage adoption goal remains incomplete.

Project-only canonical and legacy links resolve through a successful current Project inventory. Namespace disambiguates matching names; name-only links require one matching run even when a supplied UID exists. Successful resolution replaces the current history entry with the exact Project UID and resource identity while preserving layout parameters. Missing, unavailable, stale, ambiguous or malformed identities produce explicit alerts without selecting a different run. Exact Stage/Task/dispatch identities continue without relying on inventory, with snapshot identity checks responsible for stale exact runs.

Workbench now tracks the visited URL through initial entry, explicit selection and popstate. It waits during Project-link inventory loading, ignores retained rows after a failed fetch, and normalizes only the current history entry. Mounted regressions verify Back/Forward, pins, search and dock geometry without remounting DockLayout. Exact parsing additionally rejects mismatched Project resource names, repeated/empty identity fields and orphan container identity.

## Commits and ownership

- Expected base: `740f24d6f02d2bad14829405bf900fa42e14b871`.
- Branch: `worktree-agent-261007-myf`.
- Worktree: `/Users/justinsearles/Projects/tide/.worktrees/agent-261007-myf`.
- `c066afd2`: inventory-backed URL resolver, strict exact parsing and identity regressions (task 1).
- `2ff3fa12`: Workbench URL/history lifecycle and mounted regressions (task 2).
- Both commits used normal hooks; chart checks skipped because no chart files changed. No submodules exist. No backend, cluster, Docker settings, STATE or ROADMAP edits were made.

## Verification

Commands ran in the isolated worktree's `dashboard/web`, with Node `v22.22.1` and npm `10.9.4`; package-lock bytes match the parent checkout. Existing parent dependencies were reused through a temporary symlink, removed after checks. Logs and the production build copy are retained at `/tmp/tide-link-261007-myf/`.

| Command / retained log | Result |
| --- | --- |
| `npm test -- src/workbench/identity.test.ts` / `identity-red.log` | Exit 1; 43 executed, 34 failed and 9 passed. The temporary resolver wrapper used the old strict-parser behavior with no inventory resolution; Project-only resolution and malformed exact identity regressions discriminated that behavior. The wrapper was replaced before committing. |
| `npm test -- src/workbench/identity.test.ts` / `identity-green.log` | Exit 0; 43/43 in 1 file. |
| `npm test -- src/workbench/Workbench.test.tsx` / `workbench-red.log` | Exit 1; 16 executed, 14 failed and 2 passed against unchanged Workbench. |
| `npm test -- src/workbench/identity.test.ts src/workbench/Workbench.test.tsx src/workbench/PaneSnapshot.test.tsx` / `focused.log` | Exit 0; 61/61 in 3 files. |
| `npm test` / `frontend-test.log` | Exit 0; 502/502 in 54 files, 36.99s. Existing tests in untouched ArtifactViewer, WorkflowPane/ExecutionWorkflow and ScopeExplorer emitted React act warnings. |
| `npm run lint` / `frontend-lint.log` | Exit 0; TypeScript build checks passed. |
| `npm run build` / `frontend-build.log` | Exit 0; Vite 6.4.2 transformed 3055 modules. Standard >500kB chunk warning remains; CSS 41.69kB and JS 1116.86kB before gzip. |
| `git diff --check` | Exit 0 before each commit. |

New mounted Workbench tests use controlled inventory and mocked snapshot/pane boundaries, with the actual DockLayout and browser history APIs. Existing PaneSnapshot tests continue exercising actual fetch/abort behavior. These are deterministic source checks. Separate parent browser verification establishes the scoped production-bundle behavior against the installed backend.

## Parent browser verification

Merged through manifest-scoped cleanup at `2c35d99a`; only the task worktree/branch was removed, after preserving and byte-checking this summary. The merged application has zero diff from `2ff3fa12`. Production output `/tmp/tide-link-261007-myf/dist/` was served using repository Vite preview, proxying actual API traffic to the original dashboard Service in the isolated Kind namespace. No browser API responses were substituted.

Chrome 154 verified nine link cases: Project+namespace with and without UID, unique name-only Project, stale UID, orphan container, incomplete Task, exact Stage, exact Task, and exact executor Job/Pod/worktree-checkout. The retained A01 inventory UID matches `74d04e24-e649-4e0e-b2b2-8994cfd41362`; six dispatches and two accepted Tasks appear. Selected/error views at 1440×960, 1280×800 and 390×844 have no page overflow. The exact checkout stream ends with one retained line. Back returns the original immutable Project and six loaded dispatches; Forward preserves its independently pinned content while the new shared snapshot loads. Search, geometry, persisted layout and layout query remain exact. Screenshots were visually inspected.

Final browser observer exits 0 with no runtime exceptions, console error events or HTTP errors. Initial observer attempts retained a selector-quote error and an unrelated preview favicon 404; both remain private. Ambiguous names and unavailable/loading inventory are tested with controlled frontend inputs, not duplicated live Projects. Canonical changed-dashboard container build/rollout, full A13/A18, fresh A02 and representative coding remain unqualified. The previous canonical dashboard archive predates this change.

[Durable receipt](../../../docs/design/tide-reimagined/evidence/workbench-project-link-resolution-20261007.json) records hashes, source/check identities, browser cases and limits. Its [browser observer](../../../docs/design/tide-reimagined/evidence/workbench-project-link-browser-20261007.mjs) is retained for reproduction against the same run and loopback services. Private raw results/logs/screenshots remain under `/tmp/tide-link-261007-myf/`. No cluster resources, Docker settings, fixture clocks, caps or production gates changed.

## Follow-up integration correction — 2026-10-07

The next goal turn found that the tracked Go-embedded bundle still predated this fix. The actual freshness target reproduced stale index/JS after 502 tests passed. Supported `make dashboard-frontend` regeneration and `make verify-dashboard-freshness` now exit 0 with 502 tests and the telemetry marker; generated assets are committed as `843a1ce8`. Direct Go dashboard compilation passes and embeds the same exact three assets. The clean canonical dashboard image from `73b027ab` also passes in 123.381s and authenticates those bytes. [Build/freshness receipt](../../../docs/design/tide-reimagined/evidence/workbench-canonical-dashboard-build-20261007.json) retains this correction and its limits. Container import/rollout and full adoption remain unqualified.
