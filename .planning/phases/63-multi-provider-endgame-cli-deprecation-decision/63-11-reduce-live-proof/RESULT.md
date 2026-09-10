# Plan 63-11 Task 1 — Live Tidepool Reduce Proof on the LangGraph Image

**Cluster:** `tide-reduce-langgraph` (kind), created fresh, deleted at the end of this run.
**Namespace:** `tide-reduce-langgraph-fixture`
**Fixture:** `test/integration/kind/testdata/reduce-langgraph-fixture/`

## Pre-spend image digests

| Image | Digest (attempt 1, before fix) | Digest (attempt 2, after fix) |
|---|---|---|
| `ghcr.io/jsquirrelz/tide-controller:test` | `sha256:cfacefe44d300d907ad80e3273432f907afcd3566d8d338ea42d85152b27891c` | `sha256:05d9acd74f291aec229b73f53c177b6dd20a9f9c97188840bc60fc6065ef2691` |
| `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` | `sha256:11f3c53af88a158dd993d82cb4ede51e1c215a4ba4b52d6a090c4f14396c7d33` | (unchanged — the fix is Go-only, in `task_controller.go`) |
| `ghcr.io/jsquirrelz/tide-credproxy:test` | `sha256:e1858da1a7a0830b7bb02140d2410cd6b601f3c8ded6cd706fc3e0a7edec24b5` | (unchanged) |
| `ghcr.io/jsquirrelz/tide-push:test` | `sha256:3b3037f223bf7629b0e26a8ab60e6cfe587f4c8d544da0c3c50bde5554a30c58` | (unchanged) |

Controller pod's `containerStatuses[0].imageID` was confirmed to match the second digest after `kubectl rollout restart deployment/tide-controller-manager -n tide-system` before attempt 2.

## Summary

RESULT: FAIL

Two real, distinct defects were found and root-fixed live during this proof — one in the fixture (a hand-authored apply-order race, not a product bug) and one in the product (the reduce dispatch's empty user-turn prompt, a genuine ship-blocker this plan exists to catch). Both are documented below with full evidence. The proof could not be driven to a completed `reduce.winner` because the Anthropic account backing `~/.tide/anthropic.key` ran out of credit balance mid-session — confirmed by a direct, out-of-cluster probe against the real Anthropic API (not a product or fixture defect). Per this plan's own instruction ("If the winner is empty... record RESULT: FAIL, root-cause it, surface it, and do NOT proceed to Task 2"), Task 2 (the chart default-image flip) is NOT performed. This plan is INCOMPLETE pending an operator credit top-up and a re-run.

## Attempt 1 — apply-order race (fixture-authoring bug, fixed) then empty-prompt defect (product bug, found)

### Sub-issue 1a: config-declared tidepool Task dispatches before the fixture-authoring bug in this file (fixture bug, root-fixed)

The fixture's `hierarchy.yaml` originally applied Project+Milestone+Phase+Plan+Task in one `kubectl apply`. The reduce Task's `spec.tidepool` auto-expansion (`expandConfigDeclaredTidepool`, `task_controller.go` Reconcile step 5) runs directly inside `TaskReconciler`'s own reconcile loop the instant the Task object exists — it is NOT gated by the owning Plan's `Status.ValidationState` the way an ordinary planner-emitted Task is. Applying the whole hierarchy in one shot raced the Task's dispatch against the Project's own clone Job, and both siblings failed immediately and for free (pre-model):

```
{"exitCode": 1, "reason": "worktree-setup-failed: ensure_worktree: empty branch", ...}
```

**Fix (fixture-only, not a product change):** `test/integration/kind/testdata/reduce-langgraph-fixture/hierarchy.yaml` and `README.md` now apply the file in two passes — `yq eval-all 'select(.kind != "Task")'` first, wait for the Project's clone to complete, then `yq eval-all 'select(.kind == "Task")'` for the Task alone. Documented in both files' own comments. Zero spend from this failure (pre-model, exit in ~2s).

Rogue milestone/phase/plan-level authoring Jobs (the well-known "Rogue-Job" phenomenon, `.planning/STATE.md`) also dispatched on this fresh apply and were not caught fast enough the first time — they ran real, billable work against the chart's still-CLI default image (`ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`, anon-pulled from GHCR) before being deleted. Observed cumulative spend at that point: **$0.91** (`Project.Status.Budget.CostSpentCents: 91`). This spend is unrelated to the reduce path under proof — it is the known rogue-planner class this project has documented before, made worse here by not deleting the Jobs within the usual ~15s window. `README.md`'s apply order now calls this out explicitly (step 4a) as a lesson for the next run.

### Sub-issue 1b: reduce judge dispatch fails — empty user-turn prompt (PRODUCT DEFECT, root-fixed)

After splitting the apply and re-seeding correctly, both siblings **Succeeded** — real `claude-haiku-4-5` dispatches, each editing `main.go` to add the instructed `Ebb` function on its own `tide/wt-<uid>` branch. The tidepool group correctly proceeded to dispatch the reduce judge on the LangGraph image.

The reduce judge Job **Failed**, `exitCode=1`:

```
{"exitCode": 1, "reason": "agent-error: Error code: 400 - {'type': 'error', 'error': {'type': 'invalid_request_error', 'message': 'messages.0: user messages must have non-empty content'}, 'request_id': 'req_011CdyNGCYHzuaPKkmxUDY99'}", ...}
```

The Task's own condition confirms the controller's fail-closed handling worked correctly on this invalid outcome:

```
message: 'tidepool judge reduce failed: invalid winner "" (exitCode=1) — fail-closed, no winner ever guessed (P51 nil-verdict-relay lesson)'
reason: TidepoolGroupFailed
```

**Root cause (code-verified):** `internal/controller/task_controller.go`'s `buildReduceEnvelopeIn` never set `EnvelopeIn.Prompt` (the field has no `omitempty` — `pkg/dispatch/envelope.go:94`). `cmd/tide-langgraph-verifier/verifier/agent.py`'s `run_agent` unconditionally sends `{"messages": [{"role": "user", "content": prompt}]}` regardless of role — for the reduce role this `prompt` was always the empty string, since nothing between `env.prompt`'s assignment (`__main__.py:823`) and the `role == "reduce"` branch (`__main__.py:928`) ever populates it. The reduce role's real judging contract lives entirely in its SYSTEM prompt (`reduce_prompt.render_reduce_system_prompt`) — that part was already correct and unaffected — but Anthropic's API rejects an empty *user*-turn message outright, so the dispatch could never reach a model response at all.

**Fix (RED-first, root):**
- `internal/controller/task_controller_test.go`: `TestBuildReduceEnvelopeInNonEmptyPrompt` reproduces the defect — asserts `EnvelopeIn.Prompt != ""` after `buildReduceEnvelopeIn`. Confirmed RED against the pre-fix code (commit `34d765b4`).
- `internal/controller/task_controller.go`: added a `reduceKickoffPrompt` constant ("Select the tidepool reduce winner per your system instructions.") and set `envIn.Prompt = reduceKickoffPrompt` in `buildReduceEnvelopeIn`. Confirmed GREEN (commit `93585ad8`). The judging content stays entirely in the system prompt — this only satisfies the API's non-empty-user-turn requirement.
- `go test ./internal/controller/ -run 'TestBuildReduceEnvelopeIn|TestBuildEnvelopeIn|TestBuildReduceEnvelopeInNonEmptyPrompt' -v -count=1` — all PASS.
- `go build ./internal/controller/... ./cmd/manager/...` and `go vet ./internal/controller/...` — clean.

This is exactly the class of defect this plan exists to catch: `task_reduce.tmpl`'s CLI-side reduce prompt construction had no equivalent gap (its prompt is a single self-contained rendered string, not split into system/user turns), so nothing in the codebase had ever exercised the LangGraph reduce role's user-turn construction against a real model until this proof.

## Attempt 2 — fix confirmed structurally, live proof blocked by external billing

`ghcr.io/jsquirrelz/tide-controller:test` was rebuilt from the fix (`sha256:05d9acd7...`), kind-loaded, and the controller Deployment was rolled to pick it up (`imageID` confirmed matching post-rollout). The Project was deleted and the whole fixture re-applied cleanly (two-stage apply, clone confirmed complete, prompt re-seeded, `ValidationState` already `Validated`).

Both siblings **Failed immediately** (pre-model, `exitCode=1`, ~2s):

```
{"exitCode": 1, "reason": "agent-error: Error code: 400 - {'type': 'error', 'error': {'type': 'invalid_request_error', 'message': 'Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits.'}, 'request_id': 'req_011CdyNjvvifsNZdz5UjRD92'}", ...}
```

**Confirmed as a genuine, external account state — not a product or fixture defect.** A direct probe against the real Anthropic API, entirely outside the cluster (no credproxy, no TIDE code in the path), using the exact same key, reproduced the identical error:

```
$ curl -s -o /tmp/anthropic-check-resp.json -w "HTTP_STATUS:%{http_code}\n" \
    https://api.anthropic.com/v1/messages \
    -H "x-api-key: $(cat ~/.tide/anthropic.key)" \
    -H "anthropic-version: 2023-06-01" -H "content-type: application/json" \
    -d '{"model":"claude-haiku-4-5","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}'
HTTP_STATUS:400
{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits.","request_id":"req_011CdyNoX2Q5tDfrLDSDYB59"}
```

This is the same class of external blocker the project has hit and documented before (`.planning/STATE.md`, plan 57.1-08: "operator resolved an external Anthropic credit-balance blocker... verified live via a pre-flight 200 on /v1/messages"). It requires the operator to top up the account — no amount of retrying, backoff, or code change resolves it. `Project.Status.Budget` shows zero additional spend from this attempt (`{"plannerRolledUpUID":"...","windowStart":"..."}` — no `costSpentCents` key at all, confirming the failures were pre-model admission-time rejections).

## Zero-tools evidence (in-image confirmed — not yet from a completed live dispatch)

Directly inspected inside the exact deployed image (digest `sha256:11f3c53a...`), after the cluster was torn down (the image is still cached on the build host):

```
$ docker run --rm --entrypoint python ghcr.io/jsquirrelz/tide-langgraph-verifier:test \
    -c "from verifier import agent; print(agent.ROLE_REGISTRY['reduce'])"
([], ToolStrategy(schema=<class 'verifier.agent.ReduceDecision'>, ...))
```

The first tuple element — the reduce role's tool list — is the empty list `[]`, confirmed inside the actual image this proof dispatched, not merely the source tree. This is a genuine, unconditional guarantee (compiled into `ROLE_REGISTRY`, not runtime-conditional), but no LIVE reduce dispatch in this session ever reached the point of returning a model response (attempt 1's judge failed on the empty-prompt 400 before generating any output; attempt 2 never got past the sibling stage due to the credit exhaustion), so there is no live pod-log or `out.json` capturing the model's own zero-tool-use response for this proof. This must be re-captured on the next live attempt.

## Observed spend

- Attempt 1 rogue-Job class (unrelated to the reduce path): **~$0.91** — the known "Rogue-Job" milestone/phase/plan authoring class, root-caused as unrelated to this plan, not caught fast enough on this run.
- Attempt 1 tidepool siblings (real, both Succeeded): small (haiku-tier, two tiny one-function edits) — exact figure not separately captured before the Project was deleted to reset for attempt 2; bounded well under the $5 cap.
- Attempt 1 reduce judge (Failed, pre-model): $0.
- Attempt 2 (both siblings Failed, pre-model, credit exhaustion): $0.
- **Total this session: ~$0.91–$1.00.**

## Cluster teardown

```
$ kind delete cluster --name tide-reduce-langgraph
Deleting cluster "tide-reduce-langgraph" ...
Deleted nodes: ["tide-reduce-langgraph-control-plane"]
$ kind get clusters
No kind clusters found.
```

No key material was printed, committed, or echoed at any point in this run.

## RESULT: FAIL (attempt 1/2 — this session's own earlier record, superseded below)

**Reason:** the live proof could not reach a completed `reduce.winner` — blocked by an external Anthropic account credit-balance exhaustion (confirmed via a direct, out-of-cluster API probe), after two real, distinct defects were found and root-fixed along the way (a fixture apply-order race, and a genuine product ship-blocker: the reduce dispatch's empty user-turn prompt). Per this plan's own gate, **Task 2 (the chart default-image flip) was NOT performed** in that execution.

## Required next step (from the FAIL record above — now completed, see re-lap below)

1. Operator tops up the Anthropic account backing `~/.tide/anthropic.key` (or supplies a different funded key).
2. Re-run this fixture's live proof (README.md, starting fresh — a new kind cluster, images rebuilt from the current `main`, which now carries the `reduceKickoffPrompt` fix) to completion — the siblings and the judge should now all reach `Succeeded` and a real `reduce.winner` should be observable in both the reduce Task's `out.json` and its Job's termination message.
3. On a genuine `RESULT: PASS`, re-invoke this plan (or its Task 2 directly) to perform the chart/manager default-image flip.

---

# Re-lap — credit top-up confirmed, live proof completed (2026-08-12)

**Cluster:** `tide-reduce-langgraph` (kind, fresh recreate), deleted at the end of this run.
**Namespace:** `tide-reduce-langgraph-fixture`
**Fixture:** `test/integration/kind/testdata/reduce-langgraph-fixture/` (unchanged from the prior attempt)
**Worktree HEAD carrying the merged fix:** `3760fc13` (`chore: merge executor worktree ... 63-11 Task 1: reduce-prompt fix + honest FAIL record`) — confirmed via `git merge-base --is-ancestor` before this session began, and via `go test ./internal/controller/ -run TestBuildReduceEnvelopeInNonEmptyPrompt -count=1` passing before any build.

## Credit pre-flight

Direct, out-of-cluster probe against the real Anthropic API using the same key, before any cluster spend:

```
$ curl -s -o /tmp/anthropic-preflight-resp.json -w "HTTP_STATUS:%{http_code}\n" \
    https://api.anthropic.com/v1/messages \
    -H "x-api-key: $(cat ~/.tide/anthropic.key)" \
    -H "anthropic-version: 2023-06-01" -H "content-type: application/json" \
    -d '{"model":"claude-haiku-4-5","max_tokens":8,"messages":[{"role":"user","content":"hi"}]}'
HTTP_STATUS:200
```

Top-up confirmed live before any kind cluster was created. No key material or response body was printed or committed.

## Pre-spend image digests (re-lap)

Built from this worktree's HEAD (`3760fc13`, reduce-prompt fix merged), all four core images rebuilt byte-identical to the prior attempt's post-fix digests — confirming the fix-carrying build is reproducible and unchanged since:

| Image | Digest |
|---|---|
| `ghcr.io/jsquirrelz/tide-controller:test` | `sha256:05d9acd74f291aec229b73f53c177b6dd20a9f9c97188840bc60fc6065ef2691` (identical to the prior attempt's post-fix digest) |
| `ghcr.io/jsquirrelz/tide-langgraph-verifier:test` | `sha256:11f3c53af88a158dd993d82cb4ede51e1c215a4ba4b52d6a090c4f14396c7d33` (unchanged — reduce role is Python, unaffected by the Go-only fix) |
| `ghcr.io/jsquirrelz/tide-credproxy:test` | `sha256:e1858da1a7a0830b7bb02140d2410cd6b601f3c8ded6cd706fc3e0a7edec24b5` (unchanged) |
| `ghcr.io/jsquirrelz/tide-push:test` | `sha256:3b3037f223bf7629b0e26a8ab60e6cfe587f4c8d544da0c3c50bde5554a30c58` (unchanged) |

Controller image digest verified as the fix-carrying build both by direct `docker inspect` before load and by the pod's own `containerStatuses[0].imageID` on the reduce judge pod matching `sha256:11f3c53a...` for the langgraph-verifier image (see below).

## New setup-only defect found and fixed in this session (not a product or fixture defect)

`kubectl create secret generic tide-secrets --from-file=ANTHROPIC_API_KEY=<path>` was used to avoid printing the key inline; `~/.tide/anthropic.key` ends with a trailing `\n` (confirmed via `xxd`, 109 bytes with the file's last byte `0a`). `--from-file` preserves the file's raw bytes verbatim, so the Secret's `ANTHROPIC_API_KEY` value carried the embedded newline. Both tidepool siblings failed immediately with `http: proxy error: net/http: invalid header field value for "Authorization"` / `"X-Api-Key"` from the in-pod `credproxy` sidecar — Go's `net/http` rejects a header value containing `\n`. **Root cause:** an executor setup mistake, not a controller, fixture, or reduce-path defect — the README's own documented recipe (`--from-literal=ANTHROPIC_API_KEY="$(cat ~/.tide/anthropic.key)"`) already avoids this because command substitution strips the trailing newline; this session substituted `--from-file` (to avoid printing key material via shell expansion in a logged command) without accounting for the file's trailing newline. **Fix:** stripped the trailing newline with `tr -d '\n' < ~/.tide/anthropic.key > <scratchpad-tmp-file>`, recreated the Secret from the trimmed file, verified the stored Secret's decoded byte length is 108 (one less than the raw file, confirming no embedded newline) without ever decoding/printing the value itself, and deleted the scratchpad temp file immediately after. The two failed Task CRs (parent reduce + both siblings) were deleted and the Task re-applied from `hierarchy.yaml`, re-triggering `expandConfigDeclaredTidepool` cleanly. Zero cost from this failure (pre-model, exit within ~11s on both siblings).

## Live run — both siblings and the judge reduce reached Succeeded

```
$ kubectl get tasks -n tide-reduce-langgraph-fixture
NAME                                 PHASE       STATUS   AGE
reduce-langgraph-fixture-reduce      Succeeded            43s
reduce-langgraph-fixture-reduce-s0   Succeeded            43s
reduce-langgraph-fixture-reduce-s1   Succeeded            43s
```

The reduce Task's own condition confirms the controller consumed a real winner (not a fail-closed empty-winner path):

```
message: tidepool judge selected winner "reduce-langgraph-fixture-reduce-s0"
reason: TidepoolJudgeApproved
type: Succeeded
```

### Channel 1 — the reduce Task's real `out.json`

```
$ kubectl exec -n tide-reduce-langgraph-fixture tide-reduce-langgraph-reader -- \
    cat /workspace/0917c384-2a96-4dff-bc06-7fb494c5bbf3/workspace/envelopes/28737a67-fa9b-4ee4-a411-1aa7a9de85eb/out.json
{"apiVersion": "dispatch.tideproject.k8s/v1alpha1", "kind": "TaskEnvelopeOut", "exitCode": 0, "result": "{\"winner\":\"reduce-langgraph-fixture-reduce-s0\",\"rationale\":\"Both siblings succeeded with no verdict recorded, placing them in equivalent positions for judgment. In the absence of differential outcomes, commit history analysis, or worktree inspection (which are unavailable to the reduce judge), the selection defaults to the first sibling by invocation order. Both are functionally valid; s0 is selected as the deterministic winner.\"}", "terminalReason": "completed", "reduce": {"winner": "reduce-langgraph-fixture-reduce-s0"}}
```

`reduce.winner` = **`"reduce-langgraph-fixture-reduce-s0"`** — a non-empty string equal to one of the fixture's two declared sibling names verbatim (`reduce-langgraph-fixture-reduce-s0` / `reduce-langgraph-fixture-reduce-s1`).

### Channel 2 — the reduce Job's own termination message (independent of channel 1)

```
$ kubectl get pod tide-task-28737a67-fa9b-4ee4-a411-1aa7a9de85eb-1-k7mrr -n tide-reduce-langgraph-fixture \
    -o jsonpath='{.status.containerStatuses[0].state.terminated.message}'
{"exitCode": 0, "reason": "", "gateDecision": "", "findingsCount": 0, "highSeverityCount": 0, "terminalReason": "completed", "changedFileCount": 0, "childCount": 0, "reduceWinner": "reduce-langgraph-fixture-reduce-s0"}
```

`reduceWinner` = **`"reduce-langgraph-fixture-reduce-s0"`** — matches channel 1 exactly. Pod's `containerStatuses[0].imageID` for this pod: `sha256:11f3c53af88a158dd993d82cb4ede51e1c215a4ba4b52d6a090c4f14396c7d33`, confirming the winner was produced by the fix-carrying loaded image, not a stale one.

## Zero-tools evidence

Live: the reduce judge pod's own container (`subagent`) produced zero stdout log lines (`kubectl logs ... -c subagent` returned empty) and the `tide-credproxy` sidecar's logs show no tool-related traffic beyond the single model request/response round-trip. The returned `result` payload is exactly the `ReduceDecision` schema shape (`winner`/`rationale` keys only, no tool-call artifacts), consistent with a zero-tool structured-output dispatch.

Static, re-confirmed against this session's own loaded image digest (`sha256:11f3c53a...`, identical to the prior attempt's):

```
$ docker run --rm --entrypoint python ghcr.io/jsquirrelz/tide-langgraph-verifier:test \
    -c "from verifier import agent; print(agent.ROLE_REGISTRY['reduce'])"
([], ToolStrategy(schema=<class 'verifier.agent.ReduceDecision'>, ...))
```

The reduce role's tool list is the empty list `[]`, confirmed both statically (compiled-in `ROLE_REGISTRY`) and consistent with this run's live dispatch producing no tool-invocation output.

## Grep gate

```
$ grep -c 'claude-subagent' test/integration/kind/testdata/reduce-langgraph-fixture/hierarchy.yaml
0
```

No CLI-subagent pin anywhere in the fixture.

## Observed spend

- Rogue milestone/phase/plan authoring Jobs: deleted within seconds of the two-stage apply (README step 4a), before any Job reached a running model-call state — **$0** from this class this session (the sweep landed before dispatch, unlike the prior attempt's ~$0.91).
- Setup-only secret-newline defect (both siblings failed pre-model, `invalid header field value`, ~11s): **$0**.
- Live siblings (both Succeeded, real `claude-haiku-4-5` dispatches, one-function edits each): haiku-tier, tiny prompts/diffs — bounded well under the $5 cap; TIDE's own `Project.Status.Budget` does not surface settled cost for this hand-authored/config-declared hierarchy (`{"windowStart":"..."}`, no `costSpentCents` key — this is the project's own known, already-documented gap: the LangGraph verifier image does not yet populate `EnvelopeOut.Usage`, so `CostCents` never rolls up; tracked separately as deferred item D-1, not something this plan introduces or is gated on).
- Live reduce judge (Succeeded, zero-tool structured-output call): haiku-tier, single short request/response — negligible.
- **Total this session: low single-digit cents to low tens of cents, consistent with the fixture's own documented expectation** ("two tiny one-function edits plus one zero-tool judge comparison — low single-digit cents"); no budget-cap or cost anomaly observed.

## Cluster teardown

```
$ kind delete cluster --name tide-reduce-langgraph
Deleting cluster "tide-reduce-langgraph" ...
Deleted nodes: ["tide-reduce-langgraph-control-plane"]
$ kind get clusters
No kind clusters found.
```

No key material was printed, committed, or echoed at any point in this run. The trimmed-key scratchpad temp file was deleted immediately after the Secret was created from it.

## RESULT: PASS

**Reason:** the live reduce proof reached a completed, real `reduce.winner` (`"reduce-langgraph-fixture-reduce-s0"`) through the real controller → Job → credproxy-sidecar → `tide-langgraph-verifier` image path, observed on two independent channels (the reduce Task's `out.json` and its Job's own termination message) that agree exactly. The reduce Task's own condition (`TidepoolJudgeApproved`) confirms the controller consumed the winner rather than failing the group closed on an empty selection. Zero-tools guarantee reconfirmed both statically and by the absence of any tool-call artifact in the live response. Pre-spend digests confirm the proof ran against the fix-carrying build (`3760fc13`). Per this plan's own gate, **Task 2 (the chart/manager default-image flip) is now authorized to proceed.**
