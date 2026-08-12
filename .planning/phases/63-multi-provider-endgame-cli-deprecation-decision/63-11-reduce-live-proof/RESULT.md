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

## RESULT: FAIL

**Reason:** the live proof could not reach a completed `reduce.winner` — blocked by an external Anthropic account credit-balance exhaustion (confirmed via a direct, out-of-cluster API probe), after two real, distinct defects were found and root-fixed along the way (a fixture apply-order race, and a genuine product ship-blocker: the reduce dispatch's empty user-turn prompt). Per this plan's own gate, **Task 2 (the chart default-image flip) is NOT performed** in this execution.

## Required next step

1. Operator tops up the Anthropic account backing `~/.tide/anthropic.key` (or supplies a different funded key).
2. Re-run this fixture's live proof (README.md, starting fresh — a new kind cluster, images rebuilt from the current `main`, which now carries the `reduceKickoffPrompt` fix) to completion — the siblings and the judge should now all reach `Succeeded` and a real `reduce.winner` should be observable in both the reduce Task's `out.json` and its Job's termination message.
3. On a genuine `RESULT: PASS`, re-invoke this plan (or its Task 2 directly) to perform the chart/manager default-image flip.
