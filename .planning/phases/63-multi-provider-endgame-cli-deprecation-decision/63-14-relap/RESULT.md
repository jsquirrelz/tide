# 63-14 relap — LEG 3 fixture-collision fix + live re-lap

**Date:** 2026-08-12
**Cluster:** kind-tide-test (fresh, created/torn down for this run)
**Vendor/model:** anthropic / claude-haiku-4-5

## Outcome

**Partial success — the targeted defect is fixed and confirmed live; a
second, deeper, pre-existing defect surfaced and blocks the record from
reaching all-PASS.** `TestEnabledVendorsHaveConformanceRecord` remains RED
for anthropic (confirmed: `go test ./pkg/dispatch/ -run
TestEnabledVendorsHaveConformanceRecord -count=1` fails on
`leg "executor-smoke" is not PASS (got "FAIL")`).

## What this relap fixed (confirmed)

Gap plan 63-14 root-caused LEG 3 (executor-smoke) as a git merge conflict:
the fixture's two same-wave Tasks (the hand-authored `conformance-fixture-task`
and the planner-materialized `add-salute-function`) both independently
instructed inserting a new `fmt.Println` line "immediately after the
existing Greeting print" in the SAME 12-line `main.go` — a false
independence declaration in the FIXTURE, not a TIDE product bug.

This relap changed both Tasks' targets to be structurally disjoint: each
now creates its OWN new file (`conform.go` / `salute.go`, each with its own
`func init()` print) instead of sharing an anchor point in `main.go`.
Changed files:
- `test/integration/kind/testdata/conformance-fixture/hierarchy.yaml` —
  `outcomePrompt` (Task B, salute.go) + the hand-authored Task's
  `filesTouched`/`declaredOutputPaths`/`gateCommand` (Task A, conform.go),
  plus a header comment recording the fix rationale.
- `hack/scripts/conformance-provider.sh` — Step 5's seeded `PROMPT_JSON`
  (Task A, conform.go) + LEG 3's evidence check (now expects `conform.go`,
  not `main.go`).
- `test/integration/kind/testdata/conformance-fixture/README.md` — mirrored
  the same prompt/evidence text for manual reproduction parity.

**Confirmed live**, via direct PVC inspection of the locally-integrated run
branch worktree: `conform.go` and `salute.go` both present with correct
content, `main.go` byte-identical to the base fixture (untouched by either
Task). Both per-Plan wave-integration push Jobs
(`tide-push-wave-2ddb22df-...`, `tide-push-wave-7ad0de26-...`) printed
`merged 2 task branch(es) ... locally` with exit 0 — a clean 3-way merge,
zero conflict, for the first time in this fixture's history.

## What blocks LEG 3 now (root-caused, NOT fixed — out of scope)

The project-level boundary push (`tide-push-cc395714-...`, the Job that
actually commits+pushes the run branch to the remote) fails at an EARLIER
step than the merge — `stage-envelopes` — deterministically, on all 5
retry attempts (`Project.Status.boundaryPush.attempts=5`,
`lastError=artifact-stage-failed`):

```
tide-push: stage-envelopes: no *.md under /workspace/envelopes/<project-uid>
or /workspace/worktrees/<project-uid> (a planner-completed level must have
at least one)
```

**Root cause (code-verified, not just live-observed):**
`internal/controller/artifact_push.go`'s `plannerMaterialized` predicate
carries an explicit invariant in its own doc comment: "a level's planner
has completed and its planning *.md envelope is GUARANTEED present on the
shared PVC." That invariant was true for the pre-MIG-06 CLI-dispatched
planner (which authors a real `PLAN.md` via file-write tools in a real
worktree) but is now FALSE for the LangGraph-dispatched ordinary planner
Phase 63's MIG-06 migrated ordinary (non-rung) planners to:
`render_planner_system_prompt`
(`cmd/tide-langgraph-verifier/verifier/planner_prompt.py`) explicitly
instructs the model "Do NOT author the child CRDs as files with the Write
tool (write_file) ... The structured ChildCRDEmission call is your ONLY way
to terminate successfully." By design, an ordinary LangGraph planner never
writes any file, markdown or otherwise.

Direct inspection of both `envelopes/<planB-uid>/` (the real, materializing
Plan-level planner) and `envelopes/<project-uid>/` (a rogue project-level
planner dispatch — matching 63-09/63-14's already-documented
`Project.Spec.OutcomePrompt` rogue-dispatch class) confirms: `in.json`,
`out.json`, `children/*.json` present, no `*.md` in either.

This is exposed live for the FIRST time only because plan 63-14's LEG 1 +
LEG 2 fixes, plus this relap's disjoint-file fix, are what first let an
ordinary LangGraph-dispatched planner's materialization survive long enough
for a boundary push to actually attempt staging its envelope. It is
vendor-independent (a controller/tide-push/planner-prompt contract issue,
not an Anthropic-model conformance issue) and ARCHITECTURAL — it requires a
real design decision among at least three candidate fix shapes, not a
fixture edit:

1. Relax `cmd/tide-push`'s stage-envelopes `*.md` requirement for
   LangGraph-dispatched ordinary (non-rung) planner levels.
2. Have the reporter synthesize a placeholder planning `*.md` at
   materialization time for ordinary planner completions.
3. Extend the LangGraph "planner" role's tool/prompt contract to author a
   minimal planning `*.md` alongside its structured `ChildCRDEmission`.

Per this relap's explicit instruction ("do not iterate the fixture toward a
manufactured green — report what you observed"), this was root-caused and
recorded honestly, not fixed.

## Full evidence

`test/conformance/records/anthropic.md`'s LEG 3 entry has the complete
evidence chain (commit branches, file contents, Job logs, Project status
conditions).

## Follow-up recommendation

A dedicated follow-up plan (not a `/gsd-quick`/`/gsd-debug` — this touches
`internal/controller/artifact_push.go`'s documented invariant, `cmd/tide-push`'s
staging contract, and/or the LangGraph planner's prompt contract, any of
which is an architectural decision) should pick one of the three fix shapes
above, close the `plannerMaterialized`/stage-envelopes contract gap, and
re-run this same live lap to reach a genuinely all-PASS anthropic record.
Once anthropic is genuinely 3/3, plan 63-10's OpenAI conformance lap can
reuse this SAME driver/fixture unmodified.

## Spend

1 project-level rogue planner dispatch + 1 plan-level rogue planner
dispatch (Plan A) + 1 real plan-level planner dispatch (Plan B, leg 2) + 1
executor attempt (leg 3) + 1 independent verifier dispatch (leg 1), all
cheap-tier (claude-haiku-4-5) against a tiny single/zero-function fixture;
no individual dispatch exceeded the fixture's 500-cent
`budget.absoluteCapCents`. The boundary-push failure is a pure git
operation (5 retries, no LLM calls) — zero added LLM spend from the
retries. Exact aggregate cost was not surfaced on the Project CRD status at
the time of inspection (same limitation plan 63-14 recorded); well within
the cap, no billing halt fired.

## Cluster

`kind-tide-test` created fresh for this run, images built from HEAD
`20869cac` (identical digests to plan 63-14's own record — no image
rebuild needed, since only test-fixture YAML/shell files changed). Torn
down after this run (`kind delete cluster --name tide-test`); `kind get
clusters` returns none.

---

# Second relap (63-14-relap-2 gap closure) — 2026-08-12

## Outcome

**The specific architectural gap this document recorded above (`plannerMaterialized`/stage-envelopes) is CLOSED and confirmed live.** A SEPARATE,
pre-existing driver-script limitation (confirmed via git archaeology, NOT a
regression from this round) now blocks LEG 3's acceptance check alone —
recorded honestly per this round's own "no manufactured greens" instruction.
`TestEnabledVendorsHaveConformanceRecord` for anthropic remains RED on that
one leg. Full evidence: `test/conformance/records/anthropic.md`.

## Fix implemented (LOCKED shape, operator decision 2026-08-12)

The same author/write split `ChildCRDSpec.Prompt` established (plan 63-14):
the model authors the planning-artifact CONTENT; the orchestrator (never the
model) decides WHERE it lands and writes it.

- `pkg/dispatch.EnvelopeOut.PlanningArtifact` (new, `omitempty`) — the
  model-authored planning Markdown, bounded to 64 KiB. Golden fixture
  (`pkg/dispatch/testdata/envelope_out_golden.json`) co-bumped same commit
  with the Go (`terminal_reason_test.go`) and Python
  (`test_envelope.py::test_envelope_out_golden_fixture_carries_planning_artifact`)
  cross-language parity tests.
- `verifier.childcrd.ChildCRDEmission.planning_markdown` (new, level-scoped
  sibling of `children`, bounded, fail-closed on oversize) — the LangGraph
  wire-side counterpart.
- `render_planner_system_prompt(level, rung)` (new `rung` parameter) directs
  an ORDINARY planner (`rung==""`) to author `planning_markdown` at every
  level; a rung-marked write-capable sibling (`rung!=""`, already writes its
  own real `*.md` via its worktree) is exempt — the instruction is omitted
  entirely for that shape, avoiding wasted output.
- `__main__._handle_planner_result` fails closed
  (`terminalReason=invalid_output`) when an ordinary planner's emission
  carries children but no `planning_markdown` — mirroring the existing
  empty-children fail-closed check, so the LangGraph path can never
  materialize a level without ALSO having produced its planning artifact.
- `internal/reporter.WritePlanningArtifact` (new) writes the content to
  `workspace/planning/<uid>/<filename>.md` — a FRESH workspace-root-level
  directory the reporter creates and owns outright, mirroring
  `WithChildPromptDir`'s `prompts/<uid>/` precedent (plan 63-14): both
  `envelopes/<uid>/` and `worktrees/<uid>/` are created by the uid=1000
  subagent pod with mode 0755 (no group-write), so the uid=65532 reporter
  Job cannot add a new file to either — a fresh top-level directory under
  the world-writable workspace root sidesteps the conflict entirely.
  Filename chosen per `ParentKind` (`Project`->`MILESTONES.md`,
  `Milestone`->`MILESTONE.md`, `Phase`->`PHASE-BRIEF.md`,
  `Plan`->`PLAN.md`), mirroring each CLI `*_planner.tmpl`'s own "Author
  ___.md" convention.
- `cmd/tide-push/main.go`'s `stageEnvelopeArtifacts` gained
  `workspace/planning/<uid>/` as a THIRD `*.md` fallback candidate (after
  `envelopes/<uid>/` and `worktrees/<uid>/`) — `children/*.json` continues
  to resolve from the ORIGINAL envelope dir in this new fallback branch
  (only the `*.md` moves; an ordinary planner's `write_children_dir` call
  always targets `envelopes/<uid>/children/`). The `plannerMaterialized`
  invariant itself is UNCHANGED — never relaxed, never deleted.

RED-first regression (mandatory per this round's TDD instruction):
`TestStageEnvelopesFallsBackToPlanningArtifactDirForOrdinaryPlanner`
(`cmd/tide-push/main_test.go`) reproduced "envelope dir has children/out.json
but no `*.md`, no worktree dir at all" — the exact ordinary-planner shape —
and confirmed FAIL before any fix code landed, then GREEN after.

## Live re-lap evidence

Re-ran `make conformance-provider PROVIDER=anthropic MODEL=claude-haiku-4-5`
on a fresh `kind-tide-test` cluster, images built from HEAD `c1e12e6d`.

**The project-level boundary push succeeded with ZERO retries — the FIRST
time in this fixture's history** (`Project.Status.boundaryPush` empty;
condition `BoundaryPushed=True`, message: `Run branch
"tide/run-conformance-fixture-project-1786552303" pushed to remote`).

Direct inspection of the pushed run branch (cloned from the in-cluster
git-http-server remote) confirmed:

- `.tide/planning/plan/conformance-fixture-planner-plan/PLAN.md` — the
  ordinary plan-level planner's real, coherent, LLM-authored Markdown
  ("Plan Decomposition: Create salute.go", with an Objective/Strategy/
  Deliverables structure).
- `.tide/planning/project/conformance-fixture-project/MILESTONES.md` — a
  rogue project-level planner dispatch's own planning Markdown (the SAME
  `Project.Spec.OutcomePrompt` rogue-dispatch class 63-09/63-14 already
  documented), equally real and coherent.
- `conform.go` and `salute.go` both present with the exact instructed
  content; `main.go` untouched by either — the 63-14-relap disjoint-file fix
  still holds.
- `git log` on the run branch shows both individual task commits merged in
  cleanly via `IntegrateTaskBranches` (`tide: integrate tide/wt-cbf28ed8-...`,
  `tide: integrate tide/wt-cb91a79f-...`) plus TWO `tide: stage planning
  artifacts (project)` commits — this fix's own artifact-stage commits
  landing for real.

LEG 1 (verifier) PASS, LEG 2 (planner) PASS. LEG 3 (executor-smoke) FAIL —
but root-caused as a driver-script limitation, not a regression: git
archaeology (`git log --oneline -- test/conformance/records/anthropic.md`)
confirms the same `git ls-remote <remote> tide/wt-<task-uid>` check has
never once passed on this fixture, across all three prior live runs
(`2d9cf383` plan 63-09: "this branch was NEVER pushed to the
git-http-server remote... recorded FAIL, not weakened"; `2b4b8080` 63-14-relap: confirmed the same commit content via
direct PVC inspection, "bypassing the driver's remote-only check"). Root
cause: `tide/wt-<uid>` is a branch local to the shared bare repo by design
(created by `git worktree add -b`, merged in-place by
`pkg/git.IntegrateTaskBranches` — `cmd/tide-push/main.go:944-945` — entirely
within the local `bareRepoPath`); only the merged RUN branch is ever pushed
to origin. The per-task branch is never intended to reach the remote.

## Follow-up recommendation

A dedicated follow-up plan (fix-shape decision, not a `/gsd-quick`/
`/gsd-debug` — this redefines what LEG 3 asserts "conformant" means) should
change LEG 3's evidence-gathering in `hack/scripts/conformance-provider.sh`
to verify the pushed RUN branch's tree contains the Task's declared output
files with the right content (the same check this round performed by hand),
rather than checking for a remote ref (`tide/wt-<uid>`) the product never
creates by design. Once fixed, re-run the SAME live lap to reach a
genuinely all-PASS anthropic record; plan 63-10's OpenAI lap can then reuse
this SAME driver/fixture unmodified.

## Spend

3 planner-role dispatches (project, phase, plan — project/phase are the
already-documented rogue-dispatch class) + 1 real plan-level planner
dispatch (leg 2) + 2 executor attempts (leg 3, both Tasks) + 1 independent
verifier dispatch (leg 1), all cheap-tier `claude-haiku-4-5`
(`estimated-cost:100` cents per Job label), well within the fixture's
500-cent `absoluteCapCents`. No billing halt fired.

## Cluster (second relap)

`kind-tide-test` created fresh for this run (cert-manager v1.20.2 +
CRDs + chart installed from `:test` images built at HEAD `c1e12e6d`). Torn
down after this run (`kind delete cluster --name tide-test`); `kind get
clusters` returns none.

---

# Third relap (63-14-relap-3 — LEG 3 driver fix + final lap) — 2026-08-12

## Outcome

**ALL-PASS, confirmed live.** `go test ./pkg/dispatch/ -run
TestEnabledVendorsHaveConformanceRecord -count=1` is GREEN for anthropic —
the first time this fixture has ever reached a genuine 3/3 record.

## Root cause + fix (LEG 3's own assertion was wrong, not the product)

The second relap's own root cause (above) held: `hack/scripts/
conformance-provider.sh`'s LEG 3 asserted `git ls-remote <remote>
tide/wt-<task-uid>` — a contract TIDE's two-tier git model never provides.
Tasks commit LOCALLY to their own `tide/wt-<uid>` branch inside the shared
bare repo on the PVC (`git worktree add -b`); `pkg/git.IntegrateTaskBranches`
merges each Succeeded task's branch IN PLACE, entirely within that local
bare repo, and ONLY the resulting, integrated RUN branch is ever pushed to
the remote (`internal/controller/artifact_push.go`'s `triggerBoundaryPush`,
gated on a real `git merge-base --is-ancestor` check). Git archaeology
across all three prior live runs (`2d9cf383`, `2b4b8080`, and this round's
own immediate predecessor) confirmed the underlying task work was correct
every single time — only the driver's own assertion was checking the wrong
branch.

**Fix implemented:** rewrote LEG 3 to wait for
`Project.Status.Conditions[type=BoundaryPushed].status=True`, read
`Project.Status.Git.BranchName`, then assert the product's ACTUAL contract
against the pushed run branch: both same-wave Tasks' declared output files
(`conform.go`/`salute.go`) present with the exact instructed content, plus
>=2 real `tide: task <uid> authored` commits as ancestors of the pushed
tip. A comment block was added to the script recording why the old
worktree-branch-on-remote assertion was wrong (two-tier git model), and the
fixture README's manual-reproduction steps were mirrored to match (same
parity discipline the second relap already established for that file).

## A second, narrower bug surfaced live during THIS round's own first attempt

The first live attempt under the new run-branch assertion still recorded
LEG 3 FAIL (`conform=0 salute=0 task-commits=0`) — but this was NOT the
same defect class. Direct `kubectl exec` against the same clone (run
manually, cluster still up) and a standalone re-run of the identical
`kubectl run` invocation both produced the correct output (`conform=1
salute=1 task-commits=2`) within seconds, proving the underlying assertion
logic and the product's actual state were both correct. Root cause:
`kubectl run --rm -i`'s interactive streaming attach dropped the
container's real stdout and returned only kubectl's own "commands are
being logged" banner text instead — a reliability defect in the
evidence-capture mechanism itself, not the assertion or the product.

**Fix:** switched to the same reliable pattern LEG 1/LEG 2 already use —
create the pod without `-i`/`--rm`, poll `.status.phase` to a terminal
state, fetch output via `kubectl logs`, then delete explicitly. Re-verified
live against the still-up cluster's existing run branch before re-running
the full lap (confirmed `conform=1 salute=1 task-commits=2`, "LEG3 WOULD
PASS") — no wasted LLM spend, since this bug was purely in post-hoc
evidence gathering after the real dispatches had already completed.

## Live re-lap evidence (the genuinely all-PASS run)

Deleted and re-applied only the `tide-conformance-fixture` namespace (not
the whole cluster) between the two attempts, then re-ran
`make conformance-provider PROVIDER=anthropic MODEL=claude-haiku-4-5
RECORD_OUT=test/conformance/records/anthropic.md` on the same fresh
`kind-tide-test` cluster:

- LEG 1 (verifier-golden-verdict): PASS — task `2924aec6-...` findings.json
  carries a parsed `GateDecision` (`"verdict": "APPROVED"`).
- LEG 2 (planner-child-crd-roundtrip): PASS — 1 child Task
  (`create-salute-file`) materialized under `conformance-fixture-planner-plan`.
- LEG 3 (executor-smoke): PASS — run branch
  `tide/run-conformance-fixture-project-1786554049` pushed tip carries
  `conform.go` (`func Conform`) + `salute.go` (`func Salute`), with 2
  task-authored commits as ancestors.

`make conformance-provider` exited 0. `go test ./pkg/dispatch/ -run
TestEnabledVendorsHaveConformanceRecord -count=1` confirmed GREEN for
anthropic.

## Follow-up recommendation

None outstanding for this fixture — plan 63-10's OpenAI conformance lap
can now reuse this SAME driver/fixture unmodified, targeting a genuinely
all-PASS OpenAI record the same way.

## Spend (third relap)

Same 3 dispatches as the second relap's per-attempt cost (1 real
plan-level planner dispatch + 1 executor attempt + 1 independent verifier
dispatch, all cheap-tier `claude-haiku-4-5`, `estimated-cost:100` cents per
Job label), well within the fixture's 500-cent `absoluteCapCents`. The
LEG-3-evidence-capture-bug attempt spent identically to the corrected
attempt — the bug was purely in the driver's post-hoc evidence gathering,
not the dispatched work itself, so no LLM spend was wasted on the retry
(the retry's cost was namespace-recreate + 2 image-cached, cache-warm
`make test-int-kind-prep` builds only). No billing halt fired on either
attempt.

## Cluster (third relap)

`kind-tide-test` created fresh for this run (cert-manager v1.20.2 + CRDs +
chart installed from `:test` images built at HEAD `f36063fe`/`96af0c04` —
image digests unchanged from the second relap's build since no Go/Python
source was touched this round, only `hack/scripts/conformance-provider.sh`
+ docs). Torn down after this run (`kind delete cluster --name tide-test`);
`kind get clusters` returns none.
