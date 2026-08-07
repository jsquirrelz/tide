---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 06
subsystem: cli
tags: [cobra, kubernetes-client, oversight, cull, kind-name-parser, dns-1123, merge-patch]

# Dependency graph
requires:
  - phase: 62-01
    provides: "CullMarker/RescopeMarker/BudgetEnvelope spec fields + LevelPhaseCulled/ConditionCulled + CEL immutability on Milestone/Phase/Plan/Task"
  - phase: 62-02
    provides: "pkg/dag.ForwardReachable forward-reachability primitive"
provides:
  - "ParseKindName/GetNode — the single validated <kind>/<name> CLI addressing parser (D-09), reusable by tide rescope (62-09) and tide budget (62-09)"
  - "tide cull <kind>/<name> — force-gated, dry-run-previewable, irreversible cull verb registered on the root command"
affects: [62-09-rescope-budget-verbs, 62-12-dashboard-copy-command-affordances]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Shared <kind>/<name> parser with per-verb allow-list (ParseKindName(arg, allowed...))"
    - "Conservative client-side preview + authoritative server-truth post-patch echo, explicitly labelled as distinct (D-62-06b)"
    - "Informational banners on errOut, structured/parseable output on out (cancel.go convention)"

key-files:
  created: [cmd/tide/kindname.go, cmd/tide/kindname_test.go, cmd/tide/cull.go, cmd/tide/cull_test.go]
  modified: [cmd/tide/subcommands.go]

key-decisions:
  - "ParseKindName runs the anchored 5-kind regex, then DNS-1123 validation on the name, then the caller's allow-list check — malformed shape and out-of-vocabulary kind both name the verb's allowed kinds in the error"
  - "The dry-run preview computes a CR-level dependsOn graph directly (no coarse-scope expansion through the controller's unexported buildGlobalEdges) and says so explicitly; the post-patch echo reads LevelPhaseCulled off server state instead"
  - "--wait=0 skips the post-patch poll entirely rather than polling with a zero-length window"

requirements-completed: [OVR-01, OVR-04]

duration: ~35min
completed: 2026-08-07
---

# Phase 62 Plan 06: Oversight Command Surface — tide cull + shared kind/name parser Summary

**`tide cull <kind>/<name>` ships as TIDE's first destructive Oversight verb, backed by a shared WR-07-hardened `<kind>/<name>` parser (`ParseKindName`/`GetNode`) that `tide rescope` and `tide budget` (62-09) will reuse without re-deriving validation.**

## Performance

- **Duration:** ~35 min
- **Started:** 2026-08-07T02:00:00Z (approx.)
- **Completed:** 2026-08-07T02:33:00Z
- **Tasks:** 3
- **Files modified:** 5 (4 created, 1 modified)

## Accomplishments

- `ParseKindName` — anchored `<kind>/<name>` grammar over the five TIDE kinds, DNS-1123 name validation, and a per-verb allow-list, all enforced locally before any apiserver call. `GetNode` fetches the correctly typed object per kind and converts NotFound into a friendly message.
- `tide cull` — refuses without `--force` (naming all three consequences), previews conservatively with `--dry-run` (ownership subtree + declared-dependsOn dependents, explicit "may be wider" caveat), patches only `spec.culled` via `client.MergeFrom`, and echoes the controller's authoritative post-patch cascade (`LevelPhaseCulled` read off server state) once it stops growing or the `--wait` window elapses.
- Registered in `cmd/tide/subcommands.go`; live-verified `tide --help` lists `cull` and `tide cull --help` renders `--force`/`--dry-run`/`--reason`/`--wait`.

## Task Commits

Each task followed RED (failing test) → GREEN (implementation):

1. **Task 1: ParseKindName — the shared, WR-07-hardened kind/name parser**
   - `74868e42` test: failing table tests for ParseKindName/GetNode (RED)
   - `bb950acb` feat: ParseKindName/GetNode implementation (GREEN)
2. **Task 2: tide cull — force gate and dry-run blast-radius preview**
   - `b5a2d63f` test: failing tests for force gate + dry-run preview (RED)
   - `9b218a28` feat: cull.go preview/gate implementation, incl. two lint-driven fixups (GREEN)
3. **Task 3: tide cull — marker patch, authoritative post-patch echo, registration**
   - `61168f0c` test: failing tests for marker patch + post-patch echo (RED)
   - `9e7b4710` feat: applyCull, poll/echo, subcommands.go registration (GREEN)

## Files Created/Modified

- `cmd/tide/kindname.go` — `KindName`, `ParseKindName`, `GetNode`: the shared addressing parser
- `cmd/tide/kindname_test.go` — 13-case rejection table + 5-kind `GetNode` coverage
- `cmd/tide/cull.go` — `newCullCmd`, `cullRun`, preview computation (`cullInventory`), `applyCull`, poll/echo
- `cmd/tide/cull_test.go` — 9 tests covering the force gate, dry-run preview, List-error surfacing, already-culled no-op, marker patch, admission-error pass-through, and the post-patch echo (both `--wait=0` skip and converged paths)
- `cmd/tide/subcommands.go` — registers `newCullCmd()` under a new Phase-62 Oversight-verb group

## Decisions Made

- **Error-message unification:** both `ParseKindName` failure branches (malformed shape and out-of-vocabulary kind) say "allowed kinds: …" using the caller's allow-list (or the full five-kind default), so `widget/x` under a narrowed allow-list still names the correct, verb-specific vocabulary rather than the full five.
- **Preview scope derivation reuses one `cullInventory` type** for both the pre-patch conservative preview and the post-patch authoritative echo (the latter filters the same project-scoped listing by `Status.Phase == LevelPhaseCulled` instead of walking ownership/dependsOn) — one List/filter code path, not two.
- **`cullPollInterval` is a package var, not a const**, so the converged-echo test overrides it to 5ms instead of sleeping a real second per tick.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Lint/quality] Reduced `computeCullPreview`'s cyclomatic complexity below the `make lint` gocyclo threshold**
- **Found during:** Task 2, running `make lint` as the plan's stated ci-only gate
- **Issue:** The initial single-function preview computation (List + filter + edge-build + kind-index + ownership-walk) tripped `gocyclo` (40 > 30)
- **Fix:** Extracted `cullInventory` with `listCullInventory`/`dependsOnEdges`/`kindIndex`/`addOwnershipSubtree` methods; `computeCullPreview` now composes them
- **Files modified:** cmd/tide/cull.go
- **Verification:** `./bin/golangci-lint run ./cmd/tide/...` — 0 issues after the refactor; all Task 2 tests still pass
- **Committed in:** `9b218a28` (Task 2 commit)

**2. [Rule 1 - Lint/quality] Fixed gofmt + modernize findings from `make lint`**
- **Found during:** Task 2, same `make lint` pass
- **Issue:** `kindname_test.go` had a gofmt alignment issue; `kindname.go`'s kind-membership loop tripped the `modernize` (slices.Contains) analyzer
- **Fix:** `gofmt -w`; replaced the manual loop with `slices.Contains`
- **Files modified:** cmd/tide/kindname.go, cmd/tide/kindname_test.go
- **Verification:** `gofmt -l` clean; `./bin/golangci-lint run` 0 issues
- **Committed in:** `9b218a28` (Task 2 commit, bundled with the Task 2 GREEN implementation since both surfaced from the same lint pass)

**3. [Rule 1 - Lint/quality] Moved informational banners from `out` to `errOut`**
- **Found during:** Task 3, `make lint`'s `unparam` analyzer flagged `errOut` as dead plumbing in `applyCull`
- **Issue:** `applyCull` accepted `errOut` but never wrote to it, while `cancel.go`'s established convention writes confirmation banners to stderr and structured data to stdout
- **Fix:** Moved the "cull marker set" and "--wait=0: skipping" messages to `errOut`; updated `TestCullWaitZeroSkipsPollAndExitsZero` to check both writers
- **Files modified:** cmd/tide/cull.go, cmd/tide/cull_test.go
- **Verification:** `./bin/golangci-lint run ./cmd/tide/...` — 0 issues; full `cmd/tide` suite green
- **Committed in:** `9e7b4710` (Task 3 commit)

---

**Total deviations:** 3 auto-fixed (all Rule 1 — lint/quality findings surfaced by the plan's own stated `make lint` verification gate, no scope creep)
**Impact on plan:** All three are code-quality fixes required to satisfy the plan's explicit `make lint` green verification criterion. No behavior changes beyond the errOut/out routing (test-visible, tests updated accordingly).

## Issues Encountered

- Initial test fixtures used uppercase CR names (e.g. `ph-A`), which the freshly-implemented DNS-1123 validation correctly rejected — this was a test-fixture bug, not a `ParseKindName` bug. Renamed fixtures to lowercase (`ph-a`) and re-verified. No production code changed.
- `internal/controller/cull_cascade.go` (62-04's `runCullCascade`, cited in this plan's Task 2 `<read_first>`) does not exist in this worktree — 62-04 is a sibling wave-2 plan running in a parallel worktree, not yet merged. The plan's own `<decisions>` (D-62-06b) fully specify the preview's required shape independent of that file, so implementation proceeded from the decision record rather than the unavailable source; no assumption was left unverified.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- `ParseKindName`/`GetNode` are ready for 62-09 (`tide rescope`, `tide budget`) to call directly with their own allow-lists — no further parser work needed.
- 62-12 (dashboard copy-command affordances) has an explicit contract note: the templated `tide cull {kind}/{name}` command must append `--force`, or the copied command will always refuse (documented in the Task 3 commit message and here).
- `cull_cascade.go` (62-04) still needs to land and merge before a live end-to-end proof (preview → force → controller cascade → post-patch echo showing real `LevelPhaseCulled` nodes) can run; this plan's unit tests use a fake client and cannot exercise the real controller.

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Completed: 2026-08-07*

## Self-Check: PASSED

All claimed files verified present (cmd/tide/kindname.go, cmd/tide/kindname_test.go,
cmd/tide/cull.go, cmd/tide/cull_test.go, newCullCmd() registration in subcommands.go).
All seven commit hashes (74868e42, bb950acb, b5a2d63f, 9b218a28, 61168f0c, 9e7b4710,
bc9f39bd) confirmed present in `git log`.
