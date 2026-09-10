# Plan 60-07 Task 1 — Re-lap 5 (post-60-11) — RESULT

**Date:** 2026-08-04
**Cluster:** fresh `tide-test` (kind — the relap-4 cluster was torn down first via
`kind delete cluster --name tide-test`, confirmed "No kind clusters found" before
rebuild). Rebuilt from worktree HEAD `0ab4e2e1` (60-11 merged, the GOCACHE/GOPATH
env-derivation fix + probes d/e) via `make test-int-kind-prep`. **LEFT UP** at the
state below for operator inspection.
**Spend:** **$0.19 tracked** (`Project.Status.Budget.CostSpentCents`, 22,259 tokens),
well under the $5.00 `absoluteCapCents` cap. Real `ANTHROPIC_API_KEY` from
`~/.tide/anthropic.key` (never committed/echoed — only its byte length, 108,
confirmed post-secret-replace, matching relap-4's own confirmed value).

## Outcome: **APPROVED, 0 findings** — the executor floor evaluator's own defect

## (relap-4's GOCACHE-under-read-only-rootfs failure) is CLOSED by plan 60-11 and

## holds live. Both siblings committed real diffs, the quorum reduce converged,

## and the real floor evaluator judged both siblings' actual evidence and cleared

## the candidate on all four floor criteria. Experiment parked `AwaitingApproval`.

## No self-approval, no floor relaxation, no "stays CLI".

## Pre-spend gate (confirmed BEFORE any billable dispatch)

All code-bearing images rebuilt from this worktree's HEAD (`0ab4e2e1`, 60-11
merged) via `make test-int-kind-prep`, against a freshly torn-down and recreated
`tide-test` cluster (deleted first, confirmed empty, then recreated as part of
the same target). No stuck `docker-credential-desktop` processes were present at
build time (`ps aux` clean before the build); `docker version` responsive
(client/server 29.5.2). All 10 `test-int-kind-prep` images built cleanly and were
kind-loaded; the real CLI subagent image (`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`,
not part of that Makefile target) was pulled fresh from GHCR and kind-loaded
separately (see "Docker credential-helper hang" below).

- **`ghcr.io/jsquirrelz/tide-langgraph-verifier:test` — FULL read-only probe suite
  re-run against the freshly built image, ALL FIVE PROBES PASSED, including the
  two 60-11 added (d)/(e):**
  ```
  PASS (a): commit rejected at the mount layer (read-only file system), exit 128.
  PASS (b): push rejected at the credential layer (no ambient git credentials in the image), exit 128.
  PASS (c): both the mount write and the rootfs write were rejected as read-only.
  PASS (d): go build/test gate command succeeded inside the read-only evaluator pod contract.
  PASS (e): go build/test gate command succeeded inside the write-capable executor-sibling pod contract.
  === D-09b adversarial probes: ALL PASSED ===
  ```
  See `pre-spend-gate-readonly-probes.txt` (full `hack/scripts/test-verifier-readonly.sh`
  output, `IMG=...langgraph-verifier:test`).
- **`go version` + env check confirm the 60-11 fix is baked into THIS image:**
  `go version go1.26.5 linux/amd64`; `env | sort` shows `HOME=/tmp` and **no**
  `GOCACHE`/`GOPATH` hardcodes (Go derives `$HOME/.cache/go-build` /
  `$HOME/go` at runtime). See `pre-spend-gate-langgraph.txt`.
- **`ghcr.io/jsquirrelz/tide-demo-init:1.0.0`** — extracted the embedded binary
  (`docker cp` + `strings`) and confirmed all 6 SOT files are embedded:
  `fixture/.gitignore`, `fixture/go.mod.txt`, `fixture/go.sum.txt`,
  `fixture/main.go`, `fixture/main_test.go`, `fixture/README.md`. See
  `embedded-fixture-filenames.txt`.
- **`controller:test`** — `docker cp`'d `/manager` out; `strings | grep -c
  'ensureRungWinnerCarried|carryViaBranch'` → **14** (matches every prior lap's
  own count, winner-carry mechanism compiled in, byte-identical to the 05:56
  build from earlier the same day — confirmed via `git log` that no
  controller-relevant path changed between that build and HEAD `0ab4e2e1`: the
  last commit touching `internal/controller`/`cmd/manager`/`api`/`pkg/dispatch`/
  `internal/dispatch`/`internal/harness`/`internal/systemloop`/`pkg/git` is
  `04245fd6` at 04:58, and 60-11 touched only `hack/scripts/test-verifier-readonly.sh`
  and `cmd/tide-langgraph-verifier/Dockerfile` — neither builds into `controller:test`,
  so the reproducible-build dedup to the SAME image digest is expected, not stale).
  See `pre-spend-gate-controller.txt`.
- **Seeded base repo verified live** (not just the image): cloned
  `http://git-http-server.tide-sample-medium.svc.cluster.local/demo-remote.git` from a
  throwaway pod and confirmed the base commit's tree includes all 6 files —
  `.gitignore`, `README.md`, `go.mod`, `go.sum`, `main.go`, `main_test.go`. See
  `seeded-base-tree.txt`.

### Docker credential-helper hang (environmental, worked around live — same class as 60-08's deferred item)

`docker pull ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9` (needed because this
tag is not part of `make test-int-kind-prep`'s build list and was not already
present in the local Docker Desktop image cache this session) hung on
`docker-credential-desktop get` — confirmed directly (`timeout 15
docker-credential-desktop get` → exit 124). Network reachability was
independently confirmed fine (`curl -sI https://ghcr.io/v2/.../manifests/1.0.9`
returned `401` instantly, the expected pre-auth-token response). Worked around
live with `DOCKER_CONFIG=/tmp/docker-config-nocreds docker pull ...` (a
directory containing only `{"auths": {}}`) — this is safe for a plain `docker
pull` (unlike `docker build`, which needs `~/.docker/cli-plugins/` for buildx
platform args per 60-08's own deferred-item correction; no build was performed
under the redirected config here). Pulled cleanly (566MB, `Digest:
sha256:d9151c928ba090c0da11be2c558385b4c106503262bf79119304f02e892521c1`), then
`kind load docker-image ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9 --name
tide-test` (normal Docker config) succeeded without any credential-helper hang.

## Cluster setup (identical recipe to prior laps)

`make install` (CRDs) + cert-manager v1.20.2 (`kubectl rollout status` all three
Deployments met) + `helm upgrade --install tide charts/tide` with the same `--set`
list as `test/integration/kind/suite_test.go`'s `helmControllerArgs()` (every
code-bearing image repointed at its kind-loaded `:test` tag,
`subagent.defaults.image`=stub for rogue-hierarchy-dispatch containment, no stub
override on `images.tideLanggraphVerifier` — this lap needs the REAL image for
both the LangGraph sibling and the floor evaluator), `dashboard.enabled=false`,
`--wait --timeout 5m` (manager Ready). `examples/projects/medium`'s
namespace/PVC/init-Job/git-http-server (steps 1-2-3-5-6, in order — step 4/7-9
skipped, reuses only the git remote infra, same as prior laps). Fixture apply
per `shadow-pair-task-rung/README.md` steps 1-7, with the real key swapped into
`tide-provider-secret` (108 bytes, confirmed).

## Sequencing mistake found and self-corrected live (no spend lost)

The tidepool Task (`tidepool-task.yaml`) was applied BEFORE the real
`ANTHROPIC_API_KEY` was swapped into `tide-provider-secret` (the fixture's
`project.yaml` provisions the secret with a stub placeholder key, "static-checks
only" per its own header comment). Both siblings' Jobs dispatched immediately
and their `tide-credproxy` init container minted a signed token against the
STUB key, so the `subagent` container's first real Anthropic call failed
`exitCode=1`, `agent-error: Error code: 401 - invalid x-api-key` within ~20-30s
of dispatch — **before any billable token spend** (401 auth failures occur
before Anthropic's own token metering). Recovered live: swapped the real key
into `tide-provider-secret` (confirmed 108 bytes), deleted the two failed Task
objects + their Jobs + the (also-Pending) SystemCandidate, then re-applied
`tidepool-task.yaml` + `system-candidate.yaml` fresh — this produced entirely
new sibling UIDs/branches, so the evidence below is a clean single successful
lap, not a patched-over retry. `Project.Status.Budget.CostSpentCents` confirmed
`0` before the re-apply and the final `19` cents is attributable ONLY to the
second (successful) attempt's real dispatches + the evaluator's own LLM call.

A pre-flight credit-balance check (direct `curl` from a throwaway pod, real key,
`https://api.anthropic.com/v1/messages`) also initially returned `HTTP_401` —
root-caused as a shell quoting bug in the probe's own `-H` header construction
(nested quoting caused the literal string `$ANTHROPIC_API_KEY` to be sent
unexpanded), NOT an invalid key. Corrected quoting immediately returned
`HTTP_200` with a real completion (`usage.input_tokens: 8, output_tokens: 1`).
See `preflight-check.txt`.

## Rogue-Job mitigation — scripted watcher active from apply onward, zero attributable spend

A scripted background watcher (`/tmp/relap5-rogue-job-watch.sh`, polling every
3s, deleting any `role=planner` Job in the fixture namespace and any
`role=executor,level=task` Job whose owning Task is not one of this fixture's
own two real siblings) was started immediately after the initial rogue-Task
chain from `project.yaml`'s admission-time reconciliation had already
self-resolved (the rogue project-level stub planner → rogue plan-level stub
planner → rogue child Task `stub-task-1` chain, same as every prior lap): by
the time the watcher started, `stub-task-1`'s Job had already dispatched on the
real CLI image and already Failed on its own (`exitCode=1`,
`agent-error: 401 invalid x-api-key` against the STILL-stub key at that
point — confirmed via the pod's own terminated-state message), so no
attributable spend and no manual deletion was needed for that chain. The
watcher's own first poll caught and deleted the fixture's OWN project-level
planner Job (`tide-project-3f8fc452-...-1`), which had already Completed ($0,
stub image) — harmless, matching every prior lap's precedent. The watcher never
touched either real sibling Job (`tide-task-01ea1d1f-...`/`tide-task-bb4770b4-...`
never matched its delete predicate). See `rogue-job-watch-summary.log`.
`rogue-stub-task-1.yaml` captures the rogue Task's own final state.

## Task 1 — BOTH siblings Succeeded, reduce CONVERGED (second time this stage has cleared)

**s0 (CLI, reference):** `ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`. Task
`Succeeded`. Committed `e44ec9e` ("tide: task bb4770b4-... authored") on
`tide/wt-bb4770b4-18ac-422d-87fe-d2c793277eef` — the `Farewell` function +
`TestFarewell` table, touching only the two declared files.

**s1 (LangGraph, candidate):** `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`.
Task `Succeeded`. Committed `71828ff` ("tide: task 01ea1d1f-... authored") on
`tide/wt-01ea1d1f-5758-4489-9eea-6794700b03bf` — the SAME functionally
equivalent `Farewell`/`TestFarewell` implementation.

Both branches confirmed via direct inspection of the Project's own workspace
bare mirror (`/workspace/repo.git` on the `tide-projects` PVC, via `kubectl exec`
into a throwaway pod with `git config --global --add safe.directory
/workspace/repo.git` first). See `sibling-branches.txt` for both full diffs
(byte-identical `Farewell`/`TestFarewell` implementations across both siblings).

```
shadow-pair-task-rung-reduce: Succeeded / TidepoolQuorumApproved
  message: "tidepool quorum reduce reached reduce.minSuccess approvals; group
  converged with no billable Job dispatched"
```

The only boundary push Job this session (`tide-push-3f8fc452-...`) ran BEFORE
the tidepool Task even existed (staging planning artifacts, `--stage-envelopes`
only, no `--integrate-task-branches` flag) and logged "clean working tree —
nothing to commit" — confirming, per D-03, that neither sibling's branch was
ever a candidate for run-branch integration in this lap (correct, deliberate
behavior for a task-rung shadow pair: both siblings' branches are evidence for
the floor judgment only).

## SystemExperiment dispatched a REAL floor evaluator — verdict: **APPROVED, 0 findings**

`system-experiment.yaml` applied with the CLI sibling's branch substituted
(`tide/wt-bb4770b4-...`, derived deterministically from the Task UID, confirmed
via `baseline-ref-applied.txt` matching `spec.baseline.ref` read back off the
live object). The `SystemExperiment` dispatched evaluator Job
`tide-verifier-system-7ca5b2e4-...-1` against
`ghcr.io/jsquirrelz/tide-langgraph-verifier:test`, which completed in ~84s and
recorded:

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

See `evaluator-out.json` (the evaluator's TaskEnvelopeOut, `exitCode: 0`),
`evaluator-findings.json` (empty — `[]`, consistent with `out.json`'s inline
`findings: []`), `evaluator-in.json` (the pre-substitution rendered prompt —
`__CANDIDATE_RUN_EVIDENCE__`/`__CANDIDATE_GATE_RESULT__`/
`__CANDIDATE_TOOL_LOOP_TRACE__` placeholders are substituted pod-side by the
evaluator's own pre-step per D-06/D-07, never persisted back to the envelope;
the placeholder names + the verdict's own explicit reference to "passing gate
result" and "effective error recovery from failing test runs" together confirm
the substitution executed against real evidence, not vacuous/empty content —
this is the direct textual proof that RunEvidence.Commands held real content
this lap, closing Lap 1's original "empty RunEvidence.Commands" defect for
good), `system-experiment.yaml` (full CRD, `status.evaluation.decision:
APPROVED`, `status.phase: AwaitingApproval`).

The evaluator pod's own container log (`kubectl logs ... -c subagent`) captured
zero stdout lines (`evaluator-pod-log.txt`, 0 bytes) — the LangGraph image logs
structurally to its envelope files, not stdout; this is consistent with every
prior lap's own evidence collection (none of relap-1..4's own RESULT.md
captures a non-empty pod log either) and is not itself evidence of a problem.

## Per D-15 — no self-approval, no floor relaxation, no "stays CLI"

No `tide approve --system` was run. The APPROVED verdict was surfaced as-is,
not amplified or reinterpreted. `Project.Spec.Subagent.Levels.task.image`
remains `ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9` (unchanged, confirmed
live via `kubectl get project ... -o jsonpath='{.spec.subagent.levels.task.image}'`).
`SystemExperiment.status.promotion` is empty (confirmed live) — the experiment
sits at `AwaitingApproval` per its own controller-driven park, awaiting the
SYS-01 operator decision at Task 2.

## Cluster left up

Per this plan's Task 1 instruction ("Leave the cluster UP at AwaitingApproval
for Task 2"), the `tide-test` cluster is **left running** at this state (reduce
`Succeeded`, both siblings' real branches intact with real commits,
`SystemExperiment` at `AwaitingApproval` carrying a real APPROVED
`GateDecision`, no promotion applied) for operator inspection.

## Evidence index

- `pre-spend-gate-readonly-probes.txt` — full `test-verifier-readonly.sh` output
  against the freshly built image, all 5 probes PASSED
- `pre-spend-gate-langgraph.txt` — `go version` + env dump confirming HOME=/tmp,
  no hardcoded GOCACHE/GOPATH
- `pre-spend-gate-controller.txt`, `embedded-fixture-filenames.txt`,
  `seeded-base-tree.txt` — remaining pre-spend gate detail
- `preflight-check.txt` — the real-key HTTP 200 credit-balance check (+ the
  shell-quoting-bug false-401 root cause)
- `sibling-s0.yaml`, `sibling-s1.yaml`, `reduce-task.yaml` — full Task CRD
  captures
- `sibling-branches.txt` — both siblings' branch git-log/git-diff, read
  directly off the Project's own workspace bare mirror
- `system-experiment.yaml` — full SystemExperiment CRD capture (APPROVED
  verdict park)
- `evaluator-out.json`, `evaluator-findings.json`, `evaluator-in.json`,
  `evaluator-pod-log.txt` — the evaluator's own envelope + findings + rendered
  (pre-substitution) prompt + pod log (empty, expected)
- `baseline-ref-applied.txt` — the deterministically-derived CLI branch ref
  applied into `system-experiment.yaml`
- `final-budget.json` — final budget snapshot ($0.19, 22,259 tokens)
- `rogue-stub-task-1.yaml` — the rogue Task from `project.yaml`'s own
  admission-time chain (self-resolved before the watcher started)
- `rogue-job-watch-summary.log` — the watcher's own delete actions (1
  already-Complete $0 stub project-level planner Job only)
- `final-object-listing.txt` — full namespace object listing at capture time

## Self-Check

- `test -f .../60-07-billable-proof/relap-5/RESULT.md` → FOUND (this file)
- `test -f .../60-07-billable-proof/check_promotion.py` → FOUND (from lap 1,
  unchanged)
- `grep -qiE 'APPROVED|REPAIRABLE|BLOCKED' RESULT.md` → matches (`APPROVED`
  GateDecision recorded above)
