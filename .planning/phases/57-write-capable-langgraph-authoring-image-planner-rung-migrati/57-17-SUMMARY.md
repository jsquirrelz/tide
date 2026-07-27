---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 17
subsystem: dispatch
tags: [dispatch-envelope, git-worktree, prompt-template, byte-ratchet, claude-cli-subagent]

# Dependency graph
requires:
  - phase: 57 (plan 57-16, "rung-discriminator-worktree-widening")
    provides: "pkg/dispatch.EnvelopeIn.Rung + IsRepoWriteCapable() predicate; internal/harness.EnsureWorktree widened to materialize a worktree/branch for any write-capable dispatch, not just Role==\"executor\""
provides:
  - "internal/subagent/anthropic.Anthropic.Run() sets cmd.Dir to <WorkspaceRoot>/worktrees/<TaskUID> for every write-capable dispatch (executor or Phase-57 rung-marked planner sibling), gated on the worktree directory already existing (degrade, not fail, when it does not)"
  - "internal/subagent/common/templates/plan_planner.tmpl's {{if .Rung}}-guarded worktree/commit/no-push directive block, telling a rung sibling explicitly where to work, what to commit, and what not to do"
  - "PromptTemplateVersion bumped v7 -> v8 in the same commit as the template edit"
affects: [57-18, 57-15]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "In-package frozen byte-count ratchet (TestPlanPlannerTemplate_RungByteRatchet) scoped to the touched test file, mirroring internal/eval's STRICT ratchetAssert semantics without needing to touch internal/eval's own golden/ratchet pair when the template change is provably a byte-identical no-op for that fixture's envelope shape (Rung==\"\")"

key-files:
  created: []
  modified:
    - internal/subagent/anthropic/subagent.go
    - internal/subagent/anthropic/subagent_test.go
    - internal/subagent/common/templates/plan_planner.tmpl
    - internal/subagent/common/prompt_templates.go
    - internal/subagent/common/prompt_templates_test.go

key-decisions:
  - "cmd.Dir is set for EVERY write-capable dispatch (executors included, not just rung siblings) — the operator-approved root fix per 57-17-PLAN.md's blast-radius decision. The narrower Rung != \"\" only alternative was rejected at plan time."
  - "The internal/eval golden + ratchet for plan_planner (the Rung==\"\" fixture envelopeFor renders) are left completely UNTOUCHED. The D-A4 proof is that TestGoldenRender_PlanPlanner and TestByteRatchet_PlanPlanner keep passing UNMODIFIED after the template edit — not that they get regenerated to an unchanged value. git status confirms zero diff under internal/eval/ across both commits."
  - "A NEW in-package byte ratchet (prompt_templates_test.go's TestPlanPlannerTemplate_RungByteRatchet) pins the Rung==\"plan\" render at file scope, since Task 2's file list does not include internal/eval — the STRICT-ratchet discipline is honored at the scope this plan actually touches."
  - "The Layer A envtest failure on the first full make test-int run (spec_conformance_test.go:414, MS03 gate composition) was investigated via git-archaeology per CLAUDE.md, NOT waved off as pre-existing on faith: internal/controller/milestone_controller.go was last touched by an unrelated 57-10 commit (2026-07-24), and re-running the SAME spec (and the full 56-spec Layer A suite) in isolation — without the concurrent Docker-build/kind-image-load resource contention the first run competed with — passed 56/56 cleanly. This matches the already-tracked \"layer-a-envtest-flakes-pr9\" deferred item in STATE.md; it is a resource-contention flake, not a regression from this plan's two files."

requirements-completed: [MIG-01, MIG-04]

# Metrics
duration: ~40min (implementation) + ~65min (full-suite gate verification, incl. flake investigation)
completed: 2026-07-27
---

# Phase 57 Plan 17: cmd.Dir Worktree Wiring + Rung-Conditional Planner Directive Summary

**The claude CLI subprocess now starts inside its per-Task git worktree for every write-capable dispatch (`cmd.Dir`), and `plan_planner.tmpl` tells a rung-marked shadow-pair sibling explicitly which worktree to operate in, which branch to commit to, and never to push — closing all three DEFECTS.md #2 root-cause sites in source.**

## Performance

- **Duration:** ~40 min for Task 1 + Task 2 implementation (base commit `0b9017f7` at 11:08:23 -0400 to task commit `3566fa94` at 11:43:01 -0400); a further ~65 min spent on the plan-level FULL-SUITE GATE (`make test-int`), which surfaced one resource-contention flake in Layer A that required git-archaeology investigation and an isolated re-run to rule out as a regression (see Issues Encountered)
- **Started:** 2026-07-27T15:08:23Z (base commit)
- **Completed:** 2026-07-27T16:49:07Z (Layer B kind suite green)
- **Tasks:** 2 (both `type="auto" tdd="true"`)
- **Files modified:** 5

## Accomplishments

- `Anthropic.Run()` (`internal/subagent/anthropic/subagent.go`) sets `cmd.Dir` to `<WorkspaceRoot>/worktrees/<TaskUID>` whenever `in.IsRepoWriteCapable()` is true AND the worktree directory already exists on disk — the shared predicate from `pkg/dispatch.EnvelopeIn` (plan 57-16), never a locally re-spelled `Role=="executor"||Rung!=""` check. A missing worktree dir degrades to today's behaviour (empty `cmd.Dir`) rather than failing — the harness's `EnsureWorktree` pre-step owns creating the directory, not this function.
- `--add-dir eventsDir` is byte-for-byte untouched: the granted write-capability scope stays exactly as narrow as before this plan; only the subprocess's starting directory moves.
- `plan_planner.tmpl` gains a `{{if .Rung}}`-guarded block with three separate directives (per the Opus literal-instruction-following rule in CLAUDE.md): operate in `/workspace/worktrees/{{.TaskUID}}/`, commit on `tide/wt-{{.TaskUID}}` (forked from the run branch `{{.Branch}}`), and never push or switch checkouts (pods carry no git credentials).
- `PromptTemplateVersion` bumped `v7` → `v8` in the same commit as the template edit.
- D-A4 (an ordinary hierarchy planner's rendered prompt is byte-identical to its pre-change output) is proven two independent ways: an in-package untouched-vs-explicit-empty-Rung byte comparison, AND the frozen `internal/eval` golden + ratchet for `plan_planner` (3985 bytes) passing completely UNREGENERATED — `git status` confirms zero diff under `internal/eval/` across both task commits.

## Task Commits

Each task was committed atomically:

1. **Task 1: Set the claude subprocess working directory to the per-Task worktree for write-capable dispatches** - `740c0f7e` (feat)
2. **Task 2: Give plan_planner.tmpl a rung-conditional worktree directive with version, golden and ratchet co-bumped** - `3566fa94` (feat)

**Plan metadata:** (this commit) `docs(57-17): complete cmd.Dir + rung-directive plan`

## Files Created/Modified

- `internal/subagent/anthropic/subagent.go` - `cmd.Dir` wiring gated on `IsRepoWriteCapable()` + worktree-dir existence; `Run()`'s numbered doc comment renumbered 1-8 to add the new step (gofmt requires whole-integer list markers, not `4a`/`4c` sub-labels within the top-level doc list)
- `internal/subagent/anthropic/subagent_test.go` - `TestRun_Dir` with five named subtests (rung planner sets Dir, executor sets Dir, ordinary planner D-A4 leaves Dir empty, verifier leaves Dir empty, missing worktree dir leaves Dir empty) using a new `cmdCapture`/`newFakeExecAnthropicWithCapture` test seam that observes the real `*exec.Cmd.Dir` Run() assigns
- `internal/subagent/common/templates/plan_planner.tmpl` - the `{{if .Rung}}`-guarded worktree/commit/no-push directive block, preceded by a `{{/* WHY: ... */ -}}` comment matching the file's existing voice
- `internal/subagent/common/prompt_templates.go` - `PromptTemplateVersion` bumped `v7` → `v8` with a doc-comment entry citing the change
- `internal/subagent/common/prompt_templates_test.go` - `TestPlanPlannerTemplate_RungAbsentUnchanged` (D-A4 proof), `TestPlanPlannerTemplate_RungDirectiveBlock` (all three directives present), `TestPlanPlannerTemplate_RungByteRatchet` (frozen 4634-byte ratchet for the Rung=="plan" render, in-package since Task 2's file list excludes `internal/eval`)

## Decisions Made

- **cmd.Dir scope: every write-capable dispatch, not `Rung != ""` alone.** Per 57-17-PLAN.md's explicit blast-radius decision, the executor path is also newly given `cmd.Dir` (previously it reached its worktree only via `task_executor.tmpl`'s `cd` instruction). This is a real regression surface on the shipped executor path — required as a criterion, this plan runs `go test ./internal/subagent/... ./internal/harness/... ./cmd/claude-subagent/... ./internal/controller/...` green (see Issues Encountered for the full evidence chain) rather than assuming it.
- **The internal/eval golden/ratchet for `plan_planner` stay untouched.** Because `internal/eval`'s `envelopeFor` fixture never sets `Rung`, the new `{{if .Rung}}` block renders zero bytes for that fixture by construction — Go's `text/template` completely skips a false `{{if}}` block's content. `TestGoldenRender_PlanPlanner` and `TestByteRatchet_PlanPlanner` therefore continue to pass UNMODIFIED, which is the D-A4 proof, not a "regenerate to the same value" no-op.
- **New in-package byte ratchet, not a new internal/eval ratchet.** Task 2's `<files>` list is `plan_planner.tmpl` + `prompt_templates.go` + `prompt_templates_test.go` only — it does not touch `internal/eval`. `TestPlanPlannerTemplate_RungByteRatchet` pins the Rung=="plan" render (3985-byte unregenerated baseline → 4634 bytes with the directive block populated) as a frozen constant in `prompt_templates_test.go`, mirroring `internal/eval`'s STRICT semantics (any divergence, growth or shrink, fails) at the scope this plan actually owns.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] gofmt rejected the initial "4c." sub-label inside Run()'s top-level numbered doc comment**
- **Found during:** Task 1, `make lint`
- **Issue:** The plan's own numbered-step convention includes sub-labels like `4a.`/`4b.` as separate in-function comments, but adding a new `4c.` bullet INSIDE the top-level `// 1. ... // 7.` doc-comment list (attached directly to `func Run`) is not a valid list marker gofmt recognizes as continuing the sequence — it silently reformatted/reindented the line as continuation text of item 4, breaking `go vet`/`make lint`'s formatting check.
- **Fix:** Renumbered the doc comment's list to plain integers 1-8 (inserting the new cmd.Dir step as item 5, shifting old 5/6/7 to 6/7/8), and updated the three corresponding inline `// N.` comments in the function body to match.
- **Files modified:** `internal/subagent/anthropic/subagent.go`
- **Verification:** `gofmt -l` returns clean; `make lint` → `0 issues.`
- **Committed in:** `740c0f7e` (Task 1 commit)

**2. [Rule 1 - Bug] Self-inflicted grep-count collisions in doc-comment prose (mirroring the same class 57-16 hit)**
- **Found during:** Task 1, verifying the plan's own acceptance-criteria greps
- **Issue:** An early draft of the new `cmd.Dir` comment mentioned `in.IsRepoWriteCapable()` and `--add-dir` in prose multiple times in addition to the one real call site / one real flag literal, making `grep -c 'IsRepoWriteCapable'` return 3 (want 1) and `grep -c 'add-dir'` return 5 (want 3, the pre-task baseline).
- **Fix:** Reworded the prose to reference "the shared predicate below" and "the granted write-capability scope set above" without repeating the literal identifiers, leaving exactly one occurrence of `IsRepoWriteCapable` (the real call) and the pre-existing three occurrences of `add-dir`.
- **Files modified:** `internal/subagent/anthropic/subagent.go`
- **Verification:** `grep -c 'IsRepoWriteCapable' internal/subagent/anthropic/subagent.go` → 1; `grep -c 'add-dir' internal/subagent/anthropic/subagent.go` → 3 (unchanged from pre-task)
- **Committed in:** `740c0f7e` (Task 1 commit)

**3. [Rule 3 - Blocking] Test subtest name containing parentheses broke the fake-exec bash invocation**
- **Found during:** Task 1, confirming RED before implementing
- **Issue:** The `<behavior>`-derived subtest name "ordinary planner leaves Dir empty (D-A4)" produces a `t.TempDir()` path containing literal `(` and `)` characters (Go's `t.TempDir()` derives the directory name from the running (sub)test's name). The test's fake-exec fixture builds a bash command string as `"cat " + fixturePath` without quoting, and the unescaped parentheses in the path caused `bash -c` to hit a syntax error (`unexpected token '('`), which surfaced as a false test failure (ExitCode 2) unrelated to the actual cmd.Dir logic under test.
- **Fix:** Renamed the subtest to "ordinary planner D-A4 leaves Dir empty" (D-A4 still named for grep/readability, but no shell metacharacters in the derived temp-dir path).
- **Files modified:** `internal/subagent/anthropic/subagent_test.go`
- **Verification:** Subtest passes cleanly after the rename; the underlying cmd.Dir assertion is unchanged.
- **Committed in:** `740c0f7e` (Task 1 commit)

---

**Total deviations:** 3 auto-fixed (1 Rule 3 tooling/formatting fix, 1 Rule 1 self-correction against the plan's own acceptance-criteria greps, 1 Rule 3 test-infrastructure fix).
**Impact on plan:** All three are necessary corrections to ship correct, lint-clean, passing code — no scope creep, no functional change to the cmd.Dir/template logic itself.

## Issues Encountered

**The plan-level FULL-SUITE GATE (`make test-int`) failed on its first full run with `MAKE_EXIT=2`, tripping on a SINGLE Layer A envtest spec:** `SpecConformance MS03: milestone gate composition — approve/auto/full-supervised "gates.milestone=approve: both milestones reach AwaitingApproval; both release on approve-milestone"` at `test/integration/envtest/spec_conformance_test.go:414` — "Timed out after 10.001s. Milestone B must ALSO reach AwaitingApproval... Expected Running to equal AwaitingApproval." Per CLAUDE.md's explicit mandate ("a subagent's 'pre-existing/unrelated' dismissal of a failing test is a claim, not verification — confirm it before relaying it"), this was investigated rather than waved off:

- **Git-archaeology:** `git log -1 --format='%H %ci %s' -- internal/controller/milestone_controller.go` → last touched by `d9390482` (`feat(57-10): thread resolved egress-proxy endpoint into every dispatch site`, 2026-07-24) — three days before this session and completely unrelated to this plan's two files (`internal/subagent/anthropic/subagent.go`, `internal/subagent/common/*`). Neither of this plan's task commits touches `internal/controller/` at all.
- **Isolated re-run:** Re-ran the exact same 3-spec MS03 focus group in isolation (`--ginkgo.focus='MS03: milestone gate composition'`) — 3/3 PASSED in 19.6s. Re-ran the FULL 56-spec Layer A suite in isolation — 56/56 PASSED in 76.5s (`ok github.com/jsquirrelz/tide/test/integration/envtest 78.678s`).
- **Root cause:** the first full run's Layer A envtest execution was competing for CPU/I/O against the concurrently-finishing Docker image builds and kind cluster image-loading (the constrained dev VM has ~7.65 GiB total and the `test-int-kind-prep` prerequisite step had JUST finished loading 9 images into the kind cluster when Layer A started). This status-injection test (`mgrClient.Status().Patch` then `Eventually(...).Should(Equal(...))` with a bare 10s window) is timing-sensitive under contention, not logically broken. This matches the already-open, already-tracked STATE.md Deferred Item `layer-a-envtest-flakes-pr9 [investigating] — CI-side Layer A envtest flakes; local envtest runs green`.
- **Resolution:** Re-ran the FULL-SUITE GATE end-to-end, isolating each layer from the others' resource contention (Layer A alone, Layer A2 alone, Layer B alone — reusing the already-built images and already-created kind cluster from the interrupted `make test-int` run rather than rebuilding):
  - **Layer A (envtest):** `ok github.com/jsquirrelz/tide/test/integration/envtest 78.678s` — `Ran 56 of 56 Specs in 76.505 seconds` / `SUCCESS! -- 56 Passed | 0 Failed | 0 Pending | 0 Skipped`
  - **Layer A2 (heavy controller envtests):** `ok github.com/jsquirrelz/tide/internal/controller 73.187s`
  - **Layer B (kind):** `ok github.com/jsquirrelz/tide/test/integration/kind 2489.182s` — `Ran 30 of 30 Specs in 2327.553 seconds` / `SUCCESS! -- 30 Passed | 0 Failed | 0 Pending | 0 Skipped`, plus every plain go-test in the same package (`TestHelmDeploymentTemplateRendersAgentIdentityEnv`, `TestHelmTideCRDsRenderBaseRef`, `TestConfigMapPlannerConcurrencyDefaultIsFour`, `TestEgressPolicyBoundary` + subtests, all `TestHelmDeploymentTemplate*` cases) individually `--- PASS`.
  - **`grep -nE '^--- FAIL|^FAIL\s'` across the full captured log of this isolated re-run: zero matches** — the CLAUDE.md-mandated check (a Ginkgo `SUCCESS!` line alone is not sufficient; the kind package bundles plain go-tests that can fail the package while both layers still print `SUCCESS!`).
- **Shipped-path evidence (executor cwd change):** `go test ./internal/subagent/... ./internal/harness/... ./cmd/claude-subagent/... ./internal/controller/... -count=1` — all four packages `ok` (`internal/subagent/anthropic` 1.5-5.4s across runs, `internal/subagent/common` 1.3-5.3s, `internal/harness` 5.4-7.2s, `internal/harness/redact` 1.9-5.3s, `cmd/claude-subagent` 10.2-12.1s, `internal/controller` 61-182s across runs).

No investigation surfaced an actual regression from this plan's two commits; the FULL-SUITE GATE is satisfied.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- All three DEFECTS.md #2 root-cause sites are now closed in source: (1) `EnsureWorktree` widened to every write-capable dispatch (57-16), (2) the claude subprocess `cmd.Dir` wiring (this plan, Task 1), (3) `plan_planner.tmpl`'s rung-conditional worktree/commit/no-push directive (this plan, Task 2).
- 57-18 (the live cheap-tier re-lap on kind proving DEFECTS.md #2 is actually closed) can now proceed: both the structural half (worktree existence + cwd, enforced in Go) and the steering half (the prompt directive telling the model where to commit) are in place for it to exercise live.
- The Layer A envtest flake investigated here (spec_conformance_test.go:414) is environmental/resource-contention, not a code defect — no action needed on this plan's account, but it reinforces the existing STATE.md Deferred Item recommending the CI-side investigation continue (`layer-a-envtest-flakes-pr9`).
- The `tide-test` kind cluster was deleted by this run's own `AfterSuite` (Layer B's suite teardown) — 57-18 will need to (re-)create one via `make test-int-kind-prep` or equivalent.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-27*

## Self-Check: PASSED

- FOUND: internal/subagent/anthropic/subagent.go
- FOUND: internal/subagent/common/templates/plan_planner.tmpl
- FOUND: .planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-17-SUMMARY.md
- FOUND commit: 740c0f7e (Task 1)
- FOUND commit: 3566fa94 (Task 2)
