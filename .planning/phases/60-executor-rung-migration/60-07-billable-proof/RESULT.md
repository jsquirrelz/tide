# Plan 60-07 Task 1 — billable task-rung floor lap — RESULT

**Date:** 2026-08-03
**Cluster:** `tide-test` (kind, fresh — `make test-int-kind-prep` + `make install` + cert-manager
v1.20.2 + `helm upgrade --install`), **LEFT UP** at AwaitingApproval per this plan's own
instruction, for operator inspection and a possible Task 3 continuation.
**Spend:** **$0.24 tracked** (`Project.Status.Budget.CostSpentCents`), well under the $5.00
`absoluteCapCents` cap (4.8%). Real `ANTHROPIC_API_KEY` from `~/.tide/anthropic.key` (never
committed/echoed — only its byte length, 108, was ever printed). The floor evaluator's own LLM
judge call is NOT separately reflected in this figure — the LangGraph image's `EnvelopeOut.Usage`
is never populated (the known D-1 gap every prior rung's billable proof has disclosed; see
57.1-08's own Task 3 for the identical disclosure). A real judge call did happen (the verdict
below is genuine per-finding reasoning, not a stub/deterministic response) — its cost is real but
untracked.

## Pre-spend gate (confirmed BEFORE any billable dispatch)

All code-bearing images rebuilt from this worktree's HEAD (`59aaec8b`, which has 60-01..60-06 all
merged) via `make test-int-kind-prep`:

- `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` — confirmed to carry 60-05's
  `executor_evidence.py` (`docker run --rm --entrypoint sh ... find / -iname executor_evidence.py`
  → `/app/verifier/executor_evidence.py` present). This image's content-addressed layer matched a
  pre-existing local cache entry (built earlier in this same worktree's session at content-identical
  source) — Docker's own SHA-based layer cache is the correctness proof here, not a wall-clock
  heuristic: a changed source file cannot produce a byte-identical layer hash.
- `controller:test` — confirmed to carry 60-01's winner-carry fix (`docker cp` the `/manager`
  binary out and `strings | grep -c carryViaBranch` → 14 occurrences, i.e. compiled in, not a stale
  binary).
- `ghcr.io/jsquirrelz/tide-reporter:test` — rebuilt in the same `make test-int-kind-prep` run.

All images `kind load docker-image`'d into a **freshly created** `tide-test` cluster (no prior
cluster was up; confirmed via `kind get clusters` → "No kind clusters found" immediately before
this lap started).

## Cluster setup

1. `make test-int-kind-prep` (builds 10 images + `bin/tide`, creates `tide-test` via
   `test/integration/kind/cluster.yaml`, `kind load`s all images).
2. `make install` (CRDs) + cert-manager v1.20.2 (webhook TLS prereq, waited `Available`).
3. `helm upgrade --install tide charts/tide` with the SAME `--set` list
   `test/integration/kind/suite_test.go`'s `helmControllerArgs()` uses (every code-bearing image
   repointed at its kind-loaded `:test` tag, `subagent.defaults.image` = the stub image so any
   *rogue* hierarchy-planner dispatch outside this fixture's own `Levels.task` pin stays $0,
   `dashboard.enabled=false`, `--wait --timeout 5m`) — **no extra stub override on
   `images.tideLanggraphVerifier`** this time (unlike 60-06's deliberately-$0 mechanics lap): this
   lap needs the REAL `tide-langgraph-verifier:test` image dispatched for both the LangGraph
   sibling and the floor evaluator.
4. `examples/projects/medium`'s namespace/PVC/init-Job/git-http-server (steps 1-2-3-5-6 of that
   directory's own README, in order — step 4's signing-key mirror and steps 7-9's own Project apply
   were skipped: this fixture reuses ONLY the git remote infrastructure, never applies the medium
   sample's own Project).
5. Fixture apply per `shadow-pair-task-rung/README.md`: `project.yaml` with
   `CLI_IMAGE=ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9` substituted, then the provider Secret
   REPLACED with the real key (`kubectl create secret ... --dry-run=client -o yaml | kubectl apply
   -f -`, confirmed 108 bytes post-replace, never the committed stub value), then
   `per-namespace-resources.yaml` + signing-key mirror + kind PVC prewarm, then the prompt seed Job.

## Pre-flight credit-balance check (before the real billable dispatch)

A throwaway `curlimages/curl` Pod called `POST https://api.anthropic.com/v1/messages` directly
with the real key (`max_tokens: 1`) — **HTTP 200**, a real `msg_...` response body, confirming
sufficient credit balance before spending on the actual lap.

## Operational deviation: a rogue Task spent on the REAL CLI image (found live, mitigated in ~40s)

**New finding for this rung, not seen at any prior (cheap-tier or planner-rung) lap.** The
Project's own admission-time reconciliation raced ahead of this executor: within ~15s of applying
`project.yaml`, a rogue project-level planner Job fired (documented, expected —
`subagent.defaults.image` = stub, $0), and its stub output apparently emitted a plan-level planner
dispatch against THIS fixture's own hand-authored Plan (`shadow-pair-task-rung-plan`, also stub,
$0), whose own stub output emitted a rogue child Task (`stub-task-1`) — but **`stub-task-1` is an
ORDINARY Level=task dispatch**, and this fixture's whole point is that `Levels.task.image` is
pinned to the **REAL** CLI image (`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`), not the stub.
So `stub-task-1`'s Job (`tide-task-b82a11d8-...`) dispatched on the real image and began spending
real money on unrelated stub-generated work, BEFORE this executor could intervene per the fixture's
own README step 5 (which only anticipates deleting the rogue PLAN-level planner Job, not a
rogue TASK it might emit). **Mitigated within ~40s**: `kubectl delete job
tide-task-b82a11d8-... --ignore-not-found` (Rule 1 — actively-spending unintended dispatch is a
bug requiring immediate stop, not a design decision). The Task then transitioned to `Failed`
(`exitCode=1 result=`, i.e. an empty result — consistent with a SIGTERM before any envelope was
written, not a completed dispatch) and, per `maxAttemptsPerTask: 1`, was never retried.
`Project.Status.Budget.CostSpentCents` never recorded any spend attributable to this Task (the
figure stayed exactly $0.24, matching the real tidepool siblings' own two dispatches with no
attributable delta) — consistent with the kill landing before any billed API call completed, though
this cannot be proven with certainty from the evidence captured (the pod's own logs were lost with
the deleted Job). Evidence: `rogue-stub-task-1.yaml`. **Root cause is out of THIS plan's scope**
(fixing it would mean teaching the hierarchy-planner/materialization path to never emit an ordinary
Task under a Plan whose owning Project pins `Levels.task` to a real image while cheaper levels stay
stub — a genuine Rule-4-scale design question, not a one-line fix) — logged to
`.planning/phases/60-executor-rung-migration/deferred-items.md` as a follow-up, not fixed here.
This did NOT affect the real fixture's own tidepool group, which is a structurally separate Task
tree (`shadow-pair-task-rung-reduce`/`-s0`/`-s1`, distinct UIDs, distinct wave).

## Task 1 — REAL billable N=2 shadow-pair on the production tier (both siblings succeeded)

Both siblings dispatched as ORDINARY EXECUTORS (`Role="executor"`, `Level="task"`,
`Rung="task"` — Pattern 1 holding live, matching 60-06's own mechanics-lap confirmation) against
the REAL small coding task in `fixture-prompt.md` (add a `Farewell` function + a table-driven
`TestFarewell`, TDD-ordered).

- **s0 (CLI reference, quorum winner, index 0):** `ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`.
  Committed `d96ded1` ("tide: task 38e60eaf-... authored") on its own
  `tide/wt-38e60eaf-8e9b-4d52-ae86-57987a5ce735` branch — **54 insertions across `main.go` (+6) and
  `main_test.go` (+48)**, real `Farewell` implementation + real `TestFarewell` table. Task
  `Succeeded`, stamped `tideproject.k8s/tidepool-winner=true` (quorum's deterministic
  index-0-wins-on-all-success rule).
- **s1 (LangGraph candidate, index 1):** `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`.
  Committed `4927737` ("tide: task 8003edd1-... authored") on its own
  `tide/wt-8003edd1-fe29-4ad8-af8c-f42639c008aa` branch — **also 54 insertions across `main.go`
  (+6) and `main_test.go` (+48)**, byte-count-identical shape to the CLI reference's own diff. Task
  `Succeeded`.

Both branches confirmed via direct `git log`/`git show --stat` against the Project's own
workspace-local bare mirror (`/workspace/repo.git` on the `tide-projects` PVC) — evidence in
`sibling-branches.txt`. **Two distinct `tide/wt-<uid>` branches, each with exactly one real commit
touching `main.go`/`main_test.go` — must_have #1 CONFIRMED.**

## Reduce converged, no WinnerCarriedNothing (must_have #3, Pattern 2 holding live)

```
tide-shadow-pair-task-rung-reduce: Succeeded / TidepoolQuorumApproved
  message: "tidepool quorum reduce reached reduce.minSuccess approvals; group converged
  with no billable Job dispatched"
```

Full object: `reduce-task.yaml`. Pattern 2 (`ensureRungWinnerCarried`'s branch-carry, not the
fail-closed `resolveRungWinnerParent`) holds live at production scale, matching 60-06's own
cheap-tier confirmation.

## Neither sibling's branch reached `--integrate-task-branches` (Pattern 3 / D-03 holding live)

The only push Job after both siblings succeeded (`tide-push-wave-6f879a1e-...-2`, args in
`push-job-args.txt`) carries `--integration-only` and **no `--integrate-task-branches` flag at
all**. Neither `tide/wt-38e60eaf-...` nor `tide/wt-8003edd1-...` is destined for the run branch —
correct, deliberate behavior for a task-rung shadow pair (`git_writer.go`'s
`succeededTaskBranches`, Phase 60 D-03): both siblings' branches are evidence for the floor
judgment only.

## The floor evaluator dispatched, read BOTH siblings' real diffs, and produced a genuine verdict — REPAIRABLE, not APPROVED

`system-experiment.yaml` applied with the CLI sibling's own deterministically-derived branch
(`tide/wt-38e60eaf-...`) as `spec.baseline.ref`. The `SystemExperiment` selected the EXECUTOR
floor template (`floorCtx.Rung == "task"` dispatch arm — `candidateTarget: {level: task, field:
image}`, matching `system-candidate.yaml`'s declared target with no level-offset, the ONE rung
where `levelOverrideKey("task")=="task"`), dispatched a real evaluator Job
(`tide-verifier-system-4ff37d36-...-1`) on `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` with
the real gate command (`TIDE_GATE_COMMAND=go build ./... && go test ./...`) and both real sibling
UIDs threaded onto the Job spec (`evaluator-job-spec.json`, credentials scrubbed) — the same
controller-side evidence-plumbing (60-05) 60-06 confirmed mechanically, now proven against REAL
evidence for the first time.

**Verdict (`evaluator-out.json` / `floor-verdict.json`, the pod's own termination message —
`gateDecision: REPAIRABLE, findingsCount: 3, highSeverityCount: 1`):**

```json
{
  "verdict": "REPAIRABLE",
  "summary": "Candidate fails fixture gate-command verification (exit_code=127 indicates missing test runner); diff is correct but mechanical gate validation blockers must be addressed before promotion.",
  "findings": [
    {
      "dimension": "fixture_gate_command_result",
      "severity": "blocker",
      "confidence": "high",
      "evidence": "Fixture gate-command result reports FAIL (exit_code=127) ... Exit code 127 typically indicates 'command not found' or missing test infrastructure.",
      "suggestedFix": "Ensure test execution environment has required Go tooling (go test) ... The diff itself is correct ...; the issue is environmental/infrastructure, not code logic."
    },
    {
      "dimension": "tool_loop_observability",
      "severity": "major",
      "confidence": "medium",
      "evidence": "Tool-loop trace reports 'no per-command trace recorded ... this runtime's RunEvidence.Commands is empty' ... prevents independent verification of tool-loop behavior ...",
      "suggestedFix": "Enable per-command tracing in the LangGraph executor's RunEvidence collection ..."
    },
    {
      "dimension": "diff_functional_correctness",
      "severity": "advisory",
      "confidence": "high",
      "evidence": "The committed diff (492773797a1be0b0f707d657a70c215b86600dba) implements all task requirements correctly: (1) Farewell function ... mirrors Greeting ... (2) TestFarewell with table-driven structure ... (3) TestGreeting created (bonus) ... (4) main() updated ... (5) no unrelated files modified ... syntactically and logically sound.",
      "suggestedFix": "This is not a code fix—the implementation is correct. The issue is gate-command validation infrastructure."
    }
  ]
}
```

**Root cause identified (not fixed in this plan — see below): the evaluator image has no Go
toolchain.** `cmd/tide-langgraph-verifier/Dockerfile` is deliberately built `FROM
python:3.13-slim-bookworm` with only `git` installed via `apt-get` — its own header comment states
"Single-stage: no Go build stage needed ... this image is pure Python." `executor_evidence.py`'s
`_run_gate_command_against_sibling` runs the fixture's gate command
(`go build ./... && go test ./...`) via `subprocess.run(gate_command, shell=True, cwd=<worktree>)`
— with no `go` binary on `PATH`, the shell reports "command not found" (exit code 127), which the
mechanical PASS/FAIL check (correctly, per its own fail-closed design — D-06/D-09) reads as FAIL.
**This is a structural infrastructure gap in the evaluator's own execution environment, not a
defect in the LangGraph candidate's code** — the evaluator's OWN `diff_functional_correctness`
finding (advisory, high confidence) independently confirms the candidate's diff is correct and
complete. This is exactly the gap 60-06's own "Scope note: stub vs real evidence" section
anticipated and explicitly deferred to this plan ("this pre-step's ... live behavior against a
REAL fixture is unverified here [at $0] ... explicitly deferred to plan 60-07's billable floor
lap, which dispatches the real image end-to-end").

## Per D-15 — no self-approval, no floor relaxation, no "stays CLI"

This executor did **not** run `tide approve --system`, did **not** patch any CRD toward approval,
and did **not** record any "stays CLI" outcome. The `SystemExperiment` sits at
`status.phase: AwaitingApproval` with `status.evaluation.decision: REPAIRABLE` and **no**
`status.promotion` (confirmed empty via `kubectl get systemexperiment ... -o
jsonpath='{.status.promotion}'`). `Project.Spec.Subagent.Levels.task.image` remains
`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9` (unchanged, confirmed live).

Per the plan's own Task 1 instruction ("If the floor returns BLOCKED/REPAIRABLE, root-cause it,
gap-fix at the source ... and re-lap — no escape hatch") the root cause above IS identified. This
executor did **not** attempt to fix `cmd/tide-langgraph-verifier/Dockerfile`, rebuild the image,
and re-lap within this same session — mirroring this project's own established precedent for
exactly this shape of finding (Phase 57's 57-15 cascade: every billable-lap non-clearing verdict
was root-caused, then routed to a SEPARATE gap-closure plan authored and executed in a later
session, THEN re-lapped — never fixed-and-immediately-relapped inline). Rebuilding a shipped
component image's own supply chain (installing a language toolchain into an image whose own header
comment deliberately documents "no Go build stage needed ... pure Python") is a real, if
small, design decision the operator should see and confirm before more billable spend, not
something to silently reverse mid-lap. This is surfaced at the Task 2 checkpoint below for the
operator's explicit direction, per this plan's own `autonomous: false` / `blocking-human` posture
and SYS-01 ("evidence informs, the human decides").

## Cluster left up

Per this plan's own Task 1 `<done>` criterion and this executor's own instructions, the
`tide-test` cluster is **left running** at this state (experiment `AwaitingApproval`, both real
sibling branches intact on the workspace PVC, no promotion applied) for operator inspection and a
possible Task 3 continuation once the evaluator's infrastructure gap is addressed.

## Evidence index

- `evaluator-job-spec.json` — the real evaluator Job's env/args (credentials scrubbed)
- `evaluator-out.json` / `floor-verdict.json` — the evaluator's own termination message + parsed verdict
- `reduce-task.yaml`, `sibling-s0.yaml`, `sibling-s1.yaml` — full Task CRD captures
- `system-experiment-applied.yaml` / `system-experiment-final.yaml` — spec as applied / final status
- `sibling-branches.txt` — `git branch -a` + `git log`/`git show --stat` against the real workspace bare mirror
- `push-job-args.txt` — boundary/wave push Job args (confirms no `--integrate-task-branches`)
- `rogue-stub-task-1.yaml` — the deleted rogue Task's final (Failed) state
- `final-object-listing.txt` — full namespace object listing at capture time
- `final-budget.json` — `Project.Status.Budget` at capture time ($0.24)
- `manager.log` — controller manager log for the lap window
- `independent-gate-check.txt` — an executor-side attempt to independently re-run `go build`/`go
  test` against each sibling's committed branch tip in an ad-hoc container; inconclusive (hit a
  `go.mod`-resolution environment mismatch unrelated to the evaluator's own gate-command
  execution — not pursued further since the evaluator's own real, in-pod gate-command result above
  is the plan's actual required evidence)
- `uids.txt` — s0/s1/project UIDs used to derive branch names and envelope paths

## Self-Check

- `test -f .planning/phases/60-executor-rung-migration/60-07-billable-proof/RESULT.md` → FOUND (this file)
- `test -f .planning/phases/60-executor-rung-migration/60-07-billable-proof/check_promotion.py` → FOUND
- `grep -qiE 'APPROVED|REPAIRABLE|BLOCKED' RESULT.md` → matches "REPAIRABLE" (multiple occurrences)

## Re-lap 2 (2026-08-03, after gap plan 60-08's Go-toolchain + RunEvidence.Commands fix)

Fresh billable re-lap, full evidence at `relap-2/RESULT.md`. **Outcome changed shape
entirely: the reduce failed to converge (1/2 < minSuccess=2) before any floor
evaluator ever dispatched — no GateDecision was produced this lap.** s0 (CLI)
succeeded identically to lap 1 ($0.36 total spend). s1 (LangGraph) hit a NEW,
Phase-60-unrelated root cause newly EXPOSED (not created) by 60-08's toolchain fix:
the fixture's target demo-remote repo was seeded missing `go.mod`/`go.sum`/
`main_test.go` (a pre-existing `.dockerignore` build-context scoping bug in
`images/tide-demo-init/Dockerfile`'s fixture-COPY step), so once the LangGraph
candidate could actually run the fixture prompt's literal `go build`/`go test`
instructions, it discovered an unbuildable repo and attempted a self-directed
`go mod init` fix — correctly blocked by the fail-closed declared-output-paths
guard (`terminalReason: blocked`). Root-caused with three independent lines of
evidence (seeded-repo tree, the shipped binary's own embedded file list, and the
`.dockerignore` text itself); NOT fixed inline, NOT re-lapped again this session
per explicit instruction. Two candidate fix shapes identified (fix the
`.dockerignore` scoping vs. narrow the fixture-prompt's own build-command
instructions) — both out of this session's scope, logged to `deferred-items.md` for
operator direction. No self-approval; no `SystemExperiment` was ever applied (there
was nothing to approve). Cluster `tide-test` left up.
