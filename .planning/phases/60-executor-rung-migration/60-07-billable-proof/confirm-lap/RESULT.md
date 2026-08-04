# Plan 60-12 Task 2 — Confirmation lap RESULT

**Date:** 2026-08-04
**Cluster:** fresh `tide-test` (kind — no cluster was up at session start, confirmed
"No kind clusters found"). Created via `make test-int-kind-prep` from worktree HEAD
`d234b6c6` (Task 1's structural gate-dominance fix merged). **Torn down after evidence
capture** (see "Teardown" below).
**Spend:** **$0.45 tracked** (`Project.Status.Budget.CostSpentCents`, 38,347 tokens),
well under the $5.00 `absoluteCapCents` cap and the $2.00 `evalCapCents` cap. Real
`ANTHROPIC_API_KEY` from `~/.tide/anthropic.key` (never committed/echoed — only its
byte length, 108, confirmed identical before and after the secret swap).

## Outcome: **APPROVED, 0 findings — gate axis genuinely PASS, structural dominance
proven live in-image.** Both human items from 60-VERIFICATION.md are closed by this
lap: (1) SC3 clearance-integrity — the diff-correctness MECHANICAL (gate) axis reads a
REAL "PASS" this time, captured pod-side and printed to a non-empty evaluator pod log
(relap-5's own log was 0 bytes); (2) the structural-dominance gap — the hardened
`_apply_executor_floor_gate_dominance` code (plan 60-12 Task 1) is confirmed compiled
into the image that ran this lap, not merely unit-tested. Experiment parked
`AwaitingApproval`. **No `tide approve --system` was run. No promotion applied.**

## Plan-checker correction applied

Per this plan's `<parallel_execution>` PLAN-CHECKER CORRECTION: Task 2's action prose
("Reuse check_promotion.py unchanged") does not apply to this evidence-only lap —
`check_promotion.py` asserts an operator promotion decision record, and this lap
deliberately parks and stops with **no** promotion. `check_promotion.py` was NOT run.

## Pre-spend gate (confirmed BEFORE any billable dispatch)

All code-bearing images rebuilt from this worktree's HEAD (`d234b6c6`, plan 60-12 Task 1
merged) via `make test-int-kind-prep`, against a freshly created `tide-test` cluster (no
prior cluster existed this session). All 10 images built and kind-loaded cleanly; the
real CLI subagent image (`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`, not part of
that Makefile target) was `kind load docker-image`'d separately from the local Docker
Desktop cache (no credential-helper hang this session).

- **`ghcr.io/jsquirrelz/tide-langgraph-verifier:test` — FULL read-only probe suite
  re-run against the freshly built image, ALL FIVE PROBES PASSED:**
  ```
  PASS (a): commit rejected at the mount layer (read-only file system), exit 128.
  PASS (b): push rejected at the credential layer (no ambient git credentials in the image), exit 128.
  PASS (c): both the mount write and the rootfs write were rejected as read-only.
  PASS (d): go build/test gate command succeeded inside the read-only evaluator pod contract.
  PASS (e): go build/test gate command succeeded inside the write-capable executor-sibling pod contract.
  === D-09b adversarial probes: ALL PASSED ===
  ```
  See `pre-spend-gate-readonly-probes.txt`.
- **Dominance-in-image check (T-60-12 acceptance gate — a lap on a stale image proves
  nothing):** extracted `/app/verifier/executor_evidence.py` and `/app/verifier/__main__.py`
  from the freshly built `tide-langgraph-verifier:test` (`docker run --rm --entrypoint cat`)
  and grepped for the plan 60-12 Task 1 symbols. Both present:
  `class ExecutorFloorGateEvidence` + 4 `candidate_gate_result` occurrences in
  `executor_evidence.py`; `_apply_executor_floor_gate_dominance` (definition + 3 call-site
  references) and `executor_floor_gate_evidence` in `__main__.py`. See
  `dominance-in-image-grep.txt`.
- **`ghcr.io/jsquirrelz/tide-demo-init:1.0.0`** — extracted the embedded binary
  (`docker cp` + `strings`, filtered to the exact 6 SOT filenames) and confirmed all 6
  are embedded: `fixture/.gitignore`, `fixture/go.mod.txt`, `fixture/go.sum.txt`,
  `fixture/main.go`, `fixture/main_test.go`, `fixture/README.md`. See
  `embedded-fixture-filenames.txt`.
- **`controller:test`** — `docker cp`'d `/manager` out; `strings | grep -c
  'ensureRungWinnerCarried|carryViaBranch'` → **14**, matching every prior lap's own
  count (winner-carry mechanism compiled in). See `pre-spend-gate-controller.txt`.
- **Seeded base repo verified live** (not just the image): cloned
  `http://git-http-server.tide-sample-medium.svc.cluster.local/demo-remote.git` from a
  throwaway pod and confirmed the base commit's tree includes all 6 files —
  `.gitignore`, `README.md`, `go.mod`, `go.sum`, `main.go`, `main_test.go`. See
  `seeded-base-tree.txt`.
- **Real-key preflight** (HTTP 200 credit-balance check, simplest quoting shape per
  relap-5's own deferred-item correction): direct host `curl` to
  `https://api.anthropic.com/v1/messages` with the real key returned `HTTP_200` with a
  real completion (`usage.input_tokens: 8, output_tokens: 1`). Key byte length: 108
  (matches every prior lap's confirmed value). See `preflight-check.txt`.

## Cluster setup

`make install` (CRDs) + cert-manager `v1.20.2` (`kubectl rollout status` all three
Deployments met) + `helm upgrade --install tide charts/tide` with the same `--set` list
as `test/integration/kind/suite_test.go`'s `helmControllerArgs()` (every code-bearing
image repointed at its kind-loaded `:test` tag, `subagent.defaults.image`=stub for
rogue-hierarchy-dispatch containment, no stub override on `images.tideLanggraphVerifier`
— this lap needs the REAL image for both the LangGraph sibling and the floor
evaluator), `dashboard.enabled=false`, `--wait --timeout 5m` (manager Ready).
`examples/projects/medium`'s namespace/PVC/init-Job/git-http-server (steps 1-2-3-5-6, in
order — step 4/7-9 skipped, reuses only the git remote infra, same as relap-5). Fixture
apply per `shadow-pair-task-rung/README.md` steps 1-7, with the real key swapped into
`tide-provider-secret` **BEFORE** applying the tidepool Task (relap-5's sequencing
lesson, applied correctly this time — no rogue-401-before-swap incident).

## Rogue-Job mitigation — scripted watcher active from apply onward, zero attributable spend

A scripted background watcher (`/tmp/confirm-lap-rogue-watch.sh`, polling every 3s,
deleting any `role=planner` Job in the fixture namespace and any
`role=executor,level=task` Job whose owning Task is not one of this fixture's own two
real siblings) ran from immediately after `project.yaml`'s apply through the fixture's
own step-5 rogue-Job cleanup point. It caught and deleted both the rogue plan-level
planner Job (`tide-plan-a758d310-...-1`) and the rogue project-level planner Job
(`tide-project-f84b5349-...-1`) — both stub-image, $0 (chart `subagent.defaults.image`
pins the stub for exactly this containment). The watcher never matched either real
sibling Job (`tide-task-7f4d4413-...`/`tide-task-4a871e4a-...`). See
`rogue-job-watch-summary.log`.

## Task siblings — BOTH Succeeded, reduce CONVERGED

**s0 (CLI, reference):** `ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`, task-uid
`7f4d4413-0480-4369-aa61-740304f2011e`. Task `Succeeded`. Committed `3e41a21` ("tide:
task 7f4d4413-... authored") on `tide/wt-7f4d4413-0480-4369-aa61-740304f2011e` — the
`Farewell` function + `TestFarewell` table, touching only the two declared files.

**s1 (LangGraph, candidate):** `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`,
task-uid `4a871e4a-315a-452a-8d6a-71c0d0994f37`. Task `Succeeded`. Committed `1afc297`
("tide: task 4a871e4a-... authored") on
`tide/wt-4a871e4a-315a-452a-8d6a-71c0d0994f37` — the SAME functionally equivalent
`Farewell`/`TestFarewell` implementation, byte-identical to s0's diff.

Both branches confirmed via direct inspection of the Project's own workspace bare
mirror (`/workspace/repo.git`, via a throwaway pod with `git config --global --add
safe.directory /workspace/repo.git`). See `sibling-branches.txt` for both full diffs.

```
shadow-pair-task-rung-reduce: Succeeded / TidepoolQuorumApproved
  message: "tidepool quorum reduce reached reduce.minSuccess approvals; group
  converged"
```

`push-job-args.txt` confirms the fixture's own boundary-push Job never carried
`--integrate-task-branches` — only `--stage-envelopes` for the hand-authored
Milestone/Phase/Plan/Project levels — proving, per D-03, that neither sibling's branch
was ever a candidate for run-branch integration (task-rung sibling branches are
evidence for the floor judgment only, never work destined for the run branch).

## SystemExperiment dispatched a REAL floor evaluator — verdict: **APPROVED, 0 findings,
## gate axis genuinely PASS**

`system-experiment.yaml` applied with the CLI sibling's branch substituted
(`tide/wt-7f4d4413-0480-4369-aa61-740304f2011e`, derived deterministically from the Task
UID, confirmed via `baseline-ref-applied.txt`). The `SystemExperiment` dispatched
evaluator Job `tide-verifier-system-2e957a80-...-1` against
`ghcr.io/jsquirrelz/tide-langgraph-verifier:test`, which completed in ~89s and recorded:

```json
{
  "verdict": "APPROVED",
  "summary": "LangGraph candidate clears all four floor criteria: coherent
    tool-loop with successful recovery from test failures, valid commit on
    proper branch with matching headSHA, correct diff implementation with
    PASS gate result, and appropriate error recovery [gate-command:
    candidate=PASS reference=PASS]",
  "findings": []
}
```

See `evaluator-out.json` (the evaluator's TaskEnvelopeOut, `exitCode: 0`),
`evaluator-findings.json` (matches `out.json`'s inline `verdict`),
`evaluator-in.json` (the pre-substitution rendered prompt), `system-experiment.yaml`
(full CRD, `status.evaluation.decision: APPROVED`, `status.phase: AwaitingApproval`).

**The `[gate-command: candidate=PASS reference=PASS]` annotation is the plan 60-12
Task 1 audit annotation** — `_apply_executor_floor_gate_dominance` appends it to
`summary` on EVERY executor-floor dispatch, whether the candidate gate result is PASS
(preserved, as here) or non-PASS (downgraded). Its presence in `out.json` is the durable,
independently-auditable proof that the captured deterministic gate result was `"PASS"` —
not a narration the judge could have fabricated, since the annotation is appended
code-side, after the LLM's own `<verdict>` text is parsed.

## Evaluator pod log — NON-EMPTY, records candidate gate PASS (operator item 2, closed)

`kubectl logs tide-verifier-system-2e957a80-...-gt6j4 -c subagent` (this session,
captured BEFORE cluster teardown):

```
[gate-command] executor-floor dominance check [gate-command: candidate=PASS reference=PASS]
```

92 bytes — **relap-5's own `evaluator-pod-log.txt` was 0 bytes**; this is the direct,
independent confirmation that plan 60-12 Task 1's stdout audit line
(`_executor_floor_gate_audit_line`, printed unconditionally in the `env.level=="system"`
branch) fires live in a real floor dispatch, not just in the pytest suite. See
`evaluator-pod-log.txt`.

## Per D-15 — no self-approval, no floor relaxation, no "stays CLI"

No `tide approve --system` was run. The APPROVED verdict was surfaced as-is, not
amplified or reinterpreted. `Project.Spec.Subagent.Levels.task.image` remains
`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9` (unchanged, confirmed live).
`SystemExperiment.status.promotion` is empty (confirmed live) — the experiment sits at
`AwaitingApproval` per its own controller-driven park. This lap is evidence-only; the
operator's existing prior approval (60-07's own relap-5 + Task 2 flip/rollback proof)
stands unmodified.

## Teardown

`kind delete cluster --name tide-test` run immediately after the evidence bundle below
was fully captured (all files in this directory were written from live cluster state
BEFORE the delete). Confirmed via `kind get clusters` → "No kind clusters found" after
teardown.

## Evidence index

- `pre-spend-gate-readonly-probes.txt` — full `test-verifier-readonly.sh` output
  against the freshly built image, all 5 probes PASSED
- `dominance-in-image-grep.txt` — in-image grep confirming
  `ExecutorFloorGateEvidence`/`candidate_gate_result`/`_apply_executor_floor_gate_dominance`
  are baked into the image that ran this lap
- `pre-spend-gate-controller.txt`, `embedded-fixture-filenames.txt`,
  `seeded-base-tree.txt` — remaining pre-spend gate detail
- `preflight-check.txt` — the real-key HTTP 200 credit-balance check
- `real-key-swap-confirmation.txt` — confirms the real key (108 bytes) was installed
  into `tide-provider-secret` before the tidepool Task was applied
- `sibling-s0.yaml`, `sibling-s1.yaml`, `reduce-task.yaml` — full Task CRD captures
- `uids.txt` — both siblings' Task UIDs
- `sibling-branches.txt` — both siblings' branch git-log/git-diff, read directly off
  the Project's own workspace bare mirror
- `push-job-args.txt` — the boundary-push Job's own args, confirming
  `--integrate-task-branches` was never set (D-03)
- `baseline-ref-applied.txt` — the deterministically-derived CLI branch ref applied
  into `system-experiment.yaml`
- `system-experiment.yaml` — full SystemExperiment CRD capture (APPROVED verdict park)
- `evaluator-out.json`, `evaluator-findings.json`, `evaluator-in.json`,
  `evaluator-pod-log.txt` — the evaluator's own envelope + findings + rendered
  (pre-substitution) prompt + pod log (**non-empty**, records candidate gate PASS)
- `final-budget.json` — final budget snapshot ($0.45, 38,347 tokens)
- `rogue-job-watch-summary.log` — the watcher's own delete actions (2 already-stub,
  $0 rogue planner Jobs only)
- `final-object-listing.txt` — full namespace object listing at capture time

## Self-Check

- `test -f .../60-07-billable-proof/confirm-lap/RESULT.md` → FOUND (this file)
- `test -s .../confirm-lap/evaluator-pod-log.txt` → FOUND, 92 bytes (non-empty)
- `grep -qE '"verdict":[[:space:]]*"APPROVED"' evaluator-out.json` → matches
- `grep -qiE 'candidate[ =_-]*PASS|gate.*PASS' evaluator-pod-log.txt evaluator-out.json`
  → matches both files
