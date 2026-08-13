# D-1 live billable proof — usage population end to end

Plan 64-07, Task 1. Two live laps on `make conformance-provider PROVIDER=anthropic
MODEL=claude-haiku-4-5`, cheap tier, real Anthropic API via credproxy, through the
real controller -> Job -> credproxy-sidecar -> `tide-langgraph-verifier` image path.

**Verdict: D-1 core assertion PROVEN on both laps** — real, non-zero settled cost
lands on `Task.Status.LoopStatus.CostCents` and `Project.Status.Budget.CostSpentCents`,
sourced from a real `usage` block on the wire (`out.json`) with non-zero
`inputTokens`/`outputTokens`/`estimatedCostCents`. Attempt 1 also surfaced a
pre-existing, out-of-phase-scope conformance-suite regression (LEG 3, root-caused
below); attempt 2 on a fresh cluster with the identical image digests cleared all
three legs, confirming the D-1 cost/usage wiring itself is solid and the LEG 3
finding is a timing-dependent race unrelated to this phase's diff.

## Provenance

- HEAD commit: `be30eec492a0e2799f978bacb97d4c0ad6e3c992` (phase 64, wave 2 tracking
  update — the tip that plans 64-01 through 64-06 landed on before this plan ran)
- `tide-langgraph-verifier` image: rebuilt from this exact HEAD by `make
  test-int-kind-prep`, local image ID `sha256:b1c36b14fc7b2868cc4634fd5b7381cf5bc7f962127e49a24ed6f8c3efd48b85`
  — identical digest loaded into BOTH clusters below (no rebuild between attempts,
  confirmed via `docker inspect` before and after the retry).
- Other images, same digest both attempts:
  - `controller:test` — `sha256:3f2fd5cb63684c01e94c384b232fb2fe3a49be79f1ffe2825a563061537ad55e`
  - `tide-reporter:test` — `sha256:8c776bcb3a65ca02edf3c968aee29675212026e8acaf7c4c53f9588ad4db1b90`
  - `tide-push:test` — `sha256:3b3037f223bf7629b0e26a8ab60e6cfe587f4c8d544da0c3c50bde5554a30c58`
  - `tide-credproxy:test` — `sha256:febd2f907cadaaf2bb217ef5dfc91ef64d73e80744404db62de11c3eca4a6cea`
- Vendor/model: `anthropic` / `claude-haiku-4-5` (cheap tier, both legs and both
  attempts)
- Cluster: `kind-tide-test`, recreated fresh between the two attempts per the
  constrained-VM recipe (delete -> recreate -> reload cached images -> reinstall
  chart), one heavy cluster at a time. **Both clusters torn down** after evidence
  capture (`kind delete cluster --name tide-test`, confirmed by exit).
- Chart install: `helm upgrade --install tide charts/tide -n tide-system
  --create-namespace` with every code-bearing image repointed at its kind-loaded
  `:test` tag (`controllerManager.manager.image`, `images.{stubSubagent,credProxy,
  tideReporter,tideImport,tideLanggraph,tideLanggraphVerifier,tidePush}`),
  `subagent.defaults.image=ghcr.io/jsquirrelz/tide-langgraph-verifier:test`,
  `workspaces.pvc.accessModes={ReadWriteOnce}`, `dashboard.enabled=false`.
  cert-manager v1.20.2 installed first (`kubectl apply -f
  https://github.com/cert-manager/cert-manager/releases/download/v1.20.2/cert-manager.yaml`)
  — the chart's webhook `Certificate`/`Issuer` resources require it; this step is
  not documented in the fixture's own README.md prerequisites and was added here
  as a Rule 3 blocking-issue fix (the chart install fails closed without it, no
  test asserted a workaround).

## Attempt 1 (14:45–14:47 UTC)

Project UID `33b8e373-41e0-4172-922d-195dcabea062`. Full lap log at
`/private/tmp/claude-501/.../scratchpad/64-07-conformance-run.log` (session
scratchpad, not committed).

### Leg results

```
LEG 1 verifier-golden-verdict: PASS (task b4ae2d79-2390-4e56-aee7-d853d70fc5cf findings.json carries a parsed GateDecision ("verdict": "APPROVED"))
LEG 2 planner-child-crd-roundtrip: PASS (1 child Task(s) materialized under conformance-fixture-planner-plan)
LEG 3 executor-smoke: FAIL (run branch tide/run-conformance-fixture-project-1786632326 evidence incomplete (conform=0 salute=1 task-commits=1): CONFORM_FUNC:0 SALUTE_FUNC:1 TASK_COMMITS:1)
```

`make conformance-provider` exited non-zero on this attempt (LEG 3 fail).

### D-1 cost/usage evidence (attempt 1)

`kubectl get task conformance-fixture-task -n tide-conformance-fixture -o yaml`
(UID `b4ae2d79-2390-4e56-aee7-d853d70fc5cf`):

```yaml
status:
  loopStatus:
    costCents: 4
    effectiveMaxIterations: 3
    exitReason: approved
    iteration: 1
    lastEvaluation:
      decision: APPROVED
  phase: Succeeded
```

`kubectl get project conformance-fixture-project -n tide-conformance-fixture -o yaml`:

```yaml
status:
  budget:
    costSpentCents: 22
    plannerRolledUpUID: tide-project-33b8e373-41e0-4172-922d-195dcabea062-1
    tokensSpent: 165272
    windowStart: "2026-08-13T14:45:41Z"
```

`create-salute-function` Task (planner-materialized child): `loopStatus.costCents: 2`.

`PricingFallbackActive` condition on the Project: **absent** (conditions list was
`Ready` / `AuthoringPlanner` / `CloneFailed=False` / `BoundaryPushed=True` only).

### LEG 3 root cause (investigated per the plan's interpretation rules)

The verifier's own gate command (`go build ./... && grep -q 'func Conform'
conform.go`) ran inside the task's local worktree and returned APPROVED — so
`conform.go` genuinely existed on the executor's own local `tide/wt-<uid>` branch.
The failure is downstream, in getting that branch merged into the pushed run
branch. Direct evidence:

- Cloning the pushed run branch (`tide/run-conformance-fixture-project-1786632326`)
  showed only `fd2949c tide: task 21f1431a... authored` +
  `71e228c tide: integrate tide/wt-21f1431a...` (the OTHER task, create-salute-function)
  — zero commits for `b4ae2d79...` (conformance-fixture-task), zero `conform.go`.
- `kubectl logs deployment/tide-controller-manager` for this window contains
  **zero** occurrences of `"triggered boundary push"` (the log line
  `internal/controller/boundary_push.go:200` emits when `IntegrateTaskBranches`
  actually gets attached to a push Job) — only two `"triggered artifact push"`
  lines (`internal/controller/artifact_push.go:528`, `envelopes=1` then
  `envelopes=3`), a **separate** mechanism (`StageEnvelopes`, planning-artifact
  `.md` docs) that shares the same deterministic Job name
  `tide-push-<project.UID>` with the real boundary push.
  `triggerArtifactPush`'s single-flight guard (`Get` the existing Job by that
  name, skip if found) appears to have starved `triggerBoundaryPush` out of ever
  creating its own Job during this run's window — the `BoundaryPushed=True`
  condition was satisfied by an artifact-stage-only push, not a task-integrating
  one.
- **Confirmed unrelated to this plan's diff**: `git log --oneline
  96af0c04..be30eec492a0e2799f978bacb97d4c0ad6e3c992 -- internal/controller/
  boundary_push.go internal/controller/artifact_push.go
  internal/controller/task_controller.go internal/controller/project_controller.go`
  shows 3 commits (`0bf81150`, `93585ad8`, `8c7c8c04`), all `fix(63)`/`test(63-10)`
  — Phase 63 closeout work that landed **before** phase 64 started. None of
  plans 64-01 through 64-06 (D-1/F1/F2/F3) touch any file in
  `internal/controller/` at all — `git log` across the phase's own commit range
  against those four files returns empty. `96af0c04` is the commit the prior
  `test/conformance/records/anthropic.md` record was captured at (2026-08-12,
  ALL-PASS); this starvation condition, if it is real and not purely a race,
  predates phase 64's start by one day and is out of this plan's scope to fix
  (Rule 4 — architectural: the single-flight Job-name collision needs a design
  decision, e.g. distinct Job names per push class, not a same-file patch).
  Logged to `deferred-items.md` for this phase; not fixed here.

Per the plan's own retry allowance ("If the lap fails ... retry once from a clean
cluster and record both attempts"), this was treated as warranting one retry —
both to get a second data point on whether LEG 3 is a rare timing race or a
deterministic regression, and to reconfirm D-1's own cost evidence a second time.

## Attempt 2 — clean retry (14:54–14:56 UTC)

Fresh `kind-tide-test` cluster (`kind delete cluster` + recreate), cert-manager
reinstalled, chart reinstalled, identical `:test` image digests (confirmed via
`docker inspect` before recreating — no image rebuild occurred between attempts).
Project UID `182fabce-71f7-4afc-8f18-ef7ffb236497`.

### Leg results

```
LEG 1 verifier-golden-verdict: PASS (task f37382c4-3da9-4e02-bec8-13af852d14f6 findings.json carries a parsed GateDecision ("verdict": "APPROVED"))
LEG 2 planner-child-crd-roundtrip: PASS (1 child Task(s) materialized under conformance-fixture-planner-plan)
LEG 3 executor-smoke: PASS (run branch tide/run-conformance-fixture-project-1786632897 pushed tip carries conform.go (func Conform) + salute.go (func Salute), with 2 task-authored commits as ancestors)
```

`make conformance-provider` exited 0. **All three legs PASS, matching the prior
record's 3/3.** This confirms attempt 1's LEG 3 failure was a timing-dependent
race in the pre-existing boundary/artifact-push single-flight mechanism, not a
deterministic regression, and not caused by this phase's diff.

### D-1 cost/usage evidence (attempt 2)

`kubectl get task conformance-fixture-task -n tide-conformance-fixture -o yaml`
(UID `f37382c4-3da9-4e02-bec8-13af852d14f6`):

```yaml
status:
  attempt: 1
  conditions:
    - reason: Dispatched
      status: "True"
      type: Running
    - reason: VerifierDispatched
      status: "True"
      type: Reconciling
    - reason: VerifierApproved
      message: Independent verifier approved the locked verification contract
      status: "True"
      type: Succeeded
  lockedSHA: 84e708e47bbb197d35ca8826777b2393bd689703
  loopStatus:
    costCents: 6
    effectiveMaxIterations: 3
    exitReason: approved
    iteration: 1
    lastEvaluation:
      decision: APPROVED
  phase: Succeeded
```

`kubectl get task create-salute-function -n tide-conformance-fixture -o yaml`
(UID `504e6a64-5a74-402a-acb8-e31f6b84200e`, planner-materialized child, plain
executor dispatch with no verifier):

```yaml
status:
  conditions:
    - reason: JobComplete
      message: Task completed successfully
      status: "True"
      type: Succeeded
  loopStatus:
    costCents: 3
  phase: Succeeded
```

`kubectl get project conformance-fixture-project -n tide-conformance-fixture -o yaml`:

```yaml
status:
  budget:
    costSpentCents: 18
    plannerRolledUpUID: tide-project-182fabce-71f7-4afc-8f18-ef7ffb236497-1
    tokensSpent: 130668
    windowStart: "2026-08-13T14:55:12Z"
  conditions:
    - reason: Ready
      status: "True"
      type: Ready
    - reason: PlannerDispatched
      status: "True"
      type: AuthoringPlanner
    - reason: CloneSucceeded
      status: "False"
      type: CloneFailed
    - reason: Pushed
      message: 'Run branch "tide/run-conformance-fixture-project-1786632897" pushed
        to remote (job tide-push-182fabce-71f7-4afc-8f18-ef7ffb236497)'
      status: "True"
      type: BoundaryPushed
  git:
    branchName: tide/run-conformance-fixture-project-1786632897
    lastPushedSHA: 5364f0962122ddc87d21f1db58b4f0a869b50b20
```

`kubectl get project conformance-fixture-project -n tide-conformance-fixture -o
jsonpath='{.status.conditions[?(@.type=="PricingFallbackActive")]}'` → **empty**
(absent) — confirmed explicitly this attempt, matching attempt 1.

### Raw usage blocks off the wire (read via the reader pod, `kubectl exec` +
`cat`, never the flaky `kubectl run --rm -i` streaming attach)

**`create-salute-function`'s own `out.json`** — a plain executor dispatch, no
verifier overwrite, so this is unambiguously the executor's own real usage
(matches its `Task.Status.LoopStatus.CostCents: 3` exactly):

```json
{
  "apiVersion": "dispatch.tideproject.k8s/v1alpha1",
  "kind": "TaskEnvelopeOut",
  "exitCode": 0,
  "terminalReason": "completed",
  "runEvidence": {
    "changedFiles": [{"path": "salute.go", "status": "A"}],
    "changedFileTotal": 1,
    "commands": ["go build | exit=0 | 5.095s"]
  },
  "git": {"headSHA": "9b5776fff185cfbaa0c4f4e7f8f587d4c63563ae"},
  "artifacts": ["salute.go"],
  "usage": {
    "inputTokens": 19057,
    "outputTokens": 711,
    "estimatedCostCents": 3,
    "iterations": 5,
    "cacheReadTokens": 0,
    "cacheCreationTokens": 0
  }
}
```

**`conformance-fixture-task`'s verifier `out.json`** (envelope dir keyed by the
Task's own UID; the independent verifier dispatch writes here after the
executor):

```json
{
  "verdict": {"verdict": "APPROVED", "findings": []},
  "usage": {
    "inputTokens": 37260,
    "outputTokens": 486,
    "estimatedCostCents": 4,
    "iterations": 7,
    "cacheReadTokens": 0,
    "cacheCreationTokens": 0
  }
}
```

**Project-level planner `out.json`** (the hierarchy-decomposition dispatch,
`childCount: 1`):

```json
{
  "terminalReason": "completed",
  "childCount": 1,
  "usage": {
    "inputTokens": 17139,
    "outputTokens": 1879,
    "estimatedCostCents": 3,
    "iterations": 4,
    "cacheReadTokens": 0,
    "cacheCreationTokens": 0
  }
}
```

All three usage blocks carry the required keys (`cacheReadTokens`/
`cacheCreationTokens` present at `0`, not omitted) with non-zero
`inputTokens`/`outputTokens`/`estimatedCostCents`, satisfying the plan's PASS
interpretation rule.

### Which usage-capture path fired live (carried-forward from 64-05)

64-05's SUMMARY flagged that `get_usage_metadata_callback()` captured nothing
under LangChain's fake test models — only the message-sum fallback fired under
test, with the expectation that a real `init_chat_model`-constructed model
would route through the real callback path in production. This live run cannot
directly confirm WHICH of the two paths (callback vs. fallback) populated the
sink — the `subagent` container's stdout logs were empty (no verbose
instrumentation configured at the default log level; `envelope-writer` and
`tide-credproxy` init-container logs were captured but carry no agent-loop
detail). What IS confirmed, independent of which path fired: the aggregation
produced correct, non-zero, per-dispatch usage that the manager correctly
priced, rolled up, and rendered on both `Task.Status.LoopStatus.CostCents` and
`Project.Status.Budget.CostSpentCents` — the end-to-end wire-to-CRD path works
regardless of the internal capture mechanism.

## Contrast against the prior record

`test/conformance/records/anthropic.md` (2026-08-12, commit `96af0c04`) reported
spend purely in RESERVATION terms — "1 real plan-level planner dispatch (leg 2)
+ 1 executor attempt (leg 3) + 1 independent verifier dispatch (leg 1), all
cheap-tier claude-haiku-4-5 (`estimated-cost:100` cents per Job label)" — because
no settled cents existed to report at that point (D-1 was not yet built).

This run reports **real settled cents**: attempt 1 `costSpentCents: 22`, attempt
2 `costSpentCents: 18` (small run-to-run variance is expected — token counts on
a live LLM dispatch are not deterministic). Both are non-zero, both are backed
by non-zero `estimatedCostCents`/`inputTokens` in the wire usage blocks, and
both are well within the fixture's 500-cent `absoluteCapCents`. **Total observed
spend across both attempts: 40 cents ($0.40).**

## Interpretation (per the plan's fixed-in-advance rules)

- PASS requires `costSpentCents > 0` on the Project AND non-zero
  `estimatedCostCents` in at least one leg's usage block AND non-zero
  `inputTokens`. **Met on both attempts** (22¢/18¢ project rollup; 4¢/3¢/3¢
  individual dispatch usage blocks quoted above).
- A zero `costSpentCents` with non-zero wire usage would mean the fix landed in
  the image but the manager rollup is broken. **Did not occur** — rollup values
  match dispatch-level sums both attempts (Task-level `costCents` values sum
  consistently into the Project total once the extra plan-level planner
  dispatches are accounted for).
- A `PricingFallbackActive` condition on a model in the compiled table would
  mean the in-pod lookup missed. **Did not occur** — absent on both attempts,
  confirmed explicitly by `jsonpath` query on attempt 2.
- A leg regressing PASS->FAIL versus the prior record is a regression to
  investigate, not paper over. **Investigated in full** (see "LEG 3 root cause"
  above) — root-caused to a pre-existing single-flight Job-name collision in
  `internal/controller/{artifact_push,boundary_push}.go` between two DISTINCT
  push-triggering mechanisms that predates phase 64's start (confirmed via git
  history against the prior record's commit) and is not touched by any of this
  phase's 6 prior plans. Not fixed here (Rule 4, architectural, out of this
  plan's scope) — logged to `deferred-items.md`. The clean retry (attempt 2)
  cleared all three legs on identical images, supporting "timing-dependent
  race in a pre-existing mechanism," not a phase-64-introduced regression.
- No test assertion, cap, or fixture was weakened to obtain a pass on either
  attempt.

## Cluster teardown

Both clusters (attempt 1's and attempt 2's, both named `kind-tide-test`, never
run concurrently) were deleted via `kind delete cluster --name tide-test`
immediately after their respective evidence was captured. `kind get clusters`
after attempt 2's teardown confirms no cluster remains.

## Operator sign-off

**Decision: approved.**

The operator reviewed this evidence file and confirmed:
- Non-zero settled cost at both the Task and Project level on both attempts,
  with plausible spend for three cheap-tier `claude-haiku-4-5` dispatches.
- The quoted usage blocks (executor, verifier, project-level planner) carry
  non-zero `inputTokens`/`outputTokens`/`estimatedCostCents`, with
  `cacheReadTokens`/`cacheCreationTokens` present.
- No unexpected `PricingFallbackActive` condition on either attempt.
- Both kind clusters were torn down.

**Disposition on the LEG 3 / boundary-push starvation finding:** the operator
did NOT accept "deferred item only" as sufficient disposition for this finding.
Rather than leaving it solely as a `deferred-items.md` entry for some future,
unscheduled pickup, the operator directed that a **dedicated fix phase (64.1)
be inserted** immediately after this phase closes, specifically to resolve the
`triggerArtifactPush`/`triggerBoundaryPush` single-flight Job-name collision in
`internal/controller/{artifact_push,boundary_push}.go`. The `deferred-items.md`
entry for this finding stays as written (it is the root-cause record the new
phase will start from); this line is the authoritative disposition record: the
finding is **routed to inserted Phase 64.1**, not merely deferred-and-parked.
The orchestrator creates Phase 64.1 after this plan's phase closes.
