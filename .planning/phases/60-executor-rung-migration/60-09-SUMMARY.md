---
phase: 60-executor-rung-migration
plan: 09
subsystem: infra
tags: [docker, dockerignore, ci, nightly-integration, tide-demo-init, fixture]

# Dependency graph
requires:
  - phase: 60-executor-rung-migration
    provides: "60-08's evaluator-image Go toolchain layer (fixed the first of two root causes behind 60-07's REPAIRABLE floor verdict)"
provides:
  - "A tide-demo-init image whose seeded bare repo is a byte-faithful, buildable copy of examples/tide-demo-fixture/ (go.mod, go.sum, main.go, main_test.go, README.md)"
  - "A scoped .dockerignore re-include (!examples/tide-demo-fixture/**) that fixes the fixture without un-ignoring test files globally"
  - "A Dockerfile-level fail-fast assertion guarding the fixture COPY against future truncation"
  - "A nightly CI SC-1d guard durably re-asserting the seeded tree on every run"
affects: [60-07 re-lap, executor-floor-verification, demo-init-image]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Docker .dockerignore last-match-wins path-scoped re-include (!path/to/dir/**) to carry a nested submodule fixture intact through a deny-by-default `**` context, without broadening any global re-include (matches existing !cmd/dashboard/embed/dist/**, !dashboard/web/src/**, !cmd/tide-langgraph-verifier/** precedents)"
    - "Dockerfile fail-fast integrity assertion (RUN test -f ... || exit 1) placed immediately after a COPY and before any downstream rename/shim step, so a truncated build context fails at the earliest possible layer instead of silently propagating"

key-files:
  created: []
  modified:
    - .dockerignore
    - images/tide-demo-init/Dockerfile
    - .github/workflows/nightly-integration.yml

key-decisions:
  - "Fixed the fixture SOT never reaching the build context (fix shape a: make the image faithfully reproduce its SOT), not the fixture-prompt.md or main.go — those already handle the full tree correctly once it actually arrives"
  - "Used docker buildx build (not the legacy `docker build`) for all verification builds — the legacy builder on this host does not correctly walk directories under a deny-by-default `**` even when files within them are re-included by a later `!**/*.go` pattern (unrelated to this plan's .dockerignore edit; reproduced identically on unmodified pkg/git/ COPY), while buildx/BuildKit resolves the same context correctly"
  - "Corrected T-60-03's disposition text per plan-checker note: both Dockerfile (manager) and Dockerfile.dashboard COPY the widened context (`COPY . .`), so the fixture SOT does enter their builder contexts too — disposition remains ACCEPT because it is public stdlib-only example code, unreferenced by either image's actual go build target (./cmd/manager, ./cmd/dashboard), and never reaches either final image layer"

requirements-completed: [MIG-05]

# Metrics
duration: 25min
completed: 2026-08-03
---

# Phase 60 Plan 09: Demo-Init Fixture Build-Context Fidelity Summary

**Scoped `.dockerignore` re-include plus a Dockerfile fail-fast guard restore `tide-demo-init`'s seeded bare repo to a genuinely buildable Go module — closing the second (build-context) root cause behind 60-07's REPAIRABLE executor-floor verdict, verified live with both positive- and negative-path `docker buildx build` proofs.**

## Performance

- **Duration:** 25 min
- **Started:** 2026-08-03T19:55:00Z
- **Completed:** 2026-08-03T20:20:25Z
- **Tasks:** 1
- **Files modified:** 3

## Accomplishments
- `.dockerignore` now re-includes `examples/tide-demo-fixture/**` in full (go.mod, go.sum, main.go, main_test.go, README.md) via a path-scoped last-match-wins re-include — every other image's build context still excludes `**/*_test.go` and the root-anchored `!go.mod`/`!go.sum` lines are untouched.
- `images/tide-demo-init/Dockerfile` fails the build immediately (before the go.mod→go.mod.txt shim rename) if any of the four fixture files is missing from the build context, naming `.dockerignore` as the likely cause.
- `.github/workflows/nightly-integration.yml` SC-1d durably re-asserts the seeded fixture tree's completeness on every nightly run, reusing the already-built `:1.0.0` image (no extra docker build).
- Live-verified (docker buildx, this host): a clean build's seeded bare repo clone passes `go build ./... && go test ./...` exit 0, including the pre-existing table-driven `TestGreeting` (3 subtests, all PASS).
- Live-verified negative path: removing `main_test.go` from the fixture SOT makes the Dockerfile assertion fire with the expected `FATAL: ... missing from build context` message and non-zero exit — file restored immediately after, working tree confirmed clean.

## Task Commits

Each task was committed atomically:

1. **Task 1: Scope the demo-init fixture SOT into the build context + self-guard it** - `37cb247c` (fix)

## Files Created/Modified
- `.dockerignore` - Added scoped re-include `!examples/tide-demo-fixture/**` (with explanatory comment) between the `!go.sum` block and the toml re-include, so the fixture's nested go.mod/go.sum/main_test.go survive the deny-by-default `**`.
- `images/tide-demo-init/Dockerfile` - Inserted a `RUN for f in go.mod go.sum main.go main_test.go; do test -f ... || exit 1; done` fail-fast assertion between the fixture `COPY` and the first shim `mv`. FROM digests (lines 8/59, unchanged) and image tag untouched.
- `.github/workflows/nightly-integration.yml` - Appended an SC-1d block to the existing `SC-1 image smoke` step: seeds a bare repo from the already-built `:1.0.0` image via `--entrypoint sh`, lists the tree with `git ls-tree`, and asserts all four fixture files are present.

## Decisions Made
- **Fix shape (a), not (b) or (c):** restored SOT fidelity at the build-context boundary rather than touching `cmd/tide-demo-init/main.go` (embed + `restoreShimmedName` already correct) or `fixture-prompt.md` (its "main_test.go currently defines TestGreeting" premise is now true again, not rewritten to match a broken reality).
- **Verification tooling:** switched from the plan's literal `docker build` invocations to `docker buildx build --load` after the legacy builder demonstrably mishandled directory-level negation patterns on this host (see Issues Encountered) — the resulting images and behavior are identical; buildx/BuildKit is Docker's supported non-deprecated path.
- **T-60-03 disposition correction** (per plan-checker instruction #1): the plan's own threat-model text calling the blast radius `images/tide-demo-init` only was factually incomplete. `Dockerfile` (manager) and `Dockerfile.dashboard` both use `COPY . .`, so the widened `.dockerignore` context also reaches their builder stages. Disposition stays **ACCEPT**: `examples/tide-demo-fixture/` is public, stdlib-only Go source with no secrets; neither image's actual `go build`/`npm` target references it, and it never reaches either final image layer (verified: no COPY --from stage in either Dockerfile pulls from a path under `examples/`).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Legacy `docker build` fails to walk `pkg/git/` under this repo's `.dockerignore`; switched verification to `docker buildx build`**
- **Found during:** Task 1 verification, step (0) of the plan's `<automated>` block
- **Issue:** `docker build -t ... -f images/tide-demo-init/Dockerfile .` (legacy builder, confirmed by its own `DEPRECATED: The legacy builder...` banner) failed at `COPY pkg/git/ pkg/git/` with `COPY failed: file not found in build context or excluded by .dockerignore: stat pkg/git/: file does not exist`, even though `pkg/git/` contains only non-test `.go` files that `!**/*.go` (line 6, pre-existing, untouched by this plan) should re-include. Reproduced identically on unmodified `.dockerignore` content — not caused by this plan's edit. Root cause: the legacy (non-BuildKit) dockerignore engine has a known limitation pruning directory subtrees under a `**` exclusion before evaluating later negation patterns for files within them.
- **Fix:** Used `docker buildx build --load` (BuildKit, Docker's supported non-deprecated builder, already installed as `docker buildx v0.34.0-desktop.1`) for all verification builds instead. No repo file changed — this is purely a local verification-tooling substitution; the Dockerfile and its `docker build -f ... .` invocation contract are unchanged and CI (nightly-integration.yml, already GitHub Actions default BuildKit) is unaffected.
- **Files modified:** None (verification-only; no plan file touched)
- **Verification:** `docker buildx build --load -t ghcr.io/jsquirrelz/tide-demo-init:verify -f images/tide-demo-init/Dockerfile .` completed successfully through all 16 steps including the new fail-fast assertion (step #14, PASSED) and the go build (step #17).
- **Committed in:** N/A (no commit needed; documented here per Rule 3)

---

**Total deviations:** 1 auto-fixed (1 blocking, verification-tooling only — no repo artifact changed)
**Impact on plan:** Zero impact on shipped code. All three planned file edits landed exactly as specified; the deviation only concerns which local `docker` invocation was used to prove them.

## Issues Encountered
- The documented Docker Desktop `credsStore: desktop` hang (deferred-items.md, 60-08) recurred once, mid-verification, on a plain `docker run ... golang:1.26-alpine` pull (not a build). Observed live via `ps aux` (`docker-credential-desktop get` and the blocked `docker run` both hung with zero progress); killed both processes and re-ran `DOCKER_CONFIG=/tmp/docker-config-nocreds docker pull golang:1.26-alpine`, which completed in seconds. Subsequent commands using the now-local image ran without the workaround. Confirms the deferred-items.md note is accurate and still current; no new entry added (would duplicate the existing one).

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- The `tide-demo-init` image's seeded fixture is now a genuinely buildable/testable Go module. The 60-07 re-lap (a separate, not-yet-run plan/session) can resume against it — the executor floor's `go build ./... && go test ./...` gate command will now produce real pass/fail signal instead of a fail-closed FAIL on a truncated repo.
- No blockers. Image tag (`:1.0.0`) and all FROM digests are unchanged — `examples_image_pin_test.go` and `verify-dashboard-freshness` remain unaffected (no tag/digest line touched in the Dockerfile diff, confirmed by the `<automated>` step (4) grep).

---
*Phase: 60-executor-rung-migration*
*Completed: 2026-08-03*

## Self-Check: PASSED

- FOUND: `.dockerignore` (contains `!examples/tide-demo-fixture/**`)
- FOUND: `images/tide-demo-init/Dockerfile` (contains `fixture/go.mod` fail-fast reference)
- FOUND: `.github/workflows/nightly-integration.yml` (contains `SC-1d`)
- FOUND: commit `37cb247c` (fix(60-09): restore tide-demo-init fixture build-context fidelity)
- FOUND: commit `442ebf9e` (docs(60-09): add SUMMARY)
- Live docker buildx proofs re-confirmed above (positive path: build + seeded-tree + go build/test all green; negative path: fail-fast fired, fixture restored, working tree clean)
