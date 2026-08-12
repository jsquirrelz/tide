---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 11
subsystem: infra
tags: [kubernetes, tidepool, reduce, langgraph, kind, fixture, testing]

# Dependency graph
requires:
  - phase: 63-08
    provides: the ported LangGraph reduce role (reduce_prompt.py, __main__.py's reduce branch, ROLE_REGISTRY["reduce"])
  - phase: 63-10
    provides: the LangGraph-dispatch fixture conventions this plan's fixture follows (namespace.yaml + hierarchy.yaml two-file pattern, reader Pod idiom)
provides:
  - a live kind fixture (reduce-langgraph-fixture/) proving a real N=2 tidepool judge/reduce dispatch on the LangGraph image
  - a root-fixed product defect: the reduce dispatch's empty user-turn prompt (buildReduceEnvelopeIn now sets a non-empty EnvelopeIn.Prompt)
  - a RESULT.md documenting the live-proof attempt, honestly recorded as FAIL (blocked by external Anthropic credit exhaustion, not a code defect)
affects: [63-12, 63-13, chart-default-image-flip]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Config-declared tidepool Task dispatch bypasses the owning Plan's ValidationState gate — apply the hierarchy in two stages (yq-filtered) when a Task is hand-authored alongside its Project"
    - "EnvelopeIn.Prompt has no omitempty and is unconditionally sent as the LangGraph agent loop's user-turn message content — every role's envelope builder must set a non-empty value"

key-files:
  created:
    - test/integration/kind/testdata/reduce-langgraph-fixture/namespace.yaml
    - test/integration/kind/testdata/reduce-langgraph-fixture/hierarchy.yaml
    - test/integration/kind/testdata/reduce-langgraph-fixture/README.md
    - .planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-11-reduce-live-proof/RESULT.md
  modified:
    - internal/controller/task_controller.go
    - internal/controller/task_controller_test.go

key-decisions:
  - "Task 2 (the chart/manager default-image flip to LangGraph) is NOT performed in this execution — the plan's own hard gate requires RESULT.md to read RESULT: PASS, and it does not."
  - "The empty-user-turn-prompt defect found live is fixed at the root (buildReduceEnvelopeIn sets EnvelopeIn.Prompt to a deterministic kickoff string) rather than worked around in the Python image, since the judging contract belongs entirely in the system prompt and the Go side is the only layer with 'this is a reduce dispatch' context at construction time."
  - "The Anthropic credit-balance exhaustion blocking full completion was independently confirmed via a direct, out-of-cluster curl probe against the real API — not assumed from the in-cluster error alone."

patterns-established:
  - "Fixtures that hand-author a config-declared tidepool Task alongside their owning Project MUST split the apply into two kubectl passes (Task withheld until the clone completes) — expandConfigDeclaredTidepool bypasses the ordinary ValidationState gate that protects ordinary planner-emitted Tasks from the same race."

requirements-completed: []  # MIG-06 NOT complete — Task 2 (the actual chart/manager flip this requirement needs) did not run; only the gating proof was attempted.

# Metrics
duration: ~50min
completed: 2026-08-12
---

# Phase 63 Plan 11: Live Tidepool Reduce Proof on the LangGraph Image Summary

**Live billable proof of the ported LangGraph reduce path found and root-fixed a real ship-blocker (empty user-turn prompt) but could not reach a passing result before the funded Anthropic account ran out of credit — Task 2's chart default-image flip is deliberately NOT performed, per the plan's own hard gate.**

## Performance

- **Duration:** ~50 min
- **Completed:** 2026-08-12
- **Tasks:** 1 of 2 attempted (Task 1 ran to a documented FAIL; Task 2 correctly skipped on the gate)
- **Files modified:** 6 (3 fixture files, 1 RESULT.md, 1 product fix, 1 regression test)

## Accomplishments

- Built a live, real-spend kind fixture (`reduce-langgraph-fixture/`) that pins BOTH tidepool siblings and the judge reduce to the LangGraph image via `Project.Spec.Subagent.Levels.Task.Image` — grep-verified zero CLI-subagent references anywhere in the fixture.
- Found, root-caused, and fixed (RED-first) a genuine product defect: `buildReduceEnvelopeIn` never set `EnvelopeIn.Prompt`, so every LangGraph reduce dispatch sent an empty user-turn message, which the Anthropic API rejects outright (400). This is exactly the class of "wired but never ran the shipped path" defect this plan exists to catch — nothing in the codebase had exercised the reduce role's user-turn construction against a real model until this proof.
- Found and fixed a second, fixture-only defect: applying a config-declared tidepool Task in the same `kubectl apply` as its owning Project races `expandConfigDeclaredTidepool` (which bypasses the ordinary `ValidationState` gate) against the Project's own clone Job.
- Confirmed, via a direct out-of-cluster API probe, that the funded Anthropic account backing `~/.tide/anthropic.key` has run out of credit balance — an external condition, not a code or fixture defect — which is why the live proof could not be driven to a passing `reduce.winner`.
- Confirmed, in-image, that the deployed `tide-langgraph-verifier:test`'s `ROLE_REGISTRY["reduce"]` carries zero tools (`agent.ROLE_REGISTRY['reduce'] == ([], ToolStrategy(ReduceDecision))`), a static but genuine guarantee — live runtime confirmation is still pending a completed dispatch.

## Task Commits

Each unit of work was committed atomically:

1. **Fixture authoring + apply-order fix** — `5f5f08e3` (test) — creates `reduce-langgraph-fixture/` with the two-stage apply already folded in from the first live attempt's own discovery.
2. **RED regression test** — `34d765b4` (test) — `TestBuildReduceEnvelopeInNonEmptyPrompt`, confirmed failing against pre-fix code.
3. **GREEN product fix** — `93585ad8` (fix) — `reduceKickoffPrompt` constant + `buildReduceEnvelopeIn` sets `EnvelopeIn.Prompt`.
4. **RESULT.md** — `64e5c4d4` (docs) — the full live-proof record, honestly marked `RESULT: FAIL`.

**Plan metadata:** this commit (docs: this SUMMARY.md).

_Note: this is a TDD-shaped defect fix (RED → GREEN) discovered mid-proof, not a pre-planned TDD task — the plan's own tasks are `type="auto"`, not `tdd="true"`._

## Files Created/Modified

- `test/integration/kind/testdata/reduce-langgraph-fixture/namespace.yaml` - Namespace + PVC + warmup/reader Pods + ServiceAccounts/Role/RoleBinding for the live proof.
- `test/integration/kind/testdata/reduce-langgraph-fixture/hierarchy.yaml` - Project/Milestone/Phase/Plan/Task (config-declared tidepool, N=2, LangGraph-pinned) with the two-stage-apply race documented in its own header.
- `test/integration/kind/testdata/reduce-langgraph-fixture/README.md` - Numbered operator apply order, including the rogue-Job sweep and the `kubectl exec -i` fix.
- `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-11-reduce-live-proof/RESULT.md` - Full live-proof record: two attempts, both real defects found+fixed, final blocker, teardown confirmation.
- `internal/controller/task_controller.go` - `reduceKickoffPrompt` constant; `buildReduceEnvelopeIn` now sets `EnvelopeIn.Prompt`.
- `internal/controller/task_controller_test.go` - `TestBuildReduceEnvelopeInNonEmptyPrompt` regression test.

## Decisions Made

- Root-fixed the empty-prompt defect on the Go side (`buildReduceEnvelopeIn`) rather than defaulting it in the Python agent loop — the reduce role's judging content belongs entirely in the system prompt (unaffected), and Go is the only layer with per-dispatch-purpose context at construction time.
- Did not attempt to "wait out" or retry around the Anthropic credit exhaustion — the error message and a direct out-of-cluster probe both unambiguously identify an account-billing state that requires operator action, not a transient condition.
- Followed the plan's explicit instruction literally: "If the winner is empty... record RESULT: FAIL, root-cause it, surface it, and do NOT proceed to Task 2." Task 2 was not attempted.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking issue] Config-declared tidepool Task apply-order race**
- **Found during:** Task 1, first live attempt
- **Issue:** Applying `hierarchy.yaml`'s Project+Task together let `expandConfigDeclaredTidepool` dispatch both siblings before the Project's clone Job populated `Status.Git.BranchName`, producing a real (zero-cost) `worktree-setup-failed: empty branch` failure on both.
- **Fix:** Split the apply into two `yq`-filtered passes (everything except the Task, then the Task alone, after clone completes) — documented in `hierarchy.yaml`'s and `README.md`'s own comments.
- **Files modified:** `test/integration/kind/testdata/reduce-langgraph-fixture/hierarchy.yaml`, `README.md`
- **Verification:** Second live attempt's siblings dispatched cleanly with no race.
- **Committed in:** `5f5f08e3` (folded into the fixture's first commit, since the fixture had not yet been committed when the race was discovered)

**2. [Rule 1 - Bug] `kubectl exec` prompt-seeding silently wrote a 0-byte file**
- **Found during:** Task 1, prompt-seeding step
- **Issue:** The documented `kubectl exec ... -- sh -c "cat > file" <<< "$VAR"` command omitted `-i`, so no stdin was attached; the command exited 0 but wrote an empty file.
- **Fix:** Added `-i` to the `kubectl exec` invocation in `README.md`.
- **Files modified:** `test/integration/kind/testdata/reduce-langgraph-fixture/README.md`
- **Verification:** Re-ran the seed step with `-i`; confirmed the file's real byte count (644) and content via `cat`.
- **Committed in:** `5f5f08e3`

**3. [Rule 1 - Bug] `buildReduceEnvelopeIn` never sets `EnvelopeIn.Prompt` (PRODUCT defect)**
- **Found during:** Task 1, first live attempt's reduce judge dispatch
- **Issue:** The LangGraph reduce role's user-turn message was always empty, causing every real reduce dispatch to fail with the provider's 400 "user messages must have non-empty content".
- **Fix:** Added `reduceKickoffPrompt` constant and set `envIn.Prompt = reduceKickoffPrompt` in `buildReduceEnvelopeIn`; RED-first regression test added.
- **Files modified:** `internal/controller/task_controller.go`, `internal/controller/task_controller_test.go`
- **Verification:** `TestBuildReduceEnvelopeInNonEmptyPrompt` RED (`34d765b4`) then GREEN (`93585ad8`); `go build`/`go vet` clean; broader `buildEnvelopeIn`/`buildReduceEnvelopeIn` test set still passes.
- **Committed in:** `34d765b4` (RED), `93585ad8` (GREEN)

---

**Total deviations:** 3 auto-fixed (2 Rule 1, 1 Rule 3).
**Impact on plan:** All three were necessary for correctness — two block the fixture from ever producing a real dispatch, one is a genuine ship-blocking product defect the plan exists to surface before the default-image flip. No scope creep: the fixes stayed scoped to the reduce dispatch path and this fixture.

## Issues Encountered

**External blocker (not resolved by this executor):** the Anthropic account backing `~/.tide/anthropic.key` has run out of credit balance. Confirmed via a direct, out-of-cluster `curl` against `https://api.anthropic.com/v1/messages` using the same key, independent of the cluster/credproxy path — reproduced the identical 400 "Your credit balance is too low" error. This blocks the live proof from reaching a passing `reduce.winner`, and therefore blocks Task 2 per the plan's hard gate. Requires operator action (top up the account or supply a different funded key) before a re-run.

## Known Stubs

None — the fixture dispatches real Jobs against real images; no stubs were introduced.

## Threat Flags

None — this plan introduces no new network endpoints, auth paths, or schema changes. The fixture's threat register (T-63-11-01 through T-63-11-SC) is unchanged from the plan's own authored register; the live-proof evidence gate it describes fired exactly as designed (a real defect blocked the flip, and the flip did not happen).

## User Setup Required

**External service requires manual action.** The Anthropic account backing `~/.tide/anthropic.key` needs a credit-balance top-up before this plan's live proof can complete. No dashboard configuration or environment variable changes are needed — the existing key and secret plumbing are correct and were exercised successfully (both tidepool siblings dispatched and, in the first attempt, both `Succeeded` with real model calls before the account ran dry).

## Next Phase Readiness

- **This plan (63-11) is INCOMPLETE.** Task 1 ran to an honest `RESULT: FAIL` (external blocker, not a code defect); Task 2 (the chart/manager default-image flip) was correctly NOT performed per the plan's own gate.
- **Required before re-running:** an operator credit top-up on the Anthropic account, then a fresh live run of `test/integration/kind/testdata/reduce-langgraph-fixture/` (README.md) on a new kind cluster, with images rebuilt from current `main` (which now carries the `reduceKickoffPrompt` fix). The siblings and the judge should both reach `Succeeded` this time, with a real `reduce.winner` observable in both the reduce Task's `out.json` and its Job's termination message.
- **On a genuine `RESULT: PASS`:** re-invoke this plan (or its Task 2 directly) to perform the actual chart (`charts/tide/values.yaml`, `charts/tide/templates/deployment.yaml`) and manager (`cmd/manager/main.go`) default-image flip, plus the `projects_pvc_test.go` assertion check.
- **Plans 63-12/63-13** (the coupled CLI-removal work, per `63-CONTEXT.md` D-02/D-03) remain blocked on this plan's Task 2 landing, since the removal is sequenced strictly after the default flip.
- The product fix (`reduceKickoffPrompt`) is independently valuable and already merged regardless of this plan's incompleteness — any future reduce dispatch on the LangGraph image now sends a valid non-empty user turn.

---
*Phase: 63-multi-provider-endgame-cli-deprecation-decision*
*Completed: 2026-08-12*

## Self-Check: PASSED

All declared created/modified files verified present on disk. All 4 commit hashes (`5f5f08e3`, `34d765b4`, `93585ad8`, `64e5c4d4`) confirmed present in `git log --oneline --all`.
