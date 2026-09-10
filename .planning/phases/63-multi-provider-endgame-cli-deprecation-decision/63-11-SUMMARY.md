---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 11
subsystem: infra
tags: [kubernetes, tidepool, reduce, langgraph, kind, fixture, testing, helm, chart]

# Dependency graph
requires:
  - phase: 63-08
    provides: the ported LangGraph reduce role (reduce_prompt.py, __main__.py's reduce branch, ROLE_REGISTRY["reduce"])
  - phase: 63-10
    provides: the LangGraph-dispatch fixture conventions this plan's fixture follows (namespace.yaml + hierarchy.yaml two-file pattern, reader Pod idiom)
provides:
  - a live kind fixture (reduce-langgraph-fixture/) proving a real N=2 tidepool judge/reduce dispatch on the LangGraph image, re-run to a genuine PASS after an operator credit top-up
  - a root-fixed product defect: the reduce dispatch's empty user-turn prompt (buildReduceEnvelopeIn now sets a non-empty EnvelopeIn.Prompt)
  - a RESULT.md documenting both the original FAIL (external credit exhaustion, not a code defect) and the re-lap PASS with full two-channel winner evidence
  - the chart and manager default subagent image flipped from the deprecated CLI image to the LangGraph image (charts/tide/values.yaml subagent.defaults.image, cmd/manager/main.go compiled fallback)
affects: [63-12, 63-13, chart-default-image-flip]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Config-declared tidepool Task dispatch bypasses the owning Plan's ValidationState gate — apply the hierarchy in two stages (yq-filtered) when a Task is hand-authored alongside its Project"
    - "EnvelopeIn.Prompt has no omitempty and is unconditionally sent as the LangGraph agent loop's user-turn message content — every role's envelope builder must set a non-empty value"
    - "charts/tide/values.yaml and charts/tide/templates/deployment.yaml are helmify-generated OUTPUT, not source — the true source of truth for hand-maintained chart content is hack/helm/tide-values.yaml (copied verbatim) and hack/helm/augment-tide-chart.sh's embedded Python string blocks (idempotently re-injected into a fresh helmify deployment.yaml). Edit charts/tide/ directly and `make helm`/`make verify-chart-reproducible` will silently revert it on the next regeneration."
    - "kubectl create secret --from-file preserves a source file's raw bytes verbatim, including a trailing newline; --from-literal=\"$(cat file)\" strips it via command substitution. A trailing newline in an API-key Secret surfaces as net/http: invalid header field value at the credproxy sidecar, not at secret-creation time."

key-files:
  created:
    - test/integration/kind/testdata/reduce-langgraph-fixture/namespace.yaml
    - test/integration/kind/testdata/reduce-langgraph-fixture/hierarchy.yaml
    - test/integration/kind/testdata/reduce-langgraph-fixture/README.md
    - .planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-11-reduce-live-proof/RESULT.md
  modified:
    - internal/controller/task_controller.go
    - internal/controller/task_controller_test.go
    - charts/tide/values.yaml
    - charts/tide/templates/deployment.yaml
    - hack/helm/tide-values.yaml
    - hack/helm/augment-tide-chart.sh
    - cmd/manager/main.go

key-decisions:
  - "Task 2 (the chart/manager default-image flip to LangGraph) IS performed in this execution — Task 1's re-lap reached a genuine RESULT: PASS with a real reduce.winner observed on two independent channels."
  - "The empty-user-turn-prompt defect found live is fixed at the root (buildReduceEnvelopeIn sets EnvelopeIn.Prompt to a deterministic kickoff string) rather than worked around in the Python image, since the judging contract belongs entirely in the system prompt and the Go side is the only layer with 'this is a reduce dispatch' context at construction time."
  - "The chart default-image edit was made in hack/helm/tide-values.yaml and hack/helm/augment-tide-chart.sh (the true source), not directly in charts/tide/ — a direct edit there was silently reverted by make verify-chart-reproducible's regeneration step; the plan's own files_modified list named charts/tide/values.yaml and charts/tide/templates/deployment.yaml, but those are helmify OUTPUT and required the two hack/helm/ source files as an additional, necessary edit (Rule 3 — blocking issue)."
  - "The Anthropic credit-balance exhaustion that blocked the original attempt was independently confirmed via a direct, out-of-cluster curl probe against the real API — not assumed from the in-cluster error alone; the same probe pattern was reused as this session's credit pre-flight before any cluster spend."

patterns-established:
  - "Fixtures that hand-author a config-declared tidepool Task alongside their owning Project MUST split the apply into two kubectl passes (Task withheld until the clone completes) — expandConfigDeclaredTidepool bypasses the ordinary ValidationState gate that protects ordinary planner-emitted Tasks from the same race."
  - "Any chart-default flip in charts/tide/values.yaml or charts/tide/templates/deployment.yaml must be authored in hack/helm/tide-values.yaml / hack/helm/augment-tide-chart.sh and then regenerated via `make helm` — editing the charts/ output directly is silently clobbered by the next `make helm` or `make verify-chart-reproducible` invocation."

requirements-completed: [MIG-06]

# Metrics
duration: ~50min (Task 1, original FAIL lap) + ~35min (re-lap to PASS) + ~20min (Task 2)
completed: 2026-08-12
---

# Phase 63 Plan 11: Live Tidepool Reduce Proof on the LangGraph Image, Then the Default-Image Flip Summary

**Live billable proof of the ported LangGraph reduce path found and root-fixed a real ship-blocker (empty user-turn prompt), was re-run to a genuine PASS after an operator Anthropic credit top-up, and — gated on that PASS — the chart and manager defaults now dispatch the LangGraph image at every level instead of the deprecated CLI subagent.**

## Performance

- **Duration:** ~50 min (Task 1 original lap, FAIL) + ~35 min (Task 1 re-lap, PASS) + ~20 min (Task 2)
- **Completed:** 2026-08-12
- **Tasks:** 2 of 2 complete
- **Files modified:** 11 total across both laps (4 fixture/evidence files, 2 product/test files from the empty-prompt fix, 5 chart/manager files from the default flip — 2 helmify-output + 2 hack/helm/ source + 1 Go source)

## Accomplishments

- Built a live, real-spend kind fixture (`reduce-langgraph-fixture/`) that pins BOTH tidepool siblings and the judge reduce to the LangGraph image via `Project.Spec.Subagent.Levels.Task.Image` — grep-verified zero CLI-subagent references anywhere in the fixture.
- Found, root-caused, and fixed (RED-first) a genuine product defect: `buildReduceEnvelopeIn` never set `EnvelopeIn.Prompt`, so every LangGraph reduce dispatch sent an empty user-turn message, which the Anthropic API rejects outright (400). This is exactly the class of "wired but never ran the shipped path" defect this plan exists to catch.
- After the operator topped up the Anthropic account, re-ran a credit pre-flight (a single cheap-tier `/v1/messages` call, HTTP 200 confirmed before any cluster spend) and then the full live proof on a fresh kind cluster built from this worktree's merged-fix HEAD.
- Both tidepool siblings and the judge reduce reached **Succeeded**. The reduce Task's `out.json` and its Job's own termination message both carry the identical real winner, `reduce.winner = "reduce-langgraph-fixture-reduce-s0"`, confirmed via two independent channels. The Task's own condition (`TidepoolJudgeApproved`, "tidepool judge selected winner...") confirms the controller consumed the winner rather than failing closed.
- Found and fixed one more session-local (not product, not fixture) defect mid-relap: seeding `ANTHROPIC_API_KEY` via `kubectl create secret --from-file` preserved the key file's trailing newline, which the in-pod `credproxy` sidecar's `net/http` client rejected as an invalid header value on both siblings. Recreated the Secret from a newline-stripped copy; documented in RESULT.md as a re-lap-only setup mistake, distinct from the original product/fixture defects.
- Re-confirmed the reduce role's zero-tools guarantee both statically (`ROLE_REGISTRY['reduce'] == ([], ToolStrategy(ReduceDecision))`, same image digest as before) and via this lap's live dispatch producing no tool-call artifacts in either the pod logs or the structured `ReduceDecision`-shaped response.
- Gated on `RESULT: PASS`, flipped `charts/tide/values.yaml`'s `subagent.defaults.image` and `cmd/manager/main.go`'s compiled `CLAUDE_SUBAGENT_IMAGE` fallback from the deprecated `tide-claude-subagent` to `tide-langgraph-verifier` — discovered mid-task that `charts/tide/` is helmify-generated OUTPUT, not source, and redirected the edit to the true source (`hack/helm/tide-values.yaml`, `hack/helm/augment-tide-chart.sh`) before regenerating via `make helm`.
- `helm template charts/tide` renders `CLAUDE_SUBAGENT_IMAGE` as `ghcr.io/jsquirrelz/tide-langgraph-verifier:1.0.9` (chart appVersion appended to the bare ref, as designed) — verbatim confirmation the flip reaches the actual rendered manifest.

## Task Commits

Each unit of work was committed atomically:

1. **Fixture authoring + apply-order fix** — `5f5f08e3` (test) — creates `reduce-langgraph-fixture/` with the two-stage apply already folded in from the first live attempt's own discovery.
2. **RED regression test** — `34d765b4` (test) — `TestBuildReduceEnvelopeInNonEmptyPrompt`, confirmed failing against pre-fix code.
3. **GREEN product fix** — `93585ad8` (fix) — `reduceKickoffPrompt` constant + `buildReduceEnvelopeIn` sets `EnvelopeIn.Prompt`.
4. **RESULT.md (original FAIL)** — `64e5c4d4` (docs) — the full first-lap live-proof record, honestly marked `RESULT: FAIL` (external credit exhaustion, two real defects found+fixed along the way).
5. **SUMMARY.md (incomplete-state record)** — `04e17ec8` (docs) — recorded the plan as incomplete pending operator credit top-up (superseded by this SUMMARY).
6. **Worktree merge** — `3760fc13` — merged Task 1's fix + FAIL record onto `main`.
7. **RESULT.md re-lap to PASS** — `f8b7362f` (test) — appended the credit pre-flight, the re-run's two-channel winner evidence, the session-local secret-newline fix, and the final `RESULT: PASS` verdict.
8. **Default-image flip** — `5feb9fc8` (feat) — `subagent.defaults.image` → `tide-langgraph-verifier` in both `hack/helm/tide-values.yaml` (source) and the regenerated `charts/tide/values.yaml` / `charts/tide/templates/deployment.yaml`, plus `cmd/manager/main.go`'s compiled fallback and `hack/helm/augment-tide-chart.sh`'s injected comment.

**Plan metadata:** this commit (docs: this SUMMARY.md).

_Note: this is a TDD-shaped defect fix (RED → GREEN) discovered mid-proof, not a pre-planned TDD task — the plan's own tasks are `type="auto"`, not `tdd="true"`._

## Files Created/Modified

- `test/integration/kind/testdata/reduce-langgraph-fixture/namespace.yaml` - Namespace + PVC + warmup/reader Pods + ServiceAccounts/Role/RoleBinding for the live proof.
- `test/integration/kind/testdata/reduce-langgraph-fixture/hierarchy.yaml` - Project/Milestone/Phase/Plan/Task (config-declared tidepool, N=2, LangGraph-pinned) with the two-stage-apply race documented in its own header.
- `test/integration/kind/testdata/reduce-langgraph-fixture/README.md` - Numbered operator apply order, including the rogue-Job sweep and the `kubectl exec -i` fix.
- `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-11-reduce-live-proof/RESULT.md` - Full live-proof record: original FAIL lap (two real defects found+fixed, external credit blocker), re-lap PASS (credit pre-flight, two-channel winner evidence, session-local secret-newline fix), teardown confirmation for both laps.
- `internal/controller/task_controller.go` - `reduceKickoffPrompt` constant; `buildReduceEnvelopeIn` now sets `EnvelopeIn.Prompt`.
- `internal/controller/task_controller_test.go` - `TestBuildReduceEnvelopeInNonEmptyPrompt` regression test.
- `hack/helm/tide-values.yaml` - `subagent.defaults.image` flipped to `tide-langgraph-verifier`; surrounding comment rewritten to describe the LangGraph default, the CLI deprecation, and the gating live-proof reference.
- `hack/helm/augment-tide-chart.sh` - `ENV3_BLOCK` gains the "NAME IS HISTORICAL" comment on `CLAUDE_SUBAGENT_IMAGE` in the injected deployment.yaml template fragment.
- `charts/tide/values.yaml` - Regenerated via `make helm` from the `hack/helm/tide-values.yaml` source edit above.
- `charts/tide/templates/deployment.yaml` - Regenerated via `make helm` from the `hack/helm/augment-tide-chart.sh` source edit above.
- `cmd/manager/main.go` - Compiled `CLAUDE_SUBAGENT_IMAGE` fallback now names `ghcr.io/jsquirrelz/tide-langgraph-verifier:v0.1.0-dev` instead of the CLI image, same dev-tag shape.

## Decisions Made

- Root-fixed the empty-prompt defect on the Go side (`buildReduceEnvelopeIn`) rather than defaulting it in the Python agent loop — the reduce role's judging content belongs entirely in the system prompt (unaffected), and Go is the only layer with per-dispatch-purpose context at construction time.
- Did not attempt to "wait out" or retry around the original Anthropic credit exhaustion — the error message and a direct out-of-cluster probe both unambiguously identified an account-billing state that required operator action, not a transient condition. Ran a credit pre-flight before any cluster spend on this re-lap, per the same pattern.
- Edited `hack/helm/tide-values.yaml` and `hack/helm/augment-tide-chart.sh` instead of hand-editing `charts/tide/values.yaml` / `charts/tide/templates/deployment.yaml` directly, after `make verify-chart-reproducible` demonstrated the direct edit gets silently reverted on regeneration — this is the chart's actual source-of-truth boundary, not a deviation from "chart-first" but its correct application.
- Left `images.claudeSubagent` untouched in `charts/tide/values.yaml` / `hack/helm/tide-values.yaml`, per the plan's explicit instruction — its removal is coupled to plan 63-13's release-matrix change.
- Did not modify `test/integration/kind/projects_pvc_test.go` — none of the three named chart-template contract tests assert the CLI image string; they assert sourcing mechanics (`.Values.subagent.defaults.image`, the absent flag, the empty-image render guard), which are unaffected by a value-only flip.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking issue] Config-declared tidepool Task apply-order race**
- **Found during:** Task 1, first live attempt
- **Issue:** Applying `hierarchy.yaml`'s Project+Task together let `expandConfigDeclaredTidepool` dispatch both siblings before the Project's clone Job populated `Status.Git.BranchName`, producing a real (zero-cost) `worktree-setup-failed: empty branch` failure on both.
- **Fix:** Split the apply into two `yq`-filtered passes (everything except the Task, then the Task alone, after clone completes) — documented in `hierarchy.yaml`'s and `README.md`'s own comments.
- **Files modified:** `test/integration/kind/testdata/reduce-langgraph-fixture/hierarchy.yaml`, `README.md`
- **Verification:** Second live attempt's siblings dispatched cleanly with no race; re-confirmed on the re-lap.
- **Committed in:** `5f5f08e3`

**2. [Rule 1 - Bug] `kubectl exec` prompt-seeding silently wrote a 0-byte file**
- **Found during:** Task 1, prompt-seeding step
- **Issue:** The documented `kubectl exec ... -- sh -c "cat > file" <<< "$VAR"` command omitted `-i`, so no stdin was attached; the command exited 0 but wrote an empty file.
- **Fix:** Added `-i` to the `kubectl exec` invocation in `README.md`.
- **Files modified:** `test/integration/kind/testdata/reduce-langgraph-fixture/README.md`
- **Verification:** Re-ran the seed step with `-i`; confirmed the file's real byte count (644, then 630 on the re-lap) and content via `cat`.
- **Committed in:** `5f5f08e3`

**3. [Rule 1 - Bug] `buildReduceEnvelopeIn` never sets `EnvelopeIn.Prompt` (PRODUCT defect)**
- **Found during:** Task 1, first live attempt's reduce judge dispatch
- **Issue:** The LangGraph reduce role's user-turn message was always empty, causing every real reduce dispatch to fail with the provider's 400 "user messages must have non-empty content".
- **Fix:** Added `reduceKickoffPrompt` constant and set `envIn.Prompt = reduceKickoffPrompt` in `buildReduceEnvelopeIn`; RED-first regression test added.
- **Files modified:** `internal/controller/task_controller.go`, `internal/controller/task_controller_test.go`
- **Verification:** `TestBuildReduceEnvelopeInNonEmptyPrompt` RED (`34d765b4`) then GREEN (`93585ad8`); `go build`/`go vet` clean; broader `buildEnvelopeIn`/`buildReduceEnvelopeIn` test set still passes; confirmed live on the re-lap — the judge reached a real completed dispatch with this fix in place.
- **Committed in:** `34d765b4` (RED), `93585ad8` (GREEN)

**4. [Rule 1 - Bug] `kubectl create secret --from-file` preserved a trailing newline, breaking the credproxy header (session-local, re-lap only)**
- **Found during:** Task 1 re-lap, first apply of the fixed secret
- **Issue:** `~/.tide/anthropic.key` ends with `\n` (109 bytes); `--from-file` copies the file's raw bytes verbatim into the Secret, so `ANTHROPIC_API_KEY` carried the newline. Go's `net/http` client inside the `credproxy` sidecar rejected it: `invalid header field value for "Authorization"` / `"X-Api-Key"`. Both siblings failed pre-model within ~11s.
- **Fix:** Stripped the trailing newline with `tr -d '\n'` into a scratchpad temp file, recreated the Secret with `--from-file` against the trimmed copy, verified the stored Secret's decoded byte length (108, one less than the raw file) without ever decoding/printing the key value, and deleted the scratchpad temp file immediately after. Deleted and re-applied the three failed Task CRs to re-trigger `expandConfigDeclaredTidepool` cleanly.
- **Files modified:** none (cluster-only setup fix; not a code or fixture change — the README's own documented recipe, `--from-literal=ANTHROPIC_API_KEY="$(cat ...)"`, already avoids this via command-substitution newline-stripping).
- **Verification:** Both siblings and the judge subsequently reached `Succeeded` with real dispatches.
- **Committed in:** documented in the RESULT.md re-lap section (`f8b7362f`); no source change was needed.

**5. [Rule 3 - Blocking issue] `charts/tide/values.yaml` and `charts/tide/templates/deployment.yaml` are helmify OUTPUT, not source**
- **Found during:** Task 2, after the first direct edit to `charts/tide/values.yaml`'s `subagent.defaults.image` was silently reverted by `make verify-chart-reproducible`
- **Issue:** The plan's own `files_modified` list named `charts/tide/values.yaml` and `charts/tide/templates/deployment.yaml`, but those files are regenerated from `hack/helm/tide-values.yaml` (copied verbatim) and `hack/helm/augment-tide-chart.sh` (Python-injected blocks into a fresh helmify deployment.yaml) on every `make helm` invocation — a direct edit does not survive.
- **Fix:** Made the equivalent edit in both `hack/helm/tide-values.yaml` and `hack/helm/augment-tide-chart.sh`'s `ENV3_BLOCK`, then ran `make helm` to regenerate `charts/tide/` correctly, then re-verified all acceptance criteria against the regenerated output.
- **Files modified:** `hack/helm/tide-values.yaml`, `hack/helm/augment-tide-chart.sh` (in addition to the plan's named `charts/tide/values.yaml`, `charts/tide/templates/deployment.yaml`)
- **Verification:** `make verify-chart-reproducible` exits 0 once the `hack/helm/` source edit and the regenerated `charts/` output are staged together; re-ran `make helm-lint-validate`, `make helm-assert`, and the three named Go tests, all green.
- **Committed in:** `5feb9fc8`

---

**Total deviations:** 5 auto-fixed (3 Rule 1, 2 Rule 3).
**Impact on plan:** All five were necessary for correctness — two block the fixture from ever producing a real dispatch, one is a genuine ship-blocking product defect the plan exists to surface, one is a session-local setup mistake with no source-code footprint, and one is a structural correction to which files actually needed editing to make the flip land and stay landed. No scope creep: every fix stayed scoped to the reduce dispatch path, this fixture, or the default-image flip's own source of truth.

## Issues Encountered

**Resolved:** The Anthropic account backing `~/.tide/anthropic.key` ran out of credit balance during the original Task 1 attempt, blocking the live proof from reaching a passing `reduce.winner`. The operator topped up the account. This session's credit pre-flight (a single cheap-tier `/v1/messages` call) confirmed HTTP 200 before any cluster spend, and the re-lap completed to a genuine `RESULT: PASS`.

## Known Stubs

None — the fixture dispatches real Jobs against real images; no stubs were introduced.

## Threat Flags

None — this plan introduces no new network endpoints, auth paths, or schema changes. The fixture's threat register (T-63-11-01 through T-63-11-SC) is unchanged from the plan's own authored register:
- T-63-11-01 (DoS, flip onto unproven path): mitigated — Task 2 was hard-gated on Task 1's genuine `RESULT: PASS`, not a stub or unit test.
- T-63-11-02 (EoP, reduce role acquiring tools): mitigated — zero-tools evidence re-confirmed both statically and live.
- T-63-11-03 (Tampering, stale image): mitigated — pre-spend digests recorded and matched the fix-carrying build both laps.
- T-63-11-04 (DoS, breaking operator overrides): mitigated — `CLAUDE_SUBAGENT_IMAGE` env name and `subagent.defaults.image` key path unchanged; all three chart-template contract tests pass unmodified; `verify-chart-reproducible` green.
- T-63-11-05 (Repudiation, described vs captured winner): mitigated — `reduce.winner` quoted verbatim from the captured `out.json` above, matched against the Job termination message's `reduceWinner` — two independent channels.
- T-63-11-SC (Tampering, npm/pip/cargo installs): mitigated — no package installs in this plan.

## User Setup Required

None remaining. The Anthropic account top-up requested at the end of the prior execution has been applied and verified; no further manual action is needed for this plan.

## Next Phase Readiness

- **This plan (63-11) is COMPLETE.** Both tasks executed: the live reduce proof reached `RESULT: PASS`, and the chart/manager default-image flip landed gated on that proof.
- **Plans 63-12/63-13** (the coupled CLI-removal work, per `63-CONTEXT.md` D-02/D-03) are now unblocked — the default flip they were sequenced behind has landed.
- `images.claudeSubagent` remains in the chart intentionally, pending plan 63-13's coupled release-matrix removal.
- The product fix (`reduceKickoffPrompt`) and the chart source-of-truth lesson (edit `hack/helm/`, not `charts/tide/` directly) are both independently valuable beyond this plan.

---
*Phase: 63-multi-provider-endgame-cli-deprecation-decision*
*Completed: 2026-08-12*

## Self-Check: PASSED

All declared created/modified files verified present on disk. All 8 commit hashes (`5f5f08e3`, `34d765b4`, `93585ad8`, `64e5c4d4`, `04e17ec8`, `3760fc13`, `f8b7362f`, `5feb9fc8`) confirmed present in `git log --oneline --all`.
