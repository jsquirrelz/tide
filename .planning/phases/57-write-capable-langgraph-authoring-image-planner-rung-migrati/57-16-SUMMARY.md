---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 16
subsystem: dispatch
tags: [dispatch-envelope, git-worktree, cross-language-golden, langgraph, k8s-jobs]

# Dependency graph
requires:
  - phase: 57 (plan 57-14, "rung1-mechanics")
    provides: "TaskSpec.Rung materialized on the sibling by ExpandTidepool + dispatchLevelForTask reading it, and the live-lap defect writeup (DEFECTS.md #2) this plan closes the first two-thirds of"
provides:
  - "EnvelopeIn.Rung (json:\"rung,omitempty\") in Go and Python, populated only at the rung-sibling dispatch site"
  - "EnvelopeIn.IsRepoWriteCapable() — the single write-capability predicate (Role==\"executor\" || Rung != \"\") both EnsureWorktree (this plan) and the future subagent.go cmd.Dir gate (57-17) share"
  - "internal/harness.EnsureWorktree widened to materialize a worktree/branch for any write-capable dispatch, not just Role==\"executor\""
  - "pkg/dispatch/testdata/envelope_in_golden.json — the first shared Go-emitted EnvelopeIn golden, read by both a Go and a Python test"
affects: [57-17, 57-18, 57-15]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Shared write-capability predicate as the single gate two consumers (harness, future subagent runner) read, instead of each re-deriving Role/Rung logic independently"
    - "Cross-language wire-contract golden fixture (Go emits, Go test + Python test both read) — same pattern as gate_decision_golden.json/envelope_out_golden.json, now extended to EnvelopeIn"

key-files:
  created:
    - pkg/dispatch/testdata/envelope_in_golden.json
    - .planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-16-SUMMARY.md
  modified:
    - pkg/dispatch/envelope.go
    - pkg/dispatch/envelope_test.go
    - internal/controller/task_controller.go
    - internal/controller/dispatch_helpers_test.go
    - internal/controller/task_controller_extracted_test.go
    - internal/harness/worktree.go
    - internal/harness/worktree_test.go
    - cmd/tide-langgraph-verifier/verifier/envelope.py
    - cmd/tide-langgraph-verifier/verifier/tests/conftest.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py

key-decisions:
  - "D-G1 (operator-locked, carried from plan-time): the discriminator is the EXISTING TaskSpec.Rung plumbed one layer down into EnvelopeIn — not a new WriteCapable bool, not a Role==\"planner\" redefinition."
  - "IsRepoWriteCapable lives on pkg/dispatch.EnvelopeIn (not internal/harness or internal/subagent) so it is importable by both consumers without a new shared package."
  - "The Python rung field is declared after the other non-default EnvelopeIn dataclass fields (adjacent to verify, not textually adjacent to level) to satisfy Python dataclass field-ordering rules (defaulted fields must trail non-defaulted ones) — documented inline so a future reader doesn't 're-fix' the ordering back into an error."

requirements-completed: [MIG-01, MIG-04]

# Metrics
duration: 24min
completed: 2026-07-27
---

# Phase 57 Plan 16: Rung Discriminator on EnvelopeIn + Widened EnsureWorktree Summary

**Plumbed the existing TaskSpec.Rung one layer down onto EnvelopeIn (Go + Python), added the shared `IsRepoWriteCapable` predicate, and widened `internal/harness.EnsureWorktree` to gate on it instead of `Role=="executor"` alone — closing the first two-thirds of DEFECTS.md #2 (the CLI/rung sibling landing on the shared run branch instead of its own `tide/wt-<uid>`).**

## Performance

- **Duration:** ~24 min (base commit 7be1c863 at 09:38:23 -0400; task commits at 10:00:03 and 10:00:15 -0400)
- **Started:** 2026-07-27T13:38:23Z
- **Completed:** 2026-07-27T14:00:15Z
- **Tasks:** 2 (both `type="auto" tdd="true"`)
- **Files modified:** 11 (9 in Task 1, 2 in Task 2; `envelope.py` and the test files are shared/overlapping in the dependency graph above but not double-counted here)

## Accomplishments

- `EnvelopeIn.Rung` exists on the wire in both languages, populated ONLY inside the `rungLevel != "task" && !isReduceCR` block in `task_controller.go`'s `buildEnvelopeIn` — `BuildPlannerEnvelope` (the ordinary hierarchy-planner builder) is untouched, proven by a marshal test asserting no `"rung"` substring.
- One shared `IsRepoWriteCapable()` predicate (`Role=="executor" || Rung != ""`) is now the single definition of write-capability; `EnsureWorktree`'s gate reads it instead of re-deriving `Role`/`Rung` logic locally.
- `pkg/dispatch/testdata/envelope_in_golden.json` is the first Go-emitted `EnvelopeIn` golden fixture — a Go test (`TestEnvelopeIn_RungGoldenFixtureRoundTrip`) and a Python test (`test_envelope_in_rung_golden_fixture_parity`) both read the SAME file and assert `rung == "plan"`, so a rename of the wire key on either side turns the other side red at unit speed.
- `EnsureWorktree` now materializes a worktree/branch for a rung-marked sibling exactly like an executor, while an ordinary planner (`Rung==""`) and a verifier still get nothing — both cases pinned by named table tests.

## Task Commits

Each task was committed atomically:

1. **Task 1: Plumb Rung onto EnvelopeIn in both languages and populate it at the sibling dispatch site** - `ac1ec2da` (feat)
2. **Task 2: Widen EnsureWorktree to every write-capable dispatch, pinning the D-A4 non-regression** - `7bf9bb2a` (feat)

**Plan metadata:** (this commit) `docs(57-16): complete rung-discriminator + worktree-widening plan`

## Files Created/Modified

- `pkg/dispatch/envelope.go` - `EnvelopeIn.Rung` field + `IsRepoWriteCapable()` predicate, with D-G1's rejected alternatives recorded in the doc comment
- `pkg/dispatch/envelope_test.go` - Rung round-trip/omit tests, the `IsRepoWriteCapable` truth table, and the golden-fixture round-trip test
- `pkg/dispatch/testdata/envelope_in_golden.json` - the shared Go-emitted EnvelopeIn golden carrying `"rung":"plan"`
- `internal/controller/task_controller.go` - `envIn.Rung = rungLevel` inside the rung-sibling override block; comment updated to list Rung among the overwritten fields
- `internal/controller/dispatch_helpers_test.go` - `TestBuildPlannerEnvelope_NeverEmitsRung`, the D-A4 wire non-regression against the REAL `BuildPlannerEnvelope` function
- `internal/controller/task_controller_extracted_test.go` - `TestBuildEnvelopeIn_RungSibling`, asserting a rung-marked Task's rendered envelope carries `"rung":"plan"` while an ordinary Task's does not
- `internal/harness/worktree.go` - `EnsureWorktree`'s gate replaced with `!in.IsRepoWriteCapable()`; doc comment restates the D-A4 rule as "write-capable dispatches get a worktree, an ordinary planner still doesn't" rather than "Role != executor"
- `internal/harness/worktree_test.go` - new rung-sibling create + idempotent-recall + verifier-short-circuit subtests, alongside the renamed ordinary-planner D-A4 regression guard
- `cmd/tide-langgraph-verifier/verifier/envelope.py` - `EnvelopeIn.rung: str = ""` + `read_envelope_in` populating it via `raw.get("rung", "")`
- `cmd/tide-langgraph-verifier/verifier/tests/conftest.py` - `ENVELOPE_IN_GOLDEN_FIXTURE` path constant beside the three existing golden constants
- `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py` - rung population test + the golden-fixture parity test reading the Go-emitted fixture

## Decisions Made

- D-G1 (carried from plan-time, not re-opened): the discriminator is the existing `TaskSpec.Rung`, not a new field or a `Role` redefinition.
- `IsRepoWriteCapable` placed on `pkg/dispatch.EnvelopeIn` itself (a method, not a free function in `internal/harness`) so both `internal/harness` (this plan) and `internal/subagent/anthropic` (plan 57-17) can import and share it without a new package.
- Python's `rung` dataclass field is declared adjacent to `verify` (after the other non-defaulted fields), not textually adjacent to `level` as the plan's action text suggested — Python dataclass field ordering requires all defaulted fields to trail non-defaulted ones, and `prompt`/`provider_vendor`/`provider_model` (non-defaulted) come after `level`. Documented inline so this isn't mistaken for an oversight later.

## Deviations from Plan

**1. [Rule 1 - Bug] Adjusted Python dataclass field placement for `rung`**
- **Found during:** Task 1
- **Issue:** The plan's action text said to place `rung: str = ""` "adjacent to `level`" in the Python `EnvelopeIn` dataclass. Doing so literally would put a defaulted field before three non-defaulted fields (`prompt`, `provider_vendor`, `provider_model`), which is a `TypeError` at class-definition time in Python (non-default argument follows default argument).
- **Fix:** Declared `rung: str = ""` immediately before `verify: dict[str, Any] | None = None` (the existing first defaulted field) instead, and added a doc-comment note explaining the placement so a future reader doesn't "fix" it back into a class-definition error.
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/envelope.py`
- **Committed in:** `ac1ec2da`

**2. [Rule 1 - Bug] Fixed a self-inflicted grep-count collision in a doc comment**
- **Found during:** Task 1, verifying the plan's own acceptance criteria
- **Issue:** An early draft of `task_controller.go`'s updated comment literally repeated the string `envIn.Rung = rungLevel` while explaining the code, which made `grep -c 'envIn.Rung = rungLevel' internal/controller/task_controller.go` return 2 instead of the plan's required 1.
- **Fix:** Reworded the comment to describe the same behavior without repeating the literal assignment string.
- **Files modified:** `internal/controller/task_controller.go`
- **Committed in:** `ac1ec2da`

**3. [Rule 1 - Bug] Trimmed doc-comment repetition of `IsRepoWriteCapable` in worktree.go**
- **Found during:** Task 2, verifying the plan's own acceptance criteria
- **Issue:** The rewritten doc comment mentioned `in.IsRepoWriteCapable()` twice in prose in addition to the one real call site, making `grep -c 'IsRepoWriteCapable' internal/harness/worktree.go` return 3 instead of the plan's required 1.
- **Fix:** Reworded both prose mentions to reference "the write-capability predicate" / "[pkgdispatch.EnvelopeIn]'s own write-capability predicate" without repeating the identifier, leaving exactly one literal occurrence (the gate itself).
- **Files modified:** `internal/harness/worktree.go`
- **Committed in:** `7bf9bb2a`

---

**Total deviations:** 3 auto-fixed (all Rule 1 — bugs in my own draft caught by re-running the plan's own acceptance-criteria greps before considering the task done).
**Impact on plan:** No scope creep; all three were self-correction against the plan's literal acceptance criteria, not new functionality.

## Issues Encountered

- **`make test-int` (the plan's plan-level FULL-SUITE GATE) did not complete this session.** It was started in the background, progressed through several `docker build` stages (stub-subagent, credproxy, tide-push, tide-reporter, tide-import), then exited with `got 3 SIGTERM/SIGINTs, forcefully exiting` / `make: *** [test-int-kind-prep] Error 1` partway through the `tide-import` image build — before any kind cluster was created or any Go test in `test/integration/kind` ran. No kind cluster and no relevant docker containers were left running afterward (`kind get clusters` → none, `docker ps` → empty), so this was an interrupted build, not a test failure caused by this plan's code changes. Given the session's context budget and the coordinator's explicit closeout scope (self-check the Go/Python unit-and-envtest-level suites, not the full kind suite), this was not re-attempted in this session.
- **What WAS verified, with observed pass/fail counts (this session, re-run fresh at closeout):**
  - `go test ./pkg/dispatch/... -v -count=1`: **74 PASS, 0 FAIL**
  - `go test ./internal/harness/... -v -count=1`: **43 PASS, 0 FAIL**
  - `go test ./internal/controller/... -v -count=1`: **338 PASS, 0 FAIL** (138s — includes the `heavy`-labeled Ginkgo specs)
  - `go test ./cmd/claude-subagent/... -count=1`: **PASS** (exercised earlier in the same session, unchanged by later edits)
  - `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/ -q`: **169 passed** (up from 57-14's recorded 167 — the 2 new rung tests), including `test_envelope.py` alone: **36 passed**
  - `go build ./...`: clean. `make lint`: `0 issues.` `make manifests`: zero diff (`git status --short config/` empty — no CRD schema change, as the plan intended).
- **Recommendation:** before 57-15's billable lap or any later gap-closure plan treats Phase 57's `make test-int` gate as satisfied, re-run it end-to-end on a clean host/session (the interruption here was environmental — a background-process signal during a mid-session coordinator message, not a code defect surfaced by any completed test layer).
- **RESOLVED — the FULL-SUITE GATE passed.** The orchestrator re-ran the gate end-to-end at this plan's close on a clean host (no kind clusters, no containers, run fully detached so no signal could interrupt it): `MAKE_EXIT=0` AND `grep -nE '^--- FAIL|^FAIL\s'` on the captured log returned **no lines** — both halves of the plan's stated gate condition. Package results: `test/integration/envtest` ok 66.184s (Ginkgo `SUCCESS! 56 Passed | 0 Failed`), `internal/controller` ok 61.348s, `test/integration/kind` ok 2162.042s. Note the kind package's plain go-tests are included in that `ok` — the CLAUDE.md trap (a RED go-test failing the package while both layers still print `SUCCESS!`) is ruled out by the clean `^FAIL` grep, not by the Ginkgo summary. Log: `~/.claude/jobs/57721164/tmp/57-16-test-int.log`. The `tide-test` kind cluster was left UP for the later gap plans (57-18 needs one); tear it down before any unrelated heavy run.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- 57-17 (subagent.go `cmd.Dir` + `plan_planner.tmpl`) can now consume `EnvelopeIn.IsRepoWriteCapable()` directly rather than re-deriving Role/Rung logic.
- 57-18's live re-lap on kind can now exercise a widened `EnsureWorktree` — the rung sibling should show its own `tide/wt-<uid>` branch with the executor's mechanism reused verbatim.
- The ordering guard (57-15 at `wave: 10`, depending on `["57-16", "57-17", "57-18"]`) was asserted intact before commits landed: `python3 -c "..."` printed `guard intact: wave 10`. 57-15's billable lap remains correctly gated behind 57-17/57-18.
- Outstanding: the plan-level `make test-int` full-suite gate (Go build via `test/integration/kind`) was not completed this session (see Issues Encountered) — flag for the phase verifier/plan-checker to confirm on a fresh run before Phase 57 is declared fully closed.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-27*
