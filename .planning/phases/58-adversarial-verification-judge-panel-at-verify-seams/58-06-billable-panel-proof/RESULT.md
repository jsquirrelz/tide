# Plan 58-06 Task 2 — live billable K=3 panel proof — RESULT

## Outcome: BLOCKED — a real product defect prevented the Task from ever reaching Verifying

The live run never got far enough to dispatch the K=3 verifier panel. A genuine, live,
reproducible controller defect (`internal/dispatch/podjob/backend.go`
`PodStatusEnvelopeReader.ReadOut`, detailed below) clobbered a genuinely successful
retry attempt with a stale prior attempt's failure envelope, leaving the Task
permanently `Failed` before it could reach the verify seam this plan exists to prove.
**No operator approval is recorded here** — this run does not clear the plan's
must_haves; per the resume instructions this is captured as evidence and returned to
the orchestrator for a fix-shape decision, not fixed in place from this continuation.

## Environment

- Cluster: `tide-test` (kind v0.31, `kindest/node:v1.33.7`) — fresh throwaway cluster,
  created and torn down within this run (no kind cluster was up beforehand: `kind get
  clusters` → "No kind clusters found").
- HEAD: `114b6da3` ("chore: merge executor worktree").
- Images rebuilt from HEAD and confirmed **byte-identical** to the last-built local
  images (zero code drift since the prior lap): `controller:test` (`93fe5b5a70c8`),
  `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` (`ae35e8963c05`),
  `ghcr.io/jsquirrelz/tide-credproxy:test` (`584649031b84`),
  `ghcr.io/jsquirrelz/tide-reporter:test` (`4dc6203bc863`),
  `ghcr.io/jsquirrelz/tide-import:test` (`9e012e8c23af`),
  `ghcr.io/jsquirrelz/tide-push:test` (`d2c801d95baa`),
  `ghcr.io/jsquirrelz/tide-demo-init:1.0.0` (`bc9b0e9191f8`),
  `ghcr.io/jsquirrelz/tide-git-http-server:1.0.0` (`4713a41c9df8`).
  `ghcr.io/jsquirrelz/tide-claude-subagent:test` rebuilt to a new digest
  (`dc699db37cc7`, was `0c66e7f5c46b`) — non-source layers only (`npm install -g
  @anthropic-ai/claude-code@2.1.142` / apt update are not content-pinned in this
  Dockerfile; go source unchanged). All 9 images confirmed present on the kind node
  via `crictl images` before any apply (Observe First — a backgrounded `kind load` of
  the two large images did not confirm on first attempt; both were confirmed present
  via `crictl images` before proceeding, per the 57.1-08 lesson).
- Pre-flight: real key (`~/.tide/anthropic.key`) confirmed live against
  `https://api.anthropic.com/v1/messages` → **HTTP 200** before any cluster spend (no
  credit-balance gate, unlike 57.1-08's first attempt).
- cert-manager v1.20.2 installed (chart's webhook/serving-cert templates are
  unconditional); 8 CRDs applied from `config/crd/bases/`.

## Helm install — K=3 panel config confirmed live

```
helm upgrade --install tide charts/tide -n tide-system --create-namespace \
  --set controllerManager.manager.image.repository=controller \
  --set controllerManager.manager.image.tag=test \
  --set controllerManager.manager.image.pullPolicy=IfNotPresent \
  --set images.claudeSubagent.tag=test \
  --set images.credProxy.tag=test \
  --set images.tideReporter.tag=test \
  --set images.tideImport.tag=test \
  --set images.tideLanggraphVerifier.tag=test \
  --set images.tidePush.tag=test \
  --set subagent.defaults.image=ghcr.io/jsquirrelz/tide-claude-subagent:test \
  --set subagent.verify.model=claude-sonnet-4-6 \
  --set-json subagent.verify.levels.task='{"enabled":true,"maxIterations":3,"onExhaustion":"requireApproval","panel":{"k":3,"seats":[...3 distinct lenses...],"reduce":{"strategy":"dominance","minSuccess":3}}}' \
  --set workspaces.pvc.accessModes='{ReadWriteOnce}' --set dashboard.enabled=false --wait --timeout 5m
```

`STATUS: deployed` (release "tide" did not exist, revision 1), clean first pass.
Confirmed live off the deployed manager's own `--verify-levels-json` arg (not
asserted from the helm values alone):

```
"task":{"enabled":true,"maxIterations":3,"onExhaustion":"requireApproval","panel":{"k":3,"reduce":{"minSuccess":3,"strategy":"dominance"},"seats":[{"lens":"security-focused — ..."},{"lens":"spec-fidelity — ..."},{"lens":"adversarial — ..."}]}}
```

K=3, three distinct lenses, `dominance` reduce, `minSuccess=3` — all landed exactly as
authored. `TIDE_VERIFIER_MODEL=claude-sonnet-4-6`,
`TIDE_VERIFIER_IMAGE=ghcr.io/jsquirrelz/tide-langgraph-verifier:test` confirmed on the
manager Deployment's own env.

## Fixture apply — 9-step order, as documented in `namespace.yaml`'s header

All 9 steps executed exactly as documented (namespace, demo-remote PVC, demo-remote
init Job, git-http-server, per-namespace-resources + PVC warmup, signing-key mirror,
real `tide-secrets` credential — key never echoed to any log or artifact,
`hierarchy.yaml`, prompt seed via `PROJECT_UID` substitution, `ValidationState:
Validated` stamp). All 9 steps succeeded on the first pass.

## The blocking defect

### Timeline

1. **T+0s** — `hierarchy.yaml` applied. Project reaches `Running`. Per the project
   rung's own already-documented "distinct surface" (57.1-04/06/07/08's own finding):
   a project-level planner Job (`tide-project-<UID>-1`) dispatches **unconditionally**
   once `Status.Phase==Running`, resolving through the level-offset `Levels.milestone`
   slot to `subagent.defaults.image` — **which this fixture sets to the REAL
   `claude-subagent:test` image**, unlike every prior mechanics-only lap (58-05 ran
   this same rogue dispatch on the zero-cost stub). `Project.Spec.OutcomePrompt` is
   unset (`omitempty`, no CRD-level required-field guard) — the rogue dispatch runs
   with an **empty** outcome prompt.
2. **T+5s** — Before this fixture's own executor prompt was seeded (step 8, not yet
   run) and before `ValidationState=Validated` was stamped (step 9, not yet run), the
   Task's own executor Job **also dispatched immediately** (`tide-task-<UID>-1`) —
   contradicting `hierarchy.yaml`'s own documented invariant ("reconcileWaveMaterialization
   … refuses to run until Plan.Status.ValidationState=='Validated'"). It failed fast
   (`exitCode=1`, `EnsureWorktree: bare repo at /workspace/repo.git missing — Project
   clone must complete first`) — **zero real spend** (`inputTokens:0, outputTokens:0,
   estimatedCostCents:0`, confirmed from the pod's own termination message). This
   premature-dispatch path is a separate, real observation (see Anomalies) but caused
   no cost and is not this report's primary finding.
3. **T+87s** — The rogue project-level planner Job completes: **real spend, 49 cents,
   11707 tokens** (`Project.Status.Budget.costSpentCents: 49`). It produced no new
   Milestone/Phase/Plan/Task children (only the fixture's own hand-authored Milestone
   exists) — no hierarchy cascade — but its own envelope has no valid `*.md` under
   `/workspace/envelopes/<project-uid>` (consistent with an empty-outcome-prompt
   dispatch), which subsequently makes the project's own boundary push fail
   repeatedly (`"tide-push: stage-envelopes: no *.md under
   /workspace/envelopes/<uid> (a planner-completed level must have at least one)"`,
   `lastError: "artifact-stage-failed"`, exhausted 5/5 attempts) — a secondary,
   likely-fixture-design consequence, not investigated further (see Anomalies).
4. **T+~5m50s** — Prompt seeded (step 8), `ValidationState=Validated` stamped (step
   9). The Task's own attempt-1 (Failed, zero-cost) is still sitting within its
   `ttlSecondsAfterFinished` GC window.
5. **`tide resume verify-panel-fixture-project -n tide-verify-panel-fixture
   --retry-failed`** run (the CLI-sanctioned recovery path for a `Failed` Task
   condition — confirmed via `handleFailedTerminal`: a `Failed` Task phase is a true
   terminal short-circuit with no automatic retry; recovery requires this explicit
   command). Task reset for re-dispatch; a new Job `tide-task-<UID>-2` (attempt 2)
   dispatched, this time against the now-cloned worktree.
6. **Attempt 2 (Job `-2`) runs the REAL work and genuinely SUCCEEDS**: all 3
   containers (`envelope-writer`, `tide-credproxy`, `subagent`) exit `0`; Pod
   `status.phase: Succeeded`; Job `status: {"succeeded":1,"completionTime":
   "2026-08-01T20:32:28Z", ...Complete}`. The subagent's own termination message
   (read directly off the Pod, bypassing the controller):

   ```json
   {"exitCode":0,"reason":"","usage":{"inputTokens":17761,"outputTokens":17721,
   "estimatedCostCents":22,"cacheSavingsCents":70,"iterations":0,
   "cacheReadTokens":785986,"cacheCreationTokens":23843},
   "headSHA":"8e0d52a17e9bf5371542a0196458bd52b0f082a9","childCount":0,
   "terminalReason":"completed","changedFileCount":1}
   ```

   A real commit (`headSHA` present), `changedFileCount:1`, real cost 22 cents, real
   token usage — the executor genuinely wrote the `Shout` function and committed it.

7. **T+~4m1s after dispatch (~20:32:29Z, 1 second after Job-2's own
   `completionTime`)** — the controller processes the Task's completion and patches
   `Task.Status.Phase = Failed` with:

   ```
   reason: NonZeroExitCode
   message: 'Task failed: exitCode=1 result='
   ```

   **This is byte-for-byte attempt-1's own stale envelope content** (`exitCode:1`, no
   `"result"` field → empty string), **not attempt-2's** (`exitCode:0`). The
   controller overwrote a genuinely successful retry with a stale prior-attempt
   failure. `Task.Status.Attempt` correctly reads `2` (the dispatch bookkeeping is
   fine); only the **completion-envelope selection** is wrong.

### Root cause (confirmed by reading the source, not inferred)

`internal/dispatch/podjob/backend.go:157-208`,
`(*PodStatusEnvelopeReader).ReadOut`:

```go
func (r *PodStatusEnvelopeReader) ReadOut(ctx context.Context, projectUID, taskUID string) (pkgdispatch.EnvelopeOut, error) {
	var pods corev1.PodList
	if r.Client != nil {
		if err := r.Client.List(ctx, &pods, client.MatchingLabels{"tideproject.k8s/task-uid": taskUID}); err != nil {
			...
		}
		for _, pod := range pods.Items {
			if pod.Labels["tideproject.k8s/role"] == string(JobKindVerifier) {
				continue
			}
			for _, status := range pod.Status.ContainerStatuses {
				if status.Name != ContainerNameSubagent || status.State.Terminated == nil {
					continue
				}
				... unmarshal msg, return out, nil  // returns the FIRST matching pod
			}
		}
	}
	...
}
```

`ReadOut` lists **every pod matching `tideproject.k8s/task-uid=<UID>`** — with no
scoping to the *current attempt's* Job name, and no ordering/tiebreak by attempt or
creation time — then returns the termination message of the **first** pod in
`pods.Items` whose subagent container has terminated with a non-empty message. Pod
list ordering from the K8s API/client cache is not attempt-ordered. When a prior
attempt's Pod has not yet been garbage-collected (`ttlSecondsAfterFinished: 600` on
every Task executor Job — a full 10-minute window, not a rare race), **two terminated
pods for the same task-uid coexist**, and `ReadOut` can non-deterministically return
either one's envelope — exactly what happened here (attempt-1's Pod was still present
when attempt-2 completed; `ReadOut` returned attempt-1's).

Contrast with the sibling reader **`ReadVerifierOut`** (same file, lines ~210-250+),
whose own doc comment explicitly names and solves this exact class of problem:

> "Selection: pods labeled with the task-uid AND role=verifier; among them the
> **HIGHEST attempt label wins** (repair loops leave one terminated verifier pod per
> attempt)."

`ReadVerifierOut` was deliberately hardened against multi-attempt-pod coexistence;
`ReadOut` — the executor/planner reader, used at every single Task/Project/Milestone/
Phase/Plan completion in the codebase — was not. This is a **pre-existing, general
correctness defect** in the executor completion path, not something introduced by
this plan's panel changes (58-01/58-03/58-04 never touch `backend.go`). It is,
however, a **direct blocker** for this plan's live proof: the Task can never reach
`Verifying` (and thus never dispatch the K=3 panel this plan exists to prove) whenever
a retry's completion races a still-TTL'd prior attempt's pod — which is the normal,
expected shape of any retried Task, not an edge case.

### Secondary correctness consequence: budget under-count

`Project.Status.Budget.costSpentCents` reads `49` at the end of this run — only the
rogue project-level planner's own spend. Attempt-2's real, confirmed 22-cent /
17721-output-token spend was **never rolled up**, because `handleJobCompletion`'s
`budget.RollUpUsage(ctx, r.Client, project, out.Usage)` call receives the SAME stale
`out` (attempt-1's `estimatedCostCents:0`) that fed the erroneous `Failed` patch. A
real, settled API call's cost silently failed to count against
`AbsoluteCapCents` — the exact enforcement surface T-58-07 exists to protect. This is
a second observable symptom of the same root cause, not a separate defect.

## What was proven (partial) and what was not

**Proven live:**
- The K=3 panel's config resolution chain, end-to-end from `--set-json` through the
  manager's own `--verify-levels-json` arg, landed exactly as authored: k=3, 3
  distinct lenses, `dominance` reduce, `minSuccess=3` (chart → dispatch config
  resolution, independently of the panel actually firing).
- The real executor path (haiku-tier `claude-subagent:test`) genuinely authored and
  committed the requested change against the real in-cluster git remote, at real,
  small cost (22 cents, `changedFileCount:1`, real `headSHA`).
- The fixture's budget cap (T-58-07) comfortably absorbed both the rogue project
  dispatch's real spend (49 cents) and the intended Task's real spend (22 cents,
  albeit unrecorded) — nowhere close to the 600-cent cap, so a budget-related false
  negative was not in play here.

**NOT proven (blocked):**
- SC1 (K real, distinct-lens verifier seats dispatch and converge via dominance) —
  **no verifier Jobs were ever created** (`kubectl get jobs -l
  tideproject.k8s/role=verifier` → empty) because the Task never reached `Verifying`.
- SC2 (the reduced verdict rides the unchanged GateDecision schema into normal
  downstream routing) — not reachable; the Task is stuck `Failed` on a stale
  completion-read, not a real gate-command or verifier outcome.
- Dissenting-seat findings union — not reachable.
- Total spend within cap — technically true (71 cents actual vs. 49 cents recorded,
  both well under 600) but the recorded figure is now known-wrong, undermining the
  cap-enforcement claim this criterion exists to support.

## Anomalies (observed, not investigated further — out of this report's scope)

1. **Premature Task dispatch** (item 2 in the timeline above): the Task's executor Job
   dispatched before `ValidationState=Validated` was stamped, contradicting
   `hierarchy.yaml`'s own documented invariant about `reconcileWaveMaterialization`.
   Cost zero cents (failed before any LLM call), but the invariant itself appears not
   to hold as documented — worth a future plan's own investigation.
2. **Rogue project-level planner real spend** (49 cents, empty `OutcomePrompt`): a
   known "distinct surface" class from the 57.1 ladder, but this is the **first time**
   it has run on a REAL (non-stub) `subagent.defaults.image`, so it drew real,
   uncharacterized cost and appears to have produced an envelope without a valid
   `*.md`, cascading into 5 exhausted boundary-push retries. Worth a documented
   suppression (e.g., a real `OutcomePrompt` stub, or a fixture-level guard) for any
   future real-spend fixture built on a fully hand-authored hierarchy.

## Cost

**71 cents actual real spend** (49 cents rogue project dispatch + 22 cents Task
attempt-2, the latter unrecorded in `Project.Status.Budget` due to the defect above),
well under the 600-cent (`$6.00`) cap. No `BudgetExceeded`/`BillingHalt` raised.

## Teardown

`kind delete cluster --name tide-test` — executed after all evidence above was
captured. Confirmed: `Deleted nodes: ["tide-test-control-plane"]`; `kind get clusters`
→ "No kind clusters found."

## Disposition

**No operator sign-off recorded.** This run does not clear plan 58-06's must_haves —
the K=3 panel was never dispatched. Per the resume instructions, this defect is
surfaced with precise evidence and returned to the orchestrator for a fix-shape
decision (a root-cause fix to `PodStatusEnvelopeReader.ReadOut`, mirroring
`ReadVerifierOut`'s already-solved highest-attempt selection, is the shape this
evidence points to — but that decision and its implementation belong to a follow-up
plan/continuation, not this evidence-capture pass). The fixture itself (Task 1,
already committed at `3ac98a30`) is unaffected and reusable once the defect is fixed.

---

## Lap 2 (post `ad8f91af`)

### Outcome: PROVEN LIVE — SC1 and SC2 both hold; ReadOut fix directly confirmed under the exact race that blocked Lap 1

Lap 1's blocking defect (`PodStatusEnvelopeReader.ReadOut` returning the first
matching pod's envelope instead of the highest-attempt one) is root-fixed on `main`
at `ad8f91af` (RED at `b3be78ad`). This lap rebuilt all images from HEAD (`ad8f91af`)
and re-ran the identical documented procedure. **The K=3 panel dispatched, converged
via dominance, and drove normal downstream (repair) routing — the exact race that
clobbered Lap 1 recurred and was correctly handled this time.**

No operator approval is recorded here (this file records evidence only, per the
resume instructions — sign-off is the orchestrator's downstream step).

### Environment

- Cluster: `tide-test` (kind v0.31, `kindest/node:v1.33.7`) — fresh throwaway
  cluster, created and torn down within this run (`kind get clusters` confirmed
  empty both before creation and after teardown).
- HEAD: `ad8f91afa751f170db1e14ed1fbd3d8a99247e31` ("fix(58-06): attempt-scoped
  ReadOut — highest attempt wins"), which is `b3be78ad` (RED regression test) +
  the fix, both confirmed ancestors of HEAD via `git merge-base --is-ancestor`.
- Images rebuilt from this HEAD. **Manager/controller image digest CHANGED**
  (Observe First — confirms the fix is actually in the deployed binary, not just
  on disk):
  - `controller:test`: `93fe5b5a70c8` (Lap 1) → **`bf90ec01b9a9`** (this lap,
    confirmed as the running Pod's own `imageID`).
  - All other 6 Go/Python images rebuilt **byte-identical** to Lap 1 (no source
    drift since Lap 1 outside `internal/dispatch/podjob/backend.go`, which only
    `cmd/manager` links): `tide-credproxy:test` `584649031b84`,
    `tide-reporter:test` `4dc6203bc863`, `tide-import:test` `9e012e8c23af`,
    `tide-push:test` `d2c801d95baa`, `tide-claude-subagent:test` `dc699db37cc7`,
    `tide-langgraph-verifier:test` `ae35e8963c05`.
  - `tide-demo-init:1.0.0` / `tide-git-http-server:1.0.0` unchanged (fixed tags,
    fixture-only images).
  - All 9 images confirmed present on the kind node via `crictl images` before
    any apply (per the 57.1-08 lesson — a backgrounded `kind load` batch hit its
    5-minute shell timeout mid-load; `crictl images` confirmed 6/9 landed, then
    each of the remaining 3 was loaded/confirmed individually).
- Pre-flight: real key (`~/.tide/anthropic.key`) confirmed live against
  `https://api.anthropic.com/v1/messages` → **HTTP 200** before any cluster spend.
- cert-manager v1.20.2 installed; 8 CRDs applied from `config/crd/bases/`.

### Helm install — K=3 panel config confirmed live

Identical command to Lap 1 (K=3, three distinct lenses, `dominance` reduce,
`minSuccess=3`, `subagent.verify.model=claude-sonnet-4-6`). `STATUS: deployed`,
clean first pass. Confirmed live off the deployed manager's own
`--verify-levels-json` arg and the running Pod's `imageID`:

```
image: controller:test
imageID: sha256:bf90ec01b9a99575c4834b1134749cc6bcff7352ed3bcbb16152e262b83a23b0
```

matching the freshly-built digest above — the fix is confirmed in the pod that
actually reconciled this run.

### Fixture apply — same 9-step order as Lap 1

All 9 steps executed as documented. Same premature-dispatch anomaly recurred
exactly as Lap 1 characterized it (Anomaly 1 below).

### The race reproduced — and the fix held

Timeline (abbreviated; full mechanics match Lap 1's own timeline):

1. **T+0** — `hierarchy.yaml` applied; rogue project-level planner dispatches
   unconditionally (same known "distinct surface" class as Lap 1) — real spend,
   see Anomaly 2.
2. **T+~5s** — premature Task attempt-1 dispatch (before `ValidationState`
   stamped) fails fast: `EnsureWorktree: bare repo ... missing`, zero cost
   (`estimatedCostCents:0`) — identical shape to Lap 1's Anomaly 1.
3. Prompt seeded, `ValidationState=Validated` stamped (steps 8–9).
4. `tide resume verify-panel-fixture-project -n tide-verify-panel-fixture
   --retry-failed` run (same CLI-sanctioned recovery path as Lap 1). Attempt-2
   dispatched against the now-cloned worktree.
5. **Attempt-2 genuinely succeeds**: real commit, `changedFileCount:2`, real
   cost **21 cents** (confirmed directly off the pod's own termination message:
   `{"exitCode":0,"reason":"","usage":{"inputTokens":17324,"outputTokens":15569,
   "estimatedCostCents":21,...},"headSHA":"63369a04c3ef...","terminalReason":
   "completed","changedFileCount":2}`).
6. **THE RACE RECURRED**: at the moment attempt-2 completed, attempt-1's Job
   had been `Failed` for **7m13s** — well inside its 600s (`ttlSecondsAfterFinished`)
   GC window — so its terminated Pod was STILL PRESENT alongside attempt-2's,
   the exact multi-terminated-pod-per-task-uid coexistence that caused Lap 1's
   defect.
7. **THE FIX HELD**: `Task.Status.Phase` transitioned to **`Verifying`**
   (attempt=2) — NOT `Failed`. `ReadOut` correctly selected the highest-attempt
   (2) terminated pod's envelope, exactly as `ReadVerifierOut` already did.
   This is the direct, positive confirmation the re-lap exists to capture: the
   identical race that clobbered Lap 1 fired again here, and the attempt-scoped
   selection resolved it correctly.

### K=3 panel — SC1 proven live

```
kubectl get jobs -n tide-verify-panel-fixture -l tideproject.k8s/role=verifier
NAME                                                               SEAT  ATTEMPT
tide-verifier-task-5617b607-609f-47e2-adad-4e41f0ca19cd-2-seat0    0     2
tide-verifier-task-5617b607-609f-47e2-adad-4e41f0ca19cd-2-seat1    1     2
tide-verifier-task-5617b607-609f-47e2-adad-4e41f0ca19cd-2-seat2    2     2
```

Manager log (`dispatched verify panel seat` x3 + `dispatched verify panel`,
`k:3`, `gateCommand: go build ./... && grep -q 'func Shout' main.go`,
`vendor: anthropic`, `model: claude-sonnet-4-6` for every seat).

All 3 seat Pods reached `Succeeded`/`Completed` — **none OOMKilled**
(`kubectl get pods ... -o jsonpath='{.state.terminated.reason}'` → `Completed`
x3).

Each seat independently ran `git_read` + `run_gate_command` and reached the
**same primary verdict** (REPAIRABLE) for a **genuinely real, independently
confirmed** reason — the locked gate command `go build ./...` exited 127
(`/bin/sh: 1: go: not found`) because the `tide-langgraph-verifier` image
(`python:3.13-slim-bookworm` + `git` only, no Go toolchain — confirmed by
reading `cmd/tide-langgraph-verifier/Dockerfile`) cannot execute a Go-toolchain
gate command. This is a REAL, deterministic fact each seat's own
`run_gate_command` tool call observed directly, not a rubber-stamped verdict —
see Anomaly 3 for why this is flagged as a genuine (pre-existing, not
panel-introduced) finding rather than a proof-blocking defect.

Critically, **each seat's ADDITIONAL findings show genuine lens-distinct
reasoning**, not identical boilerplate (full `findings.json` read directly off
the shared PVC via a read-only `busybox:1.36` debug pod, before GC):

| Seat | Lens | Primary finding (shared) | Distinct additional finding |
|------|------|---------------------------|------------------------------|
| 0 | security-focused | gate exit 127, `go` not found (blocker) | flags `commit.sh`'s hardcoded git identity as a supply-chain concern (advisory) |
| 1 | spec-fidelity | gate exit 127, `go` not found (blocker) | confirms `func Shout` present at main.go:16, spec satisfied modulo the environment gap (advisory) |
| 2 | adversarial | gate exit 127, `go` not found (blocker) | confirms via `git_read` that `Shout`'s actual body returns `"HEY, " + name + "!!!"`, flags `commit.sh` as an unexpected committed artifact (advisory) |

This is SC1's "K independent refuters, not K rubber stamps" proven live: three
distinct seats, three distinct additional angles of scrutiny, converging on the
same correct primary fact via independent tool use.

### Dominance reduce + normal downstream routing — SC2 proven live

Reduce converged to **REPAIRABLE** (unanimous 3/3 this round — no seat
dissented on the primary verdict, though each contributed a distinct advisory
finding, satisfying "findings attributable to more than one seat"). Manager log:

```
"dispatched quality-iteration repair attempt" task=verify-panel-fixture-task
  attempt=3 job=tide-task-...-3
  evidencePacketPath=envelopes/.../evidence/attempt-2.json
```

`Task.Status.Conditions` recorded `RepairAttemptDispatched`: "Verifier found
repairable findings; dispatching fresh quality-iteration attempt 3" and
`loopStatus.lastEvaluation.decision: REPAIRABLE`. **This is SC2 directly
proven**: the reduced verdict rode the unchanged `GateDecision` schema into the
Task loop's normal repair routing, identically to how a single verifier's
REPAIRABLE would route.

Attempt-3 (the repair dispatch) then genuinely ran: the executor, correctly
following the panel's own advisory ("no code change needed — environmental
issue only"), made no worktree changes; the harness's own no-op guard failed
it (`exitCode=1`, `"reason":"executor produced no changes in worktree"`, real
cost **8 cents**, confirmed off the pod's own termination message). With
`maxAttemptsPerTask: 3` now exhausted and the last attempt itself Failed
(a pre-existing, non-panel dispatch-retry-ceiling code path — distinct from
the verify loop's own `onExhaustion: requireApproval`, which never got a
chance to fire since the *executor* attempt ceiling was hit one iteration
before the *verify* loop's own 3-iteration cap), `Task.Status.Phase` reached
**`Failed`** as its final terminal state. This is still normal, expected
downstream routing for an exhausted dispatch-retry budget (pre-existing
Task lifecycle semantics, not FAN-03-specific) — SC2 does not require the
Task to reach `Succeeded`, only that the verdict drives the *correct* routing
for its class, which REPAIRABLE→repair-dispatch directly demonstrates.

### Spend

Ground-truth, directly confirmed real spend (summed from each pod's own
termination message before GC):

- Attempt-2 (executor, real work): **21 cents**
- Attempt-3 (executor, repair no-op): **8 cents**
- 3x verifier seats (sonnet-4-6): rolled into `Project.Status.Budget` between
  the two executor figures (budget read 125¢ immediately after panel
  completion, up from an implied ~71¢ after rogue-project + attempt-2 — see
  Anomaly 4).
- `Project.Status.Budget.costSpentCents` at teardown: **125 cents**
  (`tokensSpent: 68673`). Ground-truth pod-level spend is at least **133
  cents** (125 recorded + 8 confirmed-but-unreflected attempt-3 spend — see
  Anomaly 4).

**Either figure is nowhere close to the 600-cent (`$6.00`) cap** — spend stayed
within cap by a wide margin (78%+ headroom even at the higher ground-truth
figure). No `BudgetExceeded`/`BillingHalt` raised.

### Anomalies (observed, documented, none blocking this lap's must_haves)

1. **Premature Task dispatch + rogue project-level planner spend** — recur
   exactly as Lap 1 documented (same known "distinct surface" class, zero-cost
   attempt-1 fast-fail, real project-planner spend with an empty
   `OutcomePrompt`). Not re-investigated; same disposition as Lap 1.
2. **Manager pod restarted twice** (`restarts: 2`) during this run, both via
   leader-election lease-renewal timeouts (`"Error retrieving lease lock"
   err="context deadline exceeded"`) — standard controller-runtime graceful
   leadership handoff, NOT a crash/panic (no stack trace, no OOMKilled on the
   manager container). Consistent with CLAUDE.md's documented resource
   contention on the constrained dev VM under concurrent sonnet-4-6 panel
   load. **The Task loop's resumption model absorbed both restarts
   transparently** — no manual intervention was needed beyond the one
   already-sanctioned `tide resume --retry-failed` call, and the reservation
   store correctly re-derived from in-flight jobs on each restart
   (`"reservation store rederived from in-flight jobs" totalReservedCents:100`).
   This is a positive, if unplanned, demonstration of the project's own
   resumability architecture (indegree map + completed-task set,
   re-derived — not a stored schedule) working under real infra churn.
3. **`tide-langgraph-verifier` lacks a Go toolchain** — confirmed by reading
   `cmd/tide-langgraph-verifier/Dockerfile` (`python:3.13-slim-bookworm` +
   `git` only). Any fixture whose locked `GateCommand` requires a Go
   toolchain (as this one does: `go build ./...`) will deterministically get
   `exit_code=127` from every real seat's `run_gate_command` call, regardless
   of the executor's actual code correctness. This is a genuine, newly-
   surfaced fact (first real, non-stub `go build` gate command run against
   the real verifier image in this project's history — 58-05's own mechanics
   proof used the stub image) but is **pre-existing** (the `run_gate_command`
   tool and the verifier image predate Phase 58; Phase 51's single-verifier
   path has the identical limitation) and **not panel-specific** — it does
   not block SC1 (the panel mechanism ran, converged, and produced genuinely
   distinct lens-based reasoning regardless of WHY the shared primary verdict
   was REPAIRABLE) or SC2 (the verdict still drove correct normal routing).
   Flagged here for a future phase to consider: either add a minimal Go
   toolchain to the verifier image, or prefer gate commands that don't
   require a target-language toolchain for future real-spend fixtures.
4. **Budget-rollup lag/gap on the final exhausted-attempt `Failed` terminal**
   — `Project.Status.Budget.costSpentCents` remained at 125 for several
   minutes after attempt-3's own real 8-cent spend was directly confirmed off
   its pod's termination message, and no `"failed to roll up budget usage"`
   error (which the code path logs non-fatally on a `RollUpUsage` error) ever
   appeared in the manager's logs for this task. This is **NOT the same root
   cause as Lap 1's budget under-count** (that was caused by `ReadOut`
   selecting the wrong attempt's envelope entirely; here, the *condition
   message* correctly reflects attempt-3's own distinct envelope content,
   confirming `ReadOut` selected the correct pod — only the budget rollup
   itself appears not to have landed, or landed and is not reflected by
   teardown time). Ground-truth spend (133¢) vs. recorded (125¢) is an 8-cent
   gap, immaterial to the 600¢ cap either way — flagged for future
   investigation, not a blocker for this lap's must_haves (must-have 3 only
   requires spend to stay within cap, which holds under either figure).

### What was proven live (Lap 2, full)

- **SC1**: K=3 real, distinct-lens `claude-sonnet-4-6` verifier seats
  (`tide-langgraph-verifier:test`, not the stub) dispatched with distinct
  `tideproject.k8s/verify-seat` labels (0/1/2), all reached terminal
  (`Succeeded`/`Completed`, none `OOMKilled`), and converged deterministically
  via `dominance` reduce to a single verdict — each seat's own independent
  tool use (not identical boilerplate) confirmed live.
- **SC2**: the reduced `GateDecision` (`REPAIRABLE`) rode the unchanged
  schema into the Task loop's normal repair routing (`RepairAttemptDispatched`,
  a fresh attempt-3 dispatch) — identical to single-verifier REPAIRABLE
  routing.
- **Dissenting/multi-seat findings union**: each of the 3 seats' own
  `findings.json` contributed distinct advisory findings beyond the shared
  primary verdict — findings attributable to more than one seat are present
  in the recorded evidence.
- **Spend within cap**: 125¢ recorded / 133¢ ground-truth, both comfortably
  under the 600¢ cap.
- **The ReadOut fix itself**: directly, positively confirmed under the exact
  multi-terminated-pod race that blocked Lap 1 — `Task.Status.Phase` reached
  `Verifying` (not `Failed`) with attempt-1's stale pod still present and
  within its GC window.

### Teardown

`kind delete cluster --name tide-test` — executed after all evidence above was
captured. Confirmed: `Deleted nodes: ["tide-test-control-plane"]`; `kind get
clusters` → "No kind clusters found."

### Disposition

**Evidence captured; no operator sign-off recorded here** (per the resume
instructions — sign-off is the orchestrator's downstream step, on this
evidence). This lap's live run clears plan 58-06's must_haves: the K=3 panel
dispatched with real distinct-lens seats, converged via dominance, and drove
normal downstream routing within budget. Two informational anomalies (Go-
toolchain-missing verifier environment; a budget-rollup gap on the final
exhausted-attempt `Failed` terminal) are documented above for awareness/future
investigation — neither blocks the FAN-03 proof this plan exists to capture.
