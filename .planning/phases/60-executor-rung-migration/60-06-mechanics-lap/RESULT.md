# Plan 60-06 Task 2 — Cheap-tier/stub mechanics lap RESULT

**Date:** 2026-08-03
**Cluster:** `tide-test` (kind, fresh — created via `make test-int-kind-prep`), torn down after capture.
**Spend:** **$0.00 — zero billable spend.** Every dispatch (both tidepool siblings AND the SystemExperiment's
floor evaluator) ran the kind-loaded `ghcr.io/jsquirrelz/tide-stub-subagent:test` Go binary. No
`ANTHROPIC_API_KEY` was used anywhere in this lap; the provider Secret carries a stub value only. This is a
deliberate, narrower choice than the plan's own "cheap-tier/stub" framing (which permits a small real spend)
— the parallel-executor's environment constraints for this worktree required literal zero spend. See
"Scope note: stub vs real evidence" below for what this trades off, and why it still proves the
plan-required mechanics.

## Images built (from HEAD, `make test-int-kind-prep`)

`controller:test`, `ghcr.io/jsquirrelz/tide-reporter:test`, `ghcr.io/jsquirrelz/tide-stub-subagent:test`,
`ghcr.io/jsquirrelz/tide-credproxy:test`, `ghcr.io/jsquirrelz/tide-push:test`,
`ghcr.io/jsquirrelz/tide-import:test`, `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` (built, loaded, but
NOT used as the dispatch image in this $0 lap — see below), `ghcr.io/jsquirrelz/tide-egress-proxy:test`,
`ghcr.io/jsquirrelz/tide-demo-init:1.0.0`, `ghcr.io/jsquirrelz/tide-git-http-server:1.0.0`.

## Install recipe

- CRDs: `make install` (widened `Rung` enum from 60-01 confirmed installed — `Task`/`Wave`/etc. CRDs
  created cleanly with `rung: task` accepted by the schema).
- cert-manager `v1.20.2` (webhook TLS prerequisite), rolled out clean.
- Chart: `helm upgrade --install tide charts/tide -n tide-system` with the SAME base `--set` list
  `test/integration/kind/suite_test.go`'s `helmControllerArgs` uses (controller/stub-subagent/credproxy/
  reporter/import/push all repointed at their kind-loaded `:test` tags), **plus one extra override for this
  $0 lap**: `images.tideLanggraphVerifier.repository=ghcr.io/jsquirrelz/tide-stub-subagent` (tag/pullPolicy
  unchanged) — mirroring `test/integration/kind/generate_filter_ceiling_test.go`'s own established
  zero-spend precedent (that spec repoints the SAME chart key at the stub image for its filter-verifier
  dispatch). This makes the SystemExperiment's floor-evaluator Job run the stub binary too, so the whole
  lap — both tidepool siblings AND the judge — is $0.
- `examples/projects/medium`'s namespace/PVC/init-Job/git-http-server (apply-order steps 1/2/5/6 from that
  directory's own README) provide the shared in-cluster git remote this fixture's `targetRepo` points at.

## Fixture apply — ONE real bug found and fixed (Rule 1)

The fixture's own `README.md` (as authored in Task 1) sequenced `per-namespace-resources.yaml` (step 2)
BEFORE `project.yaml` (step 3, which creates the `tide-shadow-pair-task-rung` Namespace) — copied verbatim
from `shadow-pair-plan-rung/README.md`'s identical ordering. Applying live reproduced the failure
immediately: `NotFound: namespaces "tide-shadow-pair-task-rung" not found` for every object in
`per-namespace-resources.yaml`. **Fixed at the root**: swapped step 2/3 content in `README.md` so
`project.yaml` (namespace-creating) applies first, `per-namespace-resources.yaml` second — committed as
part of this plan's Task 2 (see SUMMARY.md's deviation log). The live apply sequence below reflects the
CORRECTED order.

1. `kubectl apply -f project.yaml` (stub image substituted for `__CLI_IMAGE__`) — Namespace, PVC, provider
   Secret, Project, hand-authored Milestone/Phase/Plan created.
2. `kubectl apply -f per-namespace-resources.yaml` + mirrored `tide-signing-key` Secret.
3. PVC prewarm pod (kind `WaitForFirstConsumer` workaround) — `tide-projects` PVC bound in ~19s.
4. Project reached `phase: Running` (clone Job + project-level planner dispatched) in ~15s.
5. **Rogue planner Jobs fired at BOTH the project level AND the plan level** before this lap could
   intervene (the fixture's threat model T-60-06-03 anticipated the plan-level case from the plan-rung
   fixture's own precedent; this lap additionally observed the SAME class at the PROJECT level, since this
   fixture hand-authors ALL FOUR ancestor levels but the reconciler still dispatches an ordinary
   project-level planner unconditionally on `Running`). Both rogue Jobs ran the stub image (chart default =
   stub via the helm `subagent.defaults.image` override), so this was $0 either way. The rogue plan-level
   planner's own materialized child (`stub-task-1`) succeeded and its wave-push Job hit
   `BackoffLimitExceeded` (likely a push-lease race against the concurrent project-level boundary push,
   both targeting the same run branch in a narrow window) — the failed Job was garbage-collected and did
   NOT propagate an error condition onto the Plan; wave materialization for THIS fixture's own tidepool
   Task was unaffected. Documented here as an operational observation, not root-caused further (out of
   scope per the threat model's `accept` disposition; zero cost either way).
6. Seeded `fixture-prompt.md` onto the real per-Project PVC subpath as
   `children/shadow-pair-task-rung-task.json`.
7. Applied `tidepool-task.yaml` (both `siblingOverrides[].image` substituted to the SAME stub image) +
   `system-candidate.yaml`.

## Observed: both siblings, real distinct commits (must_have #1, #3)

Both tidepool siblings (`shadow-pair-task-rung-reduce-s0`/`-s1`) reached `Succeeded` in ~9s each:

```
NAME                              PHASE       AGE
shadow-pair-task-rung-reduce      Succeeded   (reason: TidepoolQuorumApproved)
shadow-pair-task-rung-reduce-s0   Succeeded   (tidepool-winner=true)
shadow-pair-task-rung-reduce-s1   Succeeded
```

Pod logs (real, distinct commit hashes):

```
stub-subagent: committed worktree /workspace/worktrees/e1bc08e3-00f5-4a59-92d1-253b9b9c0a01 @ eebf6bf9804160788dd6b0fa80e089250d932f63
stub-subagent: committed worktree /workspace/worktrees/16fe269c-b479-48a4-aaf5-089d85687737 @ 6620a557f67249584aa2fbc9d8e2be1627348161
```

Confirmed via direct `git` inspection of the shared bare repo on the workspace PVC (`/workspace/repo.git`):

```
$ git branch -a
* master
+ tide/run-shadow-pair-task-rung-project-1785751791
+ tide/wt-16fe269c-b479-48a4-aaf5-089d85687737
+ tide/wt-e1bc08e3-00f5-4a59-92d1-253b9b9c0a01

$ git log --oneline tide/wt-e1bc08e3-00f5-4a59-92d1-253b9b9c0a01 -3
eebf6bf tide: task e1bc08e3-00f5-4a59-92d1-253b9b9c0a01 authored
b523639 tide: stage planning artifacts (project)
9ce6965 Initial fixture content (Phase 5 D-B3)

$ git log --oneline tide/wt-16fe269c-b479-48a4-aaf5-089d85687737 -3
6620a55 tide: task 16fe269c-b479-48a4-aaf5-089d85687737 authored
b523639 tide: stage planning artifacts (project)
9ce6965 Initial fixture content (Phase 5 D-B3)
```

Two **distinct `tide/wt-<uid>` branches**, each with **exactly one real commit** beyond the common base —
must_have #1 ("two distinct tide/wt-<uid> sibling branches, each with >=1 real commit") CONFIRMED.

**Pattern 1 (`buildEnvelopeIn` rung-stamping fix) holds live**: both siblings dispatched via the ORDINARY
executor Job-naming convention (`tide-task-<uid>-1`), not the planner convention (`tide-plan-<uid>-1`/
`tide-milestone-...`) the rogue plan-level dispatch used — confirming `Role="executor"`/`Level="task"` was
preserved for a `Rung: "task"` sibling. Manager log corroboration (`resolved subagent dispatch`,
`"level":"task"`) for both `shadow-pair-task-rung-reduce-s0` and `-s1`.

## Observed: quorum reduce converged, no WinnerCarriedNothing (must_have #3, Pattern 2)

```yaml
status:
  conditions:
  - reason: TidepoolQuorumApproved
    status: "True"
    type: Succeeded
    message: 'tidepool quorum reduce reached reduce.minSuccess approvals; group converged
      with no billable Job dispatched'
  phase: Succeeded
```

**Pattern 2 (`ensureRungWinnerCarried` widened early-return) holds live**: the reduce CR converged to
`Succeeded`/`TidepoolQuorumApproved` — NOT `Failed`/`ReasonWinnerCarriedNothing`. Before the 60-01 fix, EVERY
task-rung reduce would have hard-failed here via `resolveRungWinnerParent`'s fail-closed `default` case.
`shadow-pair-task-rung-reduce-s0` (index 0, the CLI slot) was stamped `tideproject.k8s/tidepool-winner=true`
— quorum's deterministic index-0-wins-on-all-success rule, consistent with the 57-15 cascade's own
documented `pickQuorumWinner` behavior.

## Observed: neither sibling branch reached `--integrate-task-branches` (Pattern 3, D-03)

The only push Job that ran in this namespace after both siblings succeeded was the project-level boundary
push (`tide-push-e0cce93a-...`), whose args carry **no `--integrate-task-branches` flag at all** — it only
staged the project-level planning artifact:

```
"--mode=push", "--branch=tide/run-shadow-pair-task-rung-project-1785751791", ...,
"--commit-message=tide: stage planning artifacts (project)",
"--stage-envelopes=e0cce93a-8bd4-406b-941f-ae603c827fa0:project/shadow-pair-task-rung-project"
```

Direct inspection of the remote (`git ls-remote http://git-http-server.../demo-remote.git`) confirms only
`master` and the run branch exist there — **neither `tide/wt-e1bc08e3-...` nor `tide/wt-16fe269c-...` was
ever pushed to the remote, let alone merged**. This is the CORRECT, deliberate behavior per
`git_writer.go`'s `succeededTaskBranches` Phase 60 D-03 comment: a task-rung winner's branch is evidence for
the floor judgment, never work destined for the run branch (unlike an ordinary, non-rung executor Task,
which WOULD be the carrier). A branch from either sibling appearing in `--integrate-task-branches` here
would have been a regression — it did not.

## Observed: SystemExperiment selected the executor floor template, produced a verdict (must_have #4)

```yaml
status:
  candidateIdentity:
    runtimeVersion: ghcr.io/jsquirrelz/tide-stub-subagent:test
  candidateTarget: {field: image, level: task, value: ghcr.io/jsquirrelz/tide-stub-subagent:test}
  conditions:
  - reason: EvaluatorDispatched
    message: Dispatched evaluator job tide-verifier-system-3f4b274a-...-1 for candidate
      shadow-pair-task-rung-candidate@rung5-task-mechanics
  - reason: AwaitingApproval
    message: 'SystemExperiment awaiting operator promotion approval...'
  evaluation:
    completedAt: "2026-08-03T10:14:08Z"
    decision: APPROVED
  phase: AwaitingApproval
```

**Controller-side evidence plumbing (60-05) confirmed live via direct evaluator Job spec inspection** — the
real, controller-authored env vars threaded onto the dispatched evaluator Job:

```
TIDE_GATE_COMMAND=go build ./... && go test ./...
TIDE_SHADOW_CANDIDATE_UID=16fe269c-b479-48a4-aaf5-089d85687737   (s1, the LangGraph slot)
TIDE_SHADOW_REFERENCE_UID=e1bc08e3-00f5-4a59-92d1-253b9b9c0a01   (s0, the CLI slot)
```

This proves `experiment_controller.go`'s `floorCtx.Rung == "task"` dispatch arm correctly selected the
executor floor path (not the planner-rung comparative child-evidence path) and correctly threaded the
REAL fixture gate command (`tidepool-task.yaml`'s `spec.verification.gateCommand`, resolved with
`Verification.Phase` deliberately unset so the ordinary Task-loop verifier never separately fired — see
`tidepool-task.yaml`'s own header comment) plus both real sibling UIDs onto the live Job spec — not asserted
via envtest against a fake client, but observed directly on a real dispatched Job in a real cluster.

A floor verdict WAS produced (`evaluation.decision: APPROVED`), and the SystemExperiment correctly parked at
`AwaitingApproval` (evidence informs, the human decides — no auto-promotion). This lap did NOT run
`tide approve --system` — no promotion was applied, matching the plan's own scope (60-07 is the billable
floor lap; this is mechanics only).

## Scope note: stub vs real evidence (honest limitation of this $0 lap)

The evaluator ran the STUB binary (Go, `dispatchVerifierSuccess`), not the real
`tide-langgraph-verifier:test` Python image. The stub returns a deterministic `APPROVED` verdict WITHOUT
literally executing `executor_evidence.py`'s pod-side pre-step (the real `git show`/gate-command subprocess
read of each sibling's worktree diff). This means:

- **CONFIRMED at $0**: the controller correctly selects the executor floor dispatch arm, correctly builds
  and threads the real gate command + real sibling UIDs onto a real Job spec, the tidepool/reduce/carry
  mechanics (Patterns 1/2/3) all hold live, and SOME floor verdict is produced and parked correctly.
- **NOT exercised at $0**: `executor_evidence.py`'s own live subprocess behavior (reading each sibling's
  real `git diff`, running the gate command against each sibling's worktree, reconstructing a per-runtime
  tool-loop trace) — this pre-step is deterministic Python (zero LLM calls of its own), but the container
  that hosts it (`tide-langgraph-verifier:test`) was not the dispatched image in this lap, so its live
  behavior against a REAL fixture is unverified here. This is explicitly deferred to plan 60-07's billable
  floor lap, which dispatches the real image end-to-end (both the evidence pre-step AND the LLM judge call)
  against a real small ANTHROPIC_API_KEY spend — the plan's own text: "This lap is CHEAP/stub — the billable
  floor lap is 60-07."

This tradeoff is a narrower cut than the plan's own "cheap-tier/stub" framing (which would have permitted a
small real spend using the real images) — chosen because this worktree's environment explicitly required
zero billable spend and no real API key. `cmd/tide-langgraph-verifier/verifier/tests/test_executor_evidence.py`
(16 unit tests, landed in 60-05) already covers `executor_evidence.py`'s own logic deterministically at the
Python-test level; what remains unverified until 60-07 is specifically its LIVE behavior inside a real
dispatched pod against this real fixture.

## Must-have checklist (plan 60-06 Task 2 acceptance criteria)

- [x] Two distinct `tide/wt-<uid>` sibling branches, each with >=1 commit (kubectl/git-evidenced).
- [x] Quorum reduce reached converged/Succeeded — NOT Failed/WinnerCarriedNothing.
- [x] SystemExperiment rendered the executor floor template selection arm and dispatched the evaluator
      with real gate-command + sibling-UID env vars (evaluator-Job-spec evidence). The evaluator's OWN
      diff-reading behavior is scoped out of this $0 lap — see limitation note above.
- [x] A floor verdict was produced (`APPROVED`).
- [x] No meaningful billable spend — **$0.00 exactly**, recorded here.
- [x] The cluster was torn down after captures (`kind delete cluster --name tide-test`).

## Deviation: fixture apply-order bug found and fixed

See "Fixture apply — ONE real bug found and fixed (Rule 1)" above. `test/integration/kind/testdata/shadow-pair-task-rung/README.md`
steps 2/3 were swapped in this plan's Task 2 commit to apply `project.yaml` (namespace-creating) before
`per-namespace-resources.yaml` (which targets that namespace) — the plan-rung fixture's own README carries
the identical latent ordering bug, not reproduced live by that fixture's own prior laps because (per its own
apply order) `examples/projects/medium`'s per-namespace-resources.yaml already exists in a shared,
already-namespaced target from a prior lap. This fixture is the first to expose it live.
