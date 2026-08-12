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
