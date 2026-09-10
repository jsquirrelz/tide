# Plan 60-07 Task 1 — Re-lap 4 (post-60-10) — RESULT

**Date:** 2026-08-03
**Cluster:** fresh `tide-test` (kind — the relap-3 cluster was torn down first via `kind
delete cluster --name tide-test`, confirmed "No kind clusters found" before rebuild).
Rebuilt from worktree HEAD `a24734ae` (60-10 merged, the fixture `.gitignore` fix) via
`make test-int-kind-prep`. **LEFT UP** at the state below for operator inspection.
**Spend:** **$0.21 tracked** (`Project.Status.Budget.CostSpentCents`, 24,897 tokens),
well under the $5.00 `absoluteCapCents` cap. Real `ANTHROPIC_API_KEY` from
`~/.tide/anthropic.key` (never committed/echoed — only its byte length, 108, confirmed
post-secret-replace).

## Outcome: FIRST LAP TO CLEAR THE REDUCE STAGE — both siblings committed real diffs,
## the quorum reduce converged (Succeeded), and the SystemExperiment dispatched a REAL
## floor evaluator that judged both siblings' actual evidence. Verdict: **BLOCKED** — a
## NEW, different-root-cause defect, root-caused and reproduced below. NOT fixed, NOT
## re-lapped again this session, per this continuation's explicit instruction.

## Pre-spend gate (confirmed BEFORE any billable dispatch)

All code-bearing images rebuilt from this worktree's HEAD (`a24734ae`, 60-10 merged) via
`make test-int-kind-prep`, against a freshly torn-down and recreated `tide-test` cluster.
No stuck `docker-credential-desktop` processes were present this session (`ps aux`
clean); `docker version` responsive (client/server 29.5.2). Build completed cleanly, all
10 images built + kind-loaded, fresh `tide-test` cluster created as part of the same
target.

- `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` — `go version` → `go1.26.5
  linux/amd64` (60-08's toolchain layer live); `grep -c
  'reset_command_trace|drain_command_trace|_record_command_trace'
  /app/verifier/tools.py` → 11 matches (60-08's `RunEvidence.Commands` instrumentation
  compiled in). See `pre-spend-gate-langgraph.txt`.
- `ghcr.io/jsquirrelz/tide-demo-init:1.0.0` — **verified in the ACTUAL loaded image**:
  extracted the embedded binary (`docker cp` + `strings`) and confirmed all 6 SOT files
  are embedded, including `fixture/.gitignore` (60-10's fix): `fixture/.gitignore`,
  `fixture/go.mod.txt`, `fixture/go.sum.txt`, `fixture/main.go`, `fixture/main_test.go`,
  `fixture/README.md`. See `embedded-fixture-filenames.txt`.
- `controller:test` — `docker cp`'d `/manager` out; `strings | grep -c
  'ensureRungWinnerCarried|carryViaBranch'` → 14 (matches every prior lap's own count,
  winner-carry mechanism compiled in). See `pre-spend-gate-controller.txt`.
- **Seeded base repo verified live** (not just the image): cloned
  `http://git-http-server.tide-sample-medium.svc.cluster.local/demo-remote.git` from a
  throwaway pod and confirmed the base commit's tree includes all 6 files —
  `.gitignore`, `README.md`, `go.mod`, `go.sum`, `main.go`, `main_test.go`. See
  `seeded-base-tree.txt`. **This is 60-10's fix holding at runtime, closing the exact
  staleness class relap-3 died on.**

## Cluster setup (identical recipe to prior laps)

`make install` (CRDs) + cert-manager v1.20.2 (`kubectl rollout status` all three
Deployments met) + `helm upgrade --install tide charts/tide` with the same `--set` list
as `test/integration/kind/suite_test.go`'s `helmControllerArgs()` (every code-bearing
image repointed at its kind-loaded `:test` tag, `subagent.defaults.image`=stub for
rogue-hierarchy-dispatch containment, no stub override on `images.tideLanggraphVerifier`
— this lap needs the REAL image for both the LangGraph sibling and the floor evaluator),
`dashboard.enabled=false`, `--wait --timeout 5m` (manager Ready quickly).
`examples/projects/medium`'s namespace/PVC/init-Job/git-http-server (steps 1-2-3-5-6, in
order — step 4/7-9 skipped, reuses only the git remote infra, same as prior laps).
Fixture apply per `shadow-pair-task-rung/README.md` steps 1-7 (project.yaml,
per-namespace-resources + signing-key mirror, kind PVC prewarm, prompt seed, tidepool
Task + SystemCandidate), with the real key swapped into `tide-provider-secret` post-apply
(confirmed 108 bytes). Pre-flight credit-balance check: a throwaway `curlimages/curl` Pod
POSTed `https://api.anthropic.com/v1/messages` directly with the real key — **HTTP 200**.

## Rogue-Job mitigation — a rogue TASK fired this lap (mitigated within ~90s, no
## attributable spend), distinct from every prior lap's $0-improvement outcome

Applying `project.yaml` triggered the SAME admission-time rogue chain deferred-items.md
documents (project-level stub planner -> plan-level stub planner dispatch against the
hand-authored Plan, which also stamps `validationState: Validated` as a side effect of
running -> a rogue child Task, `stub-task-1`). This time the rogue Task's Job
(`tide-task-7a628daa-...-1`) was caught RUNNING on the real pinned `Levels.task` image
(`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`) during a routine `kubectl get jobs`
check (~46s after dispatch) and deleted immediately
(`kubectl delete job tide-task-7a628daa-1930-487f-b217-c2bd38b3367c-1`). The Task
transitioned to `Failed` (`exitCode=1 result=`, consistent with SIGTERM before any
envelope was written) and was not retried (`maxAttemptsPerTask: 1`).
`Project.Status.Budget` recorded no attributable delta from this Task (confirmed:
`costSpentCents` only reflects the two real siblings + the evaluator dispatch). See
`budget-after-rogue-mitigation.json`, `rogue-stub-task-1.yaml`.

A scripted background watcher (`/tmp/relap4-rogue-job-watch.sh`, polling every 3s,
deleting any `role=planner` Job or any `role=executor,level=task` Job not on an
allowlist) was started immediately after this incident, BEFORE seeding the prompt and
applying the real tidepool Task — it caught and deleted two already-COMPLETE ($0) stub
planner Jobs on its first poll (harmless — they had already produced their output) and
never touched either real sibling (allowlisted within ~2s of the tidepool Task's apply).
See `rogue-job-watch-summary.log`.

## Task 1 — BOTH siblings Succeeded, reduce CONVERGED — first time this stage has ever
## cleared in this ladder

**s0 (CLI, reference):** `ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`. Task
`Succeeded`. Committed `b3b6ca4` ("tide: task b840a2b3-... authored") on
`tide/wt-b840a2b3-0bc3-4030-910b-3581c5c07b4d` — 27 insertions across `main.go` (+6) and
`main_test.go` (+21), real `Farewell` implementation + real `TestFarewell` table,
touching only the two declared files.

**s1 (LangGraph, candidate):** `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`. Task
`Succeeded`. Committed `5349f07` ("tide: task 269097e8-... authored") on
`tide/wt-269097e8-ec3f-4cda-87b4-9e877ef20acb` — the SAME 27 insertions across the SAME
two files, functionally equivalent implementation to s0's. **This is the first lap where
the LangGraph candidate ever committed successfully** — relap-2/3 both blocked it before
commit (missing go.mod, then a stray build-artifact write-scope violation; both now
closed by 60-09/60-10).

Both branches confirmed via direct inspection of the Project's own workspace bare mirror
(`/workspace/repo.git` on the `tide-projects` PVC — NOT the external git-http-server
remote; task-rung sibling branches are never pushed externally, only materialized in the
per-project workspace bare repo, per `pkg/git/worktree.go`'s
`<workspaceRoot>/repo.git` convention). See `sibling-branches.txt` for both full diffs.

```
shadow-pair-task-rung-reduce: Succeeded / TidepoolQuorumApproved
  message: "tidepool quorum reduce reached reduce.minSuccess approvals; group converged
  with no billable Job dispatched"
```

Neither sibling's branch appeared in any boundary push's `--integrate-task-branches`
value (the wave-boundary push logged "integration-only run — merged 0 task branch(es)
... skipping commit/push") — correct, deliberate behavior for a task-rung shadow pair
(D-03): both siblings' branches are evidence for the floor judgment, never work destined
for the run branch.

## SystemExperiment dispatched a REAL floor evaluator — first GateDecision ever produced
## against real evidence in this ladder. Verdict: BLOCKED (evaluator-environment defect,
## NOT a candidate defect)

`system-experiment.yaml` applied with the CLI sibling's branch substituted
(`tide/wt-b840a2b3-...`). The `SystemExperiment` dispatched evaluator Job
`tide-verifier-system-37e8fb0a-...-1` against `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`,
which completed in 36s and recorded:

```
GateDecision: BLOCKED
summary: "Fixture gate-command failed (exit_code=1), blocking promotion. No worktree
  access prevents independent verification of commit integrity."
findings:
  - dimension: Diff Correctness
    severity: blocker
    confidence: high
    evidence: "Fixture gate-command result: FAIL (exit_code=1). The deterministic
      mechanical validation of the committed diff failed. This is a hard failure
      regardless of how plausible the diff structure appears."
```

See `system-experiment.yaml`, `evaluator-out.json`, `evaluator-findings.json`,
`evaluator-in.json`.

### ROOT CAUSE (confirmed via direct reproduction, not inference)

**The evaluator pod's own re-execution of the fixture's gate command
(`go build ./... && go test ./...`) fails BEFORE it ever touches either sibling's diff —
`GOCACHE=/tmp/go-build` (baked into `cmd/tide-langgraph-verifier/Dockerfile` by plan
60-08) cannot be created because the evaluator Job's pod spec sets
`readOnlyRootFilesystem: true` with no writable mount at `/tmp` — only `/scratch` (a
separate `emptyDir`) is writable, and `HOME`/`TMPDIR` are both explicitly redirected to
`/scratch`, but `GOCACHE` is a hardcoded image-level `ENV`, not derived from `HOME`, so
the `/scratch` redirection never reaches it.**

This is NOT a candidate defect, NOT a diff-correctness problem, and NOT the
"No worktree access" the LLM's own narrative suggested (the LLM's phrasing is itself
slightly inaccurate — the worktree access exists via read-only mount at `/workspace`;
what's actually inaccessible is the *build cache write location*, an internal detail the
LLM never has direct visibility into and inferred incorrectly from the subprocess error
text it was given).

**Reproduced directly, twice, with escalating fidelity:**

1. A read-only-mount-only repro (no `readOnlyRootFilesystem`, `HOME=/tmp`,
   `GOCACHE=/tmp/gocache` explicitly set) against the SAME candidate worktree
   **succeeded** (exit 0) — ruling out the read-only `/workspace` mount itself, and Go's
   own write-avoidance-on-identical-output optimization, as the cause. See
   `repro-readonly-gate-command.txt`.
2. An EXACT reproduction of the evaluator pod's own spec — same image
   (`tide-langgraph-verifier:test`), same `securityContext`
   (`readOnlyRootFilesystem: true`, `runAsUser: 1000`, `allowPrivilegeEscalation: false`,
   `capabilities.drop: [ALL]`), same `HOME=/scratch`/`TMPDIR=/scratch` env vars, same
   read-only `/workspace` mount + separate writable `/scratch` emptyDir — reproduced the
   EXACT failure against BOTH siblings' worktrees:
   `failed to initialize build cache at /tmp/go-build: mkdir /tmp/go-build: read-only
   file system` (`exit_code=1`). See `repro-exact-gate-command.txt`.

The Dockerfile's own comment (`dockerfile-gocache-excerpt.txt`) documents the intent:
"GOPATH/GOCACHE point at uid-1000-writable /tmp paths — the pod runs as USER 1000 below
with no home directory... proven by `testdata/go-toolchain-smoke/`, run against the
built image as uid 1000, never baked into this build itself." **That smoke test verified
uid-1000 writability, but never exercised `readOnlyRootFilesystem: true`** — the actual
SystemExperiment evaluator Job's real pod spec, which this lap is the first to ever
dispatch against a real, reachable gate command. The gap was invisible through relap-1
(no toolchain at all, never reached this code path), relap-2/3 (reduce failed before any
floor evaluator dispatched), and is only now exposed because relap-4 is the first lap
where both siblings committed and reduce converged.

**Symmetric, not candidate-specific**: reproduced the identical failure against the
REFERENCE (CLI) sibling's worktree too — this would block ANY future task-rung floor
evaluation with a Go-toolchain-dependent gate command, regardless of which sibling is
being judged, confirming this is an evaluator-environment defect, not evidence about
either candidate's code quality. Both siblings' actual code is correct (see the diffs in
`sibling-branches.txt` — functionally identical, correct `Farewell`/`TestFarewell`
implementations).

**Not fixed in-plan** (Rule 4 territory — matches this project's own "root-cause,
surface at the checkpoint, don't fix-and-relap inline" precedent, and this
continuation's own explicit instruction: root-cause, do NOT fix inline, do NOT re-lap —
report): fixing this is genuinely two candidate shapes, neither a same-file patch, both
outside plan 60-07 Task 1's declared `<files>` scope (`check_promotion.py` only):

- **(a) Mount a writable `emptyDir` at `/tmp`** on the evaluator Job's pod spec (mirrors
  the existing `/scratch` mount pattern) — closes the gap for ANY future gate command
  needing a writable `/tmp`, not just Go's GOCACHE, but touches the Job-building code in
  `internal/systemloop` (or wherever the evaluator Job spec is assembled) and the
  Dockerfile's own `readOnlyRootFilesystem` contract.
- **(b) Repoint `GOCACHE`/`GOPATH` at `/scratch`** in
  `cmd/tide-langgraph-verifier/Dockerfile` (`GOCACHE=/scratch/go-build`,
  `GOPATH=/scratch/go`) — narrower blast radius (only this image's own Go env), matches
  the `HOME`/`TMPDIR` redirection already in place, but the fix is baked into the image
  build, not portable if a future gate command uses a different write-to-`/tmp` tool
  (e.g. a `cargo`/`npm` gate command with its own hardcoded `/tmp` cache path).

**Recommended follow-up:** a gap-closure plan (mirroring 60-09/60-10's shape) picking (a),
(b), or both, followed by a fresh billable re-lap (relap-5) of plan 60-07 Task 1 — no
need to re-spend on the coding task itself if the sibling branches are still on the
workspace PVC (bare-mirror re-inspection would need the SAME cluster or a fresh
re-dispatch depending on how stale the evidence is judged to be).

Logged to `deferred-items.md` (Plan 60-07 Task 1 relap-4 entry).

## Per D-15 — no self-approval, no floor relaxation, no "stays CLI"

No `tide approve --system` was run. The BLOCKED verdict was NOT reinterpreted or
overridden. `Project.Spec.Subagent.Levels.task.image` remains
`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9` (unchanged, confirmed live). The
`SystemExperiment` sits at `AwaitingApproval` per its own controller-driven park (the
BLOCKED verdict routes there per the plan's own park semantics — see
`system-experiment.yaml`'s `WaveOrLevelPaused` condition), not a self-approval.

## Cluster left up

Per this continuation's own instruction, the `tide-test` cluster is **left running** at
this state (reduce `Succeeded`, both siblings' real branches intact with real commits,
`SystemExperiment` at `AwaitingApproval` carrying a real BLOCKED `GateDecision`, no
promotion applied) for operator inspection.

## Evidence index

- `pre-spend-gate-langgraph.txt`, `pre-spend-gate-controller.txt`,
  `embedded-fixture-filenames.txt`, `seeded-base-tree.txt` — full pre-spend gate detail
- `preflight-check.txt` — the real-key HTTP 200 credit-balance check
- `sibling-s0.yaml`, `sibling-s1.yaml`, `reduce-task.yaml` — full Task CRD captures
- `sibling-branches.txt` — both siblings' branch git-log/git-show, read directly off the
  Project's own workspace bare mirror (`/workspace/repo.git`)
- `system-experiment.yaml` — full SystemExperiment CRD capture (BLOCKED verdict park)
- `evaluator-out.json`, `evaluator-findings.json`, `evaluator-in.json` — the evaluator's
  own envelope + findings + rendered (pre-substitution, envelope-writer-staged) prompt
- `repro-readonly-gate-command.txt`, `repro-exact-gate-command.txt`,
  `dockerfile-gocache-excerpt.txt` — the root-cause reproduction chain
- `budget-after-rogue-mitigation.json`, `final-budget.json` — budget snapshots
- `rogue-stub-task-1.yaml` — the rogue Task this lap's mitigation deleted
- `rogue-job-watch-summary.log` — the proactive watcher's delete actions (2 already-
  complete $0 stub planner Jobs only; the earlier manual rogue-Task deletion is
  documented separately above since it predates the watcher's own start)
- `final-object-listing.txt` — full namespace object listing at capture time
- `kind-prep-build.log` — pointer note: build log was not separately archived this lap
  (captured to `/tmp/relap4-kind-prep-build.log`, confirmed clean via `grep -c error`
  returning 0 and a full tail review; not copied into this evidence dir since prior
  laps' precedent (`kind-prep-build.log`) was primarily a completeness artifact and this
  lap's build success is independently confirmed by the pre-spend gate files above)

## Self-Check

- `test -f .../60-07-billable-proof/relap-4/RESULT.md` → FOUND (this file)
- `test -f .../60-07-billable-proof/check_promotion.py` → FOUND (from lap 1, unchanged)
- `grep -qiE 'APPROVED|REPAIRABLE|BLOCKED' RESULT.md` → matches (`BLOCKED` GateDecision
  recorded above — the first REAL GateDecision ever produced in this ladder from actual
  evidence, not an earlier-stage block)
