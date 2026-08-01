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
