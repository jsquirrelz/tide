---
phase: 60-executor-rung-migration
plan: 10
subsystem: infra
tags: [langgraph-verifier, gitignore, tide-demo-init, ci, dockerfile, fixture]

# Dependency graph
requires:
  - phase: 60-executor-rung-migration
    provides: "60-09's demo-init build-context fidelity fix (all 5 fixture SOT files reach the seeded repo) — the base state relap-3's own new defect surfaced against"
provides:
  - "A pinned characterization of the LangGraph executor commit chokepoint's gitignore semantics (ignored artifact = non-write, guard preserved for unignored undeclared writes)"
  - "examples/tide-demo-fixture/.gitignore — the fixture SOT now behaves like a real Go repo, ignoring its own go build ./... binary"
  - "Both fixture fidelity guards (Dockerfile fail-fast, nightly SC-1d) extended to require .gitignore"
affects: [60-07 re-lap (relap-4, a separate not-yet-run session), executor-floor-verification, demo-init-image]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Characterization-test-first for 'is this already correct' questions: write the RED-provable pin, run it, observe GREEN, and if GREEN leave the runtime code untouched — verified by temporarily flipping the mechanism under test (git status --porcelain -> --ignored) to confirm the test actually fails on the alternate behavior, then reverting with zero diff"
    - "A committed (not working-tree) .gitignore is required before a git-status-based scope chokepoint can honor it — an uncommitted .gitignore is itself a git-status change and becomes its own declared-output-paths violation"

key-files:
  created:
    - examples/tide-demo-fixture/.gitignore
  modified:
    - cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py
    - images/tide-demo-init/Dockerfile
    - .github/workflows/nightly-integration.yml
    - .planning/phases/60-executor-rung-migration/deferred-items.md

key-decisions:
  - "commit.py is byte-unchanged: the chokepoint's worktree_diff_paths already reads plain `git status --porcelain`, which excludes gitignored files by construction — the plan predicted this and it held, confirmed both by direct code reading and by a live RED-flip experiment (temporarily switching to `--ignored`, watching the positive test fail, reverting)"
  - "Fixture .gitignore is minimal and targeted: /tide-demo-fixture (anchored, matches the module's build binary) + *.test (go test -c output) — no broader patterns added"
  - "Cross-runtime divergence (Go CLI harness's Validate is a raw filepath.WalkDir, NOT gitignore-aware) is documented, not fixed — teaching Validate git-check-ignore semantics is a non-trivial behavioral change to a shared harness path, out of this plan's declared file scope"
  - "Live proof used the corrected deferred-items.md guidance (pkill stuck docker-credential-desktop processes + build with the NORMAL ~/.docker/config.json) instead of the plan's own empty-auths DOCKER_CONFIG pre-provisioning step — no stuck credential-helper processes were actually present this session, so the corrected recipe (plain `docker buildx build` with the default config) was used directly"

requirements-completed: [MIG-05]

# Metrics
duration: 35min
completed: 2026-08-03
---

# Phase 60 Plan 10: Gitignore-Aware Write Scope Pinned by Tests + Fixture Artifact Hygiene Summary

**Pinned the LangGraph executor chokepoint's already-correct gitignore semantics with two characterization tests (no runtime code change needed) and gave the demo fixture SOT a `.gitignore` so its own `go build ./...` re-verification step no longer trips the write-scope guard — closing re-lap-3's `declared-output-paths-violation: tide-demo-fixture` defect.**

## Performance

- **Duration:** 35 min
- **Started:** 2026-08-03T21:10:00Z
- **Completed:** 2026-08-03T21:45:00Z
- **Tasks:** 2
- **Files modified:** 5 (1 created, 4 modified)

## Accomplishments

- Two new pytest cases in `test_executor_dispatch.py` pin the LangGraph executor commit chokepoint's gitignore semantics: a committed `.gitignore` makes an identically-named stray build artifact a non-write (commits cleanly, exit 0, ignored path absent from both the committed tree and `artifacts`), while an unignored, undeclared artifact still trips `declared-output-paths-violation` fail-closed even with a `.gitignore` present.
- Both new tests were observed GREEN on first run — confirmed live (not just by reading the code) that `commit.py`'s `worktree_diff_paths` is already git-status-native and required no fix. Independently proved the tests are RED-provable: temporarily switched the enumeration to `git status --porcelain --ignored`, watched the positive test fail (`assert 1 == 0`), then reverted with a clean `git diff` on `commit.py`.
- `examples/tide-demo-fixture/.gitignore` created (`/tide-demo-fixture` + `*.test`) — the entry that makes the shadow-pair-task-rung fixture's own `go build ./...` re-verification step (fixture-prompt.md step 5) a non-write for the LangGraph candidate.
- Both fidelity guards 60-09 established (Dockerfile fail-fast list, nightly SC-1d `git ls-tree` list) extended to require `.gitignore`, so this new SOT file can never silently drop from the seeded repo.
- Live exit-honest proof: a clean `docker buildx build` (proving the `.dockerignore` `!examples/tide-demo-fixture/**` glob already carries the dotfile, no `.dockerignore` edit needed) → `docker run --bootstrap-dir` against a bind-mounted host dir → seeded bare repo's `git ls-tree HEAD` includes `.gitignore` → a fresh clone's `go build ./...` emits the `tide-demo-fixture` binary → `git status --porcelain` stays empty (no untracked artifact).
- `deferred-items.md` records two out-of-scope items under a new "## Plan 60-10" heading: the Go CLI harness's `Validate` cross-runtime write-scope divergence (raw filesystem walk, not gitignore-aware), and the product-level question of write-scope behavior against a real target repo with no `.gitignore` at all.

## Task Commits

Each task was committed atomically:

1. **Task 1: Pin the chokepoint's gitignore semantics** - `0533e0d7` (test)
2. **Task 2: Add the fixture SOT .gitignore and flow it through both fidelity guards** - `d399065e` (fix)

## Files Created/Modified

- `cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py` - Added `_commit_gitignore`/`_committed_tree` helpers and two new tests (`test_ignored_build_artifact_is_a_non_write_and_commits_cleanly`, `test_unignored_undeclared_artifact_still_fails_closed_with_gitignore_present`).
- `examples/tide-demo-fixture/.gitignore` - New file: `/tide-demo-fixture` (anchored, the `go build ./...` binary) + `*.test`.
- `images/tide-demo-init/Dockerfile` - Added `.gitignore` to the fail-fast fixture file list (`for f in go.mod go.sum main.go main_test.go .gitignore`). FROM digests (lines 8/71) and image tag untouched.
- `.github/workflows/nightly-integration.yml` - Added `.gitignore` to the SC-1d `git ls-tree` completeness list.
- `.planning/phases/60-executor-rung-migration/deferred-items.md` - Appended "## Plan 60-10" with two entries (cross-runtime `Validate` divergence; no-.gitignore target-repo product question).

## Decisions Made

- **No runtime code change to `commit.py`/`__main__.py`**: the plan's own prediction ("already git-status-native") held, and was independently verified via a live RED-flip experiment rather than accepted on the plan's word alone.
- **Fixture `.gitignore` kept minimal**: only the two patterns load-bearing for this fixture's actual failure mode, not a broad Go-boilerplate gitignore.
- **Cross-runtime divergence logged, not fixed**: `internal/harness/outputs.go`'s `Validate` (raw `filepath.WalkDir`) does not consult `.gitignore`, unlike the LangGraph chokepoint's `git status --porcelain`. Fixing it would mean shelling out to `git check-ignore`/`git status` in a shared, load-bearing Go harness path — out of this plan's declared file scope, deferred per Rule 4.
- **Docker credential workaround**: per `deferred-items.md`'s corrected guidance, checked for stuck `docker-credential-desktop get` processes before building (found and killed 1, though it was not actually blocking) and built with the normal `~/.docker/config.json` rather than the plan's own empty-auths `DOCKER_CONFIG` pre-provisioning step — avoids the buildx/cli-plugins discovery breakage the corrected guidance documents. Deviation noted per the executor prompt's explicit instruction to prefer the corrected guidance.

## Deviations from Plan

### Auto-fixed Issues

None — plan executed exactly as written for both tasks; the "expected outcome, no runtime change" branch of Task 1 fired as predicted.

### Other Deviations

**1. [Docker credential workaround per corrected deferred-items.md guidance] Used the normal Docker config instead of the plan's empty-auths DOCKER_CONFIG pre-provisioning**
- **Found during:** Task 2 live verification
- **Issue:** The plan's own `<verify>` block pre-creates `/tmp/docker-config-nocreds` with `{"auths":{}}` and sets `DOCKER_CONFIG` to it for the build. The executor's own operating instructions (parallel_execution context) flag this as a known conflict: redirecting `DOCKER_CONFIG` breaks buildx/cli-plugins discovery on this host, per a correction already recorded in `deferred-items.md` (60-08 entry).
- **Fix:** Checked for stuck `docker-credential-desktop get` processes first (`pkill -f "docker-credential-desktop get"` — found and killed 1 lingering process, though `docker version`/`docker buildx version` were already responsive), then ran `docker buildx build --load` with the default `~/.docker/config.json` in place. Build and live proof completed cleanly.
- **Files modified:** None (verification-tooling only, no repo file touched).
- **Verification:** `docker buildx build --load` succeeded through all 20 steps including the new fail-fast fixture-file assertion; the full seed→clone→build→clean-status proof passed all five assertions live.
- **Committed in:** N/A (verification-only).

---

**Total deviations:** 1 (verification-tooling only, explicitly anticipated and pre-resolved by the executor's own operating instructions; zero repo artifacts affected).

## Issues Encountered

None beyond the anticipated Docker credential-helper note above.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The fixture SOT now behaves like a real Go repo (has its own `.gitignore`); both fidelity guards require it, closing the drift-protection gap 60-09 established for the other four SOT files.
- **The re-lap of 60-07 Task 1 (relap-4) is explicitly OUT OF SCOPE for this plan** — a separate, not-yet-run billable session, per the plan's own `<output>` note.
- No blockers. `make test-langgraph-verifier` is green (261/261, whole suite). Image tag (`:1.0.0`) and all FROM digests unchanged; `fixture-prompt.md` byte-unchanged; `.dockerignore` untouched.

---
*Phase: 60-executor-rung-migration*
*Completed: 2026-08-03*

## Self-Check: PASSED

- FOUND: `examples/tide-demo-fixture/.gitignore` (contains `/tide-demo-fixture`)
- FOUND: `images/tide-demo-init/Dockerfile` (fail-fast list includes `.gitignore`)
- FOUND: `.github/workflows/nightly-integration.yml` (SC-1d list includes `.gitignore`)
- FOUND: `cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py` (two new gitignore-semantics tests)
- FOUND: `.planning/phases/60-executor-rung-migration/deferred-items.md` ("## Plan 60-10" section, two entries)
- FOUND: commit `0533e0d7` (test(60-10): pin the LangGraph executor chokepoint's gitignore semantics)
- FOUND: commit `d399065e` (fix(60-10): add fixture SOT .gitignore and require it in both fidelity guards)
- `make test-langgraph-verifier` → 261 passed (259 baseline + 2 new)
- Live docker buildx proof re-confirmed above (positive path: build + seeded-tree + go build + clean git status all green)
