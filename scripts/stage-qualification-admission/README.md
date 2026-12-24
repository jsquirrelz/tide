# Stage admission, replay and approval qualification

`admission.py` runs acceptance procedures A03, A04 and A05 against the shipping Helm chart and the `tide` CLI. The default command is inert. It calls no model: planners, executors and verifiers use `fixture_server.py`, a local variant of the reviewed deterministic endpoint in `../stage-cpu-comparison`, keyed by each Stage goal.

Install, overlay, identity checks and cleanup are imported from `../stage-rollback-qualification/qualify.py`. Neither sibling directory is changed — the CPU comparison authorizes itself by hashing its own files.

## Requirements

- `python3` with PyYAML, `helm` 3, `kubectl`, `git` and `openssl` on `PATH`.
- A single-node cluster that already has the CRDs from this checkout. The script compares them and never installs or changes them.
- No other TIDE webhook may select the new namespace.
- Every image present on the node by digest: `manager`, `dashboard`, `worker` (LangGraph), `credproxy`, `push`, `stub` (stub-subagent), `git-http`.

## Run

```sh
python3 -B -m unittest discover -s scripts/stage-qualification-admission
go build -o "$PWD/bin/tide" ./cmd/tide
kubectl --kubeconfig "$KUBECONFIG_PATH" --context "$CONTEXT" get nodes \
  -o jsonpath='{.items[*].metadata.uid}{"\n"}'   # compare with the UID you expect

scripts/stage-qualification-admission/admission.py execute \
  --kubeconfig "$KUBECONFIG_PATH" --context "$CONTEXT" --node-uid "$NODE_UID" \
  --namespace tide-adm-1 --tide "$PWD/bin/tide" --root /absolute/fresh/evidence-directory \
  --image manager=REF@sha256:DIGEST --image dashboard=REF@sha256:DIGEST \
  --image worker=REF@sha256:DIGEST --image credproxy=REF@sha256:DIGEST \
  --image push=REF@sha256:DIGEST --image stub=REF@sha256:DIGEST \
  --image git-http=REF@sha256:DIGEST
```

The run has one 90 minute deadline. Exit 0 means every check passed and cleanup finished. `evidence.json` records each check's observed values and `PASS`/`FAIL`; a check the run never reached is `FAIL` with `not observed`.

The procedures run in order A04, A03, A05. `--procedure A03` (repeatable) runs and judges only the named ones; `plan` accepts it too. A failed check ends its own procedure, and the next one still runs. Each procedure's Projects are deleted by UID before the next starts.

## Retained evidence

Cleanup removes the namespace, so the driver keeps what a diagnosis needs in the evidence directory first:

| File | Written | Holds |
|---|---|---|
| `PROCEDURE-manager.log` | when a procedure fails, before its Projects are retired and before the next procedure runs | the current manager Pod's whole log (`--tail=-1`) |
| `PROCEDURE-manager-previous.log` | the same, when the manager container restarted in place | the previous container's log (`--previous`) |
| `PROCEDURE-objects.json` | the same | every Project, Stage, Task and Job in the namespace, with status and conditions |
| `manager-POD_UID.log` | before each A04 restart deletes the manager Pod, and before each Helm rollout (A03's admission switches) replaces it | the outgoing Pod's whole log; `manager-POD_UID-previous.log` too when its container had restarted |

A `preserved` event lists the files kept for a failed procedure. A part that cannot be read is a `preserve-failed` event (an outgoing log a `manager-log-lost` event); neither replaces the procedure's own failure. Each read is bounded at 32 MiB: a longer log fails that read and is recorded, never kept truncated.

Log checks (`first-child-held` and the refusals) need the message and the object's name on one log line. They search the kept outgoing logs and the current manager — its previous container's log too after an in-place restart — from the creation time of the object they name, so a long log's older lines neither hide a refusal nor exceed the read bound.

## What it checks

Root manifests are committed to the in-cluster fixture repository at one pinned commit and referenced by `spec.stageRootManifest`. Planner proposals come from the fixture.

### A04 — creation and sealing faults

Project `a04` has two root Stages: `replay` (automatic approval, two Tasks) and `foreign` (approval required, one Task).

| Check | Fault | Asserts |
|---|---|---|
| `first-child-held` | ResourceQuota `count/tasks=1` | One child exists, the revision is pending and unsealed, the manager log names the quota, one planner Job |
| `restart-after-first-child` | Manager Pod deleted by UID | Same child UID, same planner execution and Job, same pending key, no seal — for a 45 s quiet window |
| `before-seal` | `stages/status` removed from the driver-installed ClusterRole (UID-preconditioned JSON patch), quota raised to 2 | `auth can-i` says `no`, both children exist with the original first UID, no seal |
| `restart-before-seal` | Manager Pod deleted again | The observation is unchanged for the quiet window |
| `sealed-after-restore` | Rules restored | Rules equal the originals, the admitted key equals the pending key, the same two child UIDs |
| `restart-after-seal` | Manager Pod deleted a third time | Seal, `admittedAt`, children and planner unchanged; one planner Job; at most one executor Job per child; a second check Job only when a sibling's acceptance moved the base while the first check was outstanding |
| `foreign-child-refused` | An unowned Stage-shaped Task, naming the pending revision and child key `solo`, pre-created at the name the controller derives for `foreign/solo` | The exact approval records; within 60 s the `foreign` Stage's `Waiting` condition is `True` with reason `PendingChildCollision` and a message naming the foreign Task's UID (a parked hold, never a reconciler error); the foreign Task keeps its UID, generation, spec, owners, labels, annotations and finalizers; the batch stays unsealed with no children but the foreign Task and no Jobs |

### A03 — admission negatives and limits

| Check | Asserts |
|---|---|
| `invalid-root.{duplicate-key,fanout,manifest-bytes}` | The manager logs the decode refusal; no pending intent is recorded; no seal, Stage or Job; `StageReady=False/RootAdmissionPending` for the quiet window |
| `invalid-root.{self,cycle,unknown-key}` | The graph refusal is logged; the pending intent is recorded but never sealed; no Stage or Job; same condition |
| `limit.{stages,tasks,edges}.exact` | Two approved batches become eligible in the same manager start and both seal at exactly the limit |
| `limit.{stages,tasks,edges}.over` | With the limit one lower, exactly one batch seals; the other parks: within 60 s its Stage publishes `Waiting=True` with reason `ProjectCapacityExceeded` (Stages, Tasks) or `ProjectGraphEdgeLimitExceeded` (edges) and the bound in its message, keeps its pending revision, has no seal and no children; totals stay within the limit |
| `api.extra-root-child` | The webhook refuses a new root Stage in a sealed root batch |
| `api.foreign-project` | The webhook refuses a Stage whose Project UID differs |
| `api.sealed-goal` | The webhook refuses a goal change on a sealed Stage |
| `api.task-into-sealed-batch` | The webhook refuses a new Task in a sealed batch |
| `api.admitted-task-prompt` | The webhook refuses a prompt change on an admitted Task |

The API cases use `--dry-run=server`. Each also reads the one object it could have written before and after: a proposal stays absent and an admitted object keeps its UID and spec.

The six refusals are established first, then one 45 s quiet window samples all six Projects; the six contested Projects share a second window. Each check is judged on its own Project's samples, so a change in one Project fails only its check; the group's other checks are still recorded before the procedure ends. A04's windows stay serial: each follows a manager restart it must outlast. Every window exists only to outlast the 30 s Project requeue and the Stage retry backoff; `--quiet-seconds` (default 45) shrinks all six once neither is periodic. The fixture answers every request at once, and the last procedure's Projects are retired by cleanup, which already waits for their accounting.

Contested batches are approved while admission is switched off through Helm, so nothing seals early. Switching it back on starts one manager that sees both batches eligible at once. Scaling the manager to zero would also have stopped the webhook that validates the approvals.

### A05 — approvals bound to a revision

Project `a05` has `gated` (approval required, one repair attempt) and a `sibling` Stage that also waits for approval.

| Check | Asserts |
|---|---|
| `approve-r1` | The exact r1 approval records |
| `r2-published` | r1 claims no work, the outcome verifier returns REPAIRABLE, the repair planner publishes r2 with a new digest, and r2 waits for approval |
| `stale-r1`, `stale-digest` | Refused with `Stage has no matching pending revision and reviewed artifact`; approval and admission are unchanged |
| `stale-version` | The r2 key under the generation inspected at r1 is refused with `Stage snapshot or Project identity changed`; r2's publication moved the spec. The resourceVersion is not a fence: status writes move it |
| `ambiguous` | `tide approve a05` is refused and lists both pending Stage snapshots without choosing one |
| `held-under-stale` | r2 stays unsealed with no Tasks for the quiet window |
| `exact-r2` | The exact r2 approval admits; r2's Task names its Stage, revision and digest |

## Overlay

The same Helm post-renderer as `../stage-rollback-qualification`: webhooks select only this namespace and trust a local certificate, cert-manager objects are omitted, and the manager receives `TIDE_INFERENCE_ENDPOINTS`. The endpoint gets `ENDPOINT_SLOTS` (14) in place of the reviewed 3: A03's six limit Projects plan their fourteen roots at once, and the endpoint grants a freed slot in no order, so with 3 slots one Project's root can wait behind every later Project's (adm-4: eight minutes, past the 600 s wait). With a slot per root no wait depends on grant order. Fourteen concurrent planner Pods are the peak; watch node memory when a neighbour pass runs. The fixture ConfigMap carries `fixture_server.py` in place of the reviewed planner server.

## Cleanup

Every created object is recorded in `created.json` and deleted by UID, after failures too. A ClusterRole whose rules are still denied is restored first, and the A04 quota is removed even when A04 fails. If a Project still holds its accounting finalizer after three minutes, cleanup stops and keeps everything. Inspect it, then repeat with the same arguments:

```sh
scripts/stage-qualification-admission/admission.py cleanup ...same arguments...
```

## Not covered

- **Rescope to r2.** A05 produces r2 through the controller's repair path, the other route that changes a Stage revision. `tide rescope --replacement-ref` can now place a replacement in the manager's Stage repository (the manager retains it from a remote branch through a tide-push `fetch-proposal` Job), but this driver does not exercise it.
- **Invalid planner-authored child graphs.** The self, cycle and unknown-key negatives are root intents. Root admission and planner child graphs both call `ProjectInventory.ValidateProposedGraph` (`internal/stage/root_admission.go`, `planner_graph.go`), but this driver does not make the fixture planner emit an invalid child graph. That path is shared code, not something observed live here.
- **The foreign Task's resourceVersion.** It is not compared, because the Task controller may write the foreign Task's status. Every field the Stage controller could take over is compared.
- **Model judgment.** Every verdict comes from the deterministic fixture.
