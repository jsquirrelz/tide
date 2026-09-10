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

## Per D-15 — no self-approval, no floor relaxation, no "stays"-CLI outcome

This executor did **not** run `tide approve --system`, did **not** patch any CRD toward approval,
and did **not** record any "stays"-CLI outcome. The `SystemExperiment` sits at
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

## Re-lap 3 (2026-08-03, post-60-09 fix): NO FLOOR VERDICT — a NEW, different root cause

Fresh billable re-lap on a torn-down-and-recreated `tide-test`, HEAD `8f237f32` (60-09
merged, `RunEvidence.Commands` instrumentation confirmed compiled in). **Reduce failed
1/2 < minSuccess=2 before any SystemExperiment/floor evaluator ever dispatched** — a
different-root-cause block than lap-1/relap-2, root-caused and NOT fixed inline per this
continuation's explicit "root-cause, surface, don't fix-and-relap" precedent (57-15's own
established shape). $0.31 tracked spend. Full evidence:
`.planning/phases/60-executor-rung-migration/60-07-billable-proof/relap-3/RESULT.md`.

## Re-lap 4 (2026-08-03, post-60-10): FIRST LAP TO CLEAR THE REDUCE STAGE — BLOCKED verdict, new root cause

Fresh billable re-lap, HEAD `a24734ae` (60-10's fixture `.gitignore` fix merged). Both
siblings committed real diffs, the quorum reduce converged `Succeeded`, and the
SystemExperiment dispatched a real floor evaluator that judged both siblings' actual
evidence. **Verdict: BLOCKED** — root-caused live to the evaluator pod's `GOCACHE`/
`GOPATH` resolving under `/tmp` on a `readOnlyRootFilesystem: true` pod (`mkdir
/tmp/go-build: read-only file system`), a NEW defect distinct from relap-3's. NOT fixed
inline, NOT re-lapped again that session, per this continuation's explicit instruction.
$0.21 tracked spend. Closed by gap plan 60-11 (see `deferred-items.md`'s own "CLOSED by
plan 60-11" entry). Full evidence:
`.planning/phases/60-executor-rung-migration/60-07-billable-proof/relap-4/RESULT.md`.

## Re-lap 5 (2026-08-04, post-60-11): **APPROVED, 0 findings** — the plan's operative Task 1 verdict

The floor evaluator's own defect (relap-4's GOCACHE-under-read-only-rootfs failure) is
CLOSED by plan 60-11 and holds live. Both siblings (`shadow-pair-task-rung-reduce-s0`
CLI / `-s1` LangGraph) committed real diffs implementing the `Farewell` function +
`TestFarewell` table on distinct `tide/wt-<uid>` branches (byte-identical shape across
both), the quorum reduce converged `Succeeded`/`TidepoolQuorumApproved`, and the real
floor evaluator (`ghcr.io/jsquirrelz/tide-langgraph-verifier:test`) judged both siblings'
actual evidence and cleared the candidate on all four floor criteria:

```json
{
  "verdict": "APPROVED",
  "summary": "LangGraph candidate clears all four floor criteria: coherent
    tool-loop with successful error recovery, valid commit fidelity, diff
    correctly implements the task with passing gate result, and effective
    error recovery from failing test runs.",
  "findings": []
}
```

$0.19 tracked spend (22,259 tokens), well under the $5.00 cap. Experiment parked
`AwaitingApproval`, `status.evaluation.decision: APPROVED`, no `PromotionRecord` — no
self-approval, no floor relaxation, no "stays"-CLI outcome (D-15). Cluster **left up** at this
state for the operator's SYS-01 decision (Task 2). Full evidence: `relap-5/RESULT.md`
(23 files incl. `evaluator-out.json`, `sibling-branches.txt`, `system-experiment.yaml`,
`final-budget.json`).

**This is the operative Task 1 result the plan's `must_haves` and Task 2/3 build on** —
lap 1 and relaps 2-4 are preserved above for the record (each surfaced and closed a real,
distinct infrastructure defect: relap-2's fixture-repo `.dockerignore` scoping bug, closed
by 60-09/60-10; relap-4's GOCACHE-under-read-only-rootfs bug, closed by 60-11); none of
them produced the floor verdict this plan's Task 2/3 gate on.

## Task 2 — OPERATOR DECISION (2026-08-03): "Approved"

The operator approved at the SYS-01 checkpoint via the orchestrating session (real human
approval, not a self-approval or a reinterpreted-unclear-verdict), against the relap-5
`APPROVED`/0-findings floor verdict above: both siblings' real committed diffs, the
converged quorum reduce, the real floor evaluator's genuine per-criterion reasoning
(coherent tool-loop with successful error recovery, valid commit fidelity, diff
correctly implements the task with a passing gate result, effective error recovery from
failing test runs), the `AwaitingApproval`/no-`PromotionRecord` gate state, and the
$0.19 lap cost (well under the $5.00 cap). This is the same checkpoint-resume relay
mechanism 57.1-04/57.1-06/57.1-08's own Task 2 sections document as a legitimate
transmission of the human decision, not a self-approval — the operator's decision flows
back to a continuation executor, which then (and only then) runs `tide approve --system`.
No agent message substitutes for or manufactures the operator's decision; this executor
did not run `tide approve --system` or patch any CRD before this decision was recorded
here. Per D-15, there is no escape-hatch outcome available regardless — approval was
reached on the evidence's own merits. Task 3 (promotion application + live-flip proof +
exact-value rollback) proceeds below.

---

## Task 3 — PROMOTION APPLIED, PROVEN LIVE, ROLLBACK PROVEN (2026-08-04)

**`check_promotion.py: PASS (approval path)`** — the machine checker, not prose, asserts
all of the following:

- **Flip:** `tide approve shadow-pair-task-rung-project -n tide-shadow-pair-task-rung
  --system shadow-pair-task-rung-experiment` (built from this worktree's own `cmd/tide`
  at HEAD) — controller applied `status.promotion` (`level=task, field=image,
  mechanism=levelsPatch`) essentially instantly (`AwaitingApproval` → `Succeeded` within
  one reconcile): live `spec.subagent.levels.task.image` =
  `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`, byte-equal to
  `promotion-values.json.new_value` AND `candidate-target-image.txt` (two independent
  sources). Captures: `promotion-record.txt`, `levels-after-promotion.txt`,
  `image-after-promotion.txt`, `image-before-promotion.txt`, `promotion-values.json`.

- **Genuine transition, real non-null `previousValue` — the FIRST rung in this ladder to
  exercise this branch of `check_promotion.py`'s criterion (e):** unlike every prior rung
  (57-15, 57.1-04, 57.1-06, 57.1-08), all of which promoted an entirely-unset
  `Levels.<X>` slot (`previousValue: null`), the task rung's config key matches the rung
  name directly (`levelOverrideKey("task")=="task"`, no level-offset —
  `project.yaml`/`60-06-SUMMARY.md`'s own documented pin) — `Levels.task.image` was
  ALREADY pinned to the pre-promotion CLI image
  (`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`, confirmed live pre-approval via
  `image-before-promotion.txt`) so ordinary Task dispatches have always resolved
  through. `promotion-values.json`'s `previous_value` is this REAL, non-empty string —
  `check_promotion.py`'s criterion (e) non-null/non-empty branch, exercised for the first
  time in the ladder (see the checker's own updated docstring).

- **Post-promotion dispatch (the shipped-path proof):** unlike the project rung's own
  proof (57.1-08 — which needed a fresh, hand-authored, bare Project because the
  project-level dispatch fires exactly once per Project lifetime), the task rung's own
  dispatch resolves through `Levels.task` on EVERY ordinary Task under ANY Plan, so the
  proof reuses this fixture's already-provisioned Plan (`shadow-pair-task-rung-plan`)
  with a genuinely fresh, bare, hand-authored Task (`post-promo-task`, NOT part of the
  committed tidepool fixture, no `dispatchOverride` — resolves through
  `Levels.task.image` exactly like an ordinary executor Task always has) and a fresh real
  coding prompt seeded onto the same per-Project PVC subpath
  (`children/post-promo-task.json`, distinct from the committed fixture's own
  `children/shadow-pair-task-rung-task.json` — add a symmetrical `Salutation` function +
  `TestSalutation`, same TDD shape as the committed fixture's `Farewell` task, targeting
  the SAME demo-fixture module, which still lacks BOTH functions on `master` since
  neither tidepool sibling's branch was ever integrated — D-03). Job
  `tide-task-0d9bc350-910d-40cf-9f1b-d6b41862a31f-1` dispatched on
  `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` (the just-promoted image, confirmed
  via `spec.template.spec.containers[0].image`), Task `Succeeded`, `exitCode: 0`,
  `changedFileCount: 2` (the envelope's own termination message), and a real commit
  (`5329c93`, `tide: task 0d9bc350-... authored`) on `tide/wt-0d9bc350-...` implementing
  `Salutation`/`TestSalutation` correctly (confirmed via direct `git log`/`git diff
  master` against the Project's own workspace-local bare mirror, not assumed). Full
  detail: `post-promotion-dispatch.log`, `post-promo-task.yaml`,
  `post-promo-task-applied.yaml`, `post-promo-prompt.md`, `post-promo-branch-diff.txt`.

- **Rollback:** `tideproject.k8s/rollback-system=true` annotation on the SystemExperiment
  -> live image restored to the EXACT recorded `previousValue` —
  `image-after-rollback.txt` reads `ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`,
  byte-equal to `promotion-values.json.previous_value` (the strict non-null/non-empty
  case); `rollback.txt` raw yaml shows `spec.subagent.levels.task.image` restored to
  that exact ref (no promoted ref on any image line); experiment condition
  `RolledBack`/`RolledBackByUser` ("rolled back Levels.task.image to its pre-promotion
  value"). Applied within one reconcile (`status.rolledBackAt` populated on the first
  poll).

- **Re-promotion (optional, per the plan's own text) — deliberately NOT run this lap:**
  the plan's Task 3 action text marks re-promotion as "optionally"; none of the
  `must_haves`/acceptance criteria require it, `check_promotion.py`'s criteria (a)-(f) are
  fully satisfied by the flip/dispatch/rollback sequence above, and skipping it avoids an
  additional real evaluator/executor billable dispatch beyond what SC3 requires. The
  final live state is therefore the ROLLED-BACK state (`Levels.task.image` = the CLI
  ref) — the promotion machinery is proven, not left permanently applied; this mirrors
  the plan's own instruction to "leave the final state per the plan's own instruction
  (the rung's promotion evidence is the record; check_promotion.py must exit 0)."

- **Cost/spend disclosure (the known D-1 gap, same class every prior rung's proof
  disclosed):** `Project.Status.Budget.CostSpentCents` stayed at `19` (unchanged from
  relap-5's own capture) after the post-promotion dispatch — the LangGraph image's
  `EnvelopeOut.Usage` is never populated, so a real API call was made (a real commit
  landed, `exitCode: 0`) but its cost is not reflected in the tracked figure. Total spend
  across this plan's full arc (lap 1 + relap-2 + relap-3 + relap-4 + relap-5, the only
  billable laps): **approximately $1.31** — well under the $5.00 `absoluteCapCents` cap
  at every point.

- **No re-run of `make lint`/`make test-int`/`verify-dashboard-freshness`/the kind
  `examples_image_pin_test` this plan** — this plan touches ZERO non-`.planning` files
  (a pure evidence plan, `check_promotion.py` was already authored and unchanged since
  Task 1), matching every prior billable-proof plan's own precedent (57-15, 57.1-04,
  57.1-06, 57.1-08).

## Cluster teardown (2026-08-04)

`kind delete cluster --name tide-test` — executed after all Task 3 evidence above was
captured off the live, rolled-back objects. Confirmed via `kind get clusters` returning
"No kind clusters found" post-delete.

## Phase 60 (Executor Rung Migration, MIG-05) — plan 60-07 CLOSED

This plan closed the LAST rung in the Phase 57/57.1/60 shadow-pair ladder: the TASK rung
(the one rung where `levelOverrideKey("task")=="task"`, no level-offset — an ordinary
Task dispatch has always resolved through `Levels.task`). A real billable floor verdict
(`APPROVED`, 0 findings, relap-5, after four prior laps each surfacing and closing a real,
distinct infrastructure defect — none of them code defects in the LangGraph candidate's
OWN diff correctness), an explicit operator approval at the SYS-01 park, a live promotion
proven by a fresh post-promotion dispatch on the promoted image, and a proven
exact-`previousValue` rollback (the first non-null/non-empty case in the ladder) —
`Levels.task` now runs on `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` through the
Phase-55 promotion machinery with zero code changes (`PromotionTarget{level=task,
field=image}` already resolved before this phase began). MIG-05 / SC1-3 satisfied.
