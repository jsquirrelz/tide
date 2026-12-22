# Stage import and pause-switch qualification

`qualify.py` qualifies reviewed Stage import and the Stage pause switches (`stageAdmissionEnabled`, `stageDispatchEnabled`) against the shipping Helm chart and the `tide` CLI. The switches pause Stage work and resume it; they never return to the removed Milestone/Phase/Plan/Wave hierarchy, which has no runtime, and a Project without Stage topology is refused in every configuration. The directory keeps its historical name. The default command is inert. It calls no model: Stage work uses the reviewed deterministic endpoint in `../stage-cpu-comparison`, served through the flow hold layer (`../stage-qualification-flow/flow_server.py`). Each Stage executor inspects through the `inspect.executor` hold: the driver closes it before the configuration's Project is applied and opens it only once the new manager, the capability conditions and both surfaces are observed, so the executor spans the rollout by construction and settles at once instead of pacing itself for over two minutes. A hold the driver never opens still ends each request at the fixture's 45 second bound. Every wait reads again the moment a watched object in the namespace changes (an API watch per collection), or after 2 s without one. The dispatch-off quiet window is 40 s only to outlast the controllers' 30 s poll; `--quiet-seconds` shrinks it once that backstop is gone.

It is a separate directory because the CPU comparison authorizes itself by hashing every file in its own.

## Requirements

- `python3` with PyYAML, `helm` 3, `kubectl`, `git` and `openssl` on `PATH`.
- A single-node cluster that already has the CRDs from this checkout. The script compares them and never installs or changes them.
- No other TIDE webhook may select the new namespace.
- Every image present on the node by digest: `manager`, `dashboard`, `worker` (LangGraph), `credproxy`, `push`, `reporter`, `import`, `stub` (stub-subagent, which the chart still names), `git-http`.

## Run

```sh
go build -o "$PWD/bin/tide" ./cmd/tide
python3 -B -m unittest discover -s scripts/stage-rollback-qualification
kubectl --kubeconfig "$KUBECONFIG_PATH" --context "$CONTEXT" get nodes \
  -o jsonpath='{.items[*].metadata.uid}{"\n"}'   # compare with the UID you expect

scripts/stage-rollback-qualification/qualify.py execute \
  --kubeconfig "$KUBECONFIG_PATH" --context "$CONTEXT" --node-uid "$NODE_UID" \
  --namespace tide-rb-1 --tide "$PWD/bin/tide" --root /absolute/fresh/evidence-directory \
  --image manager=REF@sha256:DIGEST --image dashboard=REF@sha256:DIGEST \
  --image worker=REF@sha256:DIGEST --image credproxy=REF@sha256:DIGEST \
  --image push=REF@sha256:DIGEST --image reporter=REF@sha256:DIGEST \
  --image import=REF@sha256:DIGEST --image stub=REF@sha256:DIGEST \
  --image git-http=REF@sha256:DIGEST
```

The run has one 90 minute deadline. Exit 0 means every step below passed and cleanup finished.

`--workbench-hold DIR` (an existing absolute directory, `execute` only) pauses the run for the workbench browser procedures, between the last configuration and `finished`. Every Stage Project has settled and both switches are on. The driver closes the `inspect.executor` hold for the pause, so an inspecting executor that starts during it (the workbench's `wb-replaced` Project) keeps running until the pause ends or the fixture's 45 second bound ends each of its requests. The script writes `DIR/holding.json` (namespace, Project UIDs, `seconds`) and waits until `DIR/resume` exists, at most 40 minutes; the deadline grows by 40 minutes. The `workbench-hold` event records how it ended; an expired hold does not fail the run. The workbench README describes the sequence.

## What it checks

| Event in `evidence.json` | Observation |
|---|---|
| `installed` | Both switches off, the chart default. The webhook refuses a new Stage Project with `stage admission is disabled` and a Project without Stage topology because the hierarchy was removed |

| `enabled` | Both switches on |
| `source` | The import source, a Stage Project, is accepted with exact settlement and records its base commit |
| `import` | Review creates nothing, a wrong digest creates nothing, the reviewed digest creates a new UID with zero spend |
| `configuration` (three) | `admission-off`, `dispatch-off`, `both-off`. A Stage executor runs, the manager Pod rotates, and the same Stage container continues and settles once at its exact cost. Conditions, webhook and `tide watch` agree |
| `configuration.taskHold` | With dispatch off, the Task reports `StageDispatchDisabled` and no Stage Job starts for 40 seconds |
| `restored` (three) | Both switches return, the Project is accepted, and all receipts sum to its spend |
| `workbench-hold` | Only with `--workbench-hold`: `resumed` or `expired`, and its length |
| `finished` | The import source is unchanged (identity, spec, spend, base commit), the imported root keeps its provenance, no execution ID repeats, and the dashboard lists both Projects as Stage runs |

Every rollout (`switch`) ends only once the new manager's webhook answers a server dry run of both manifests, recorded as the rollout's `webhook`. A Ready manager Pod can still refuse every write with `connection refused` while its webhook server starts (sweep-4fb644c0 a07-merge). `failure.py` installs its own release and ends its install with the same probe.

A failed run keeps `run-manager.log` (and `run-manager-previous.log` when the manager container restarted in place) and `run-objects.json` (every Project, Stage, Task and Job with status) before diagnosis and cleanup, and records them in a `preserved` event. The step is `qualify.Qualification.preserve`, which the admission and failure drivers use for each failed procedure; a part that cannot be read is a `preserve-failed` event and never replaces the failure.

A failed comparison between an observation and its record (the import source view, an execution, a running Pod, a provenance reference, a CRD schema, the webhook answers) also writes `mismatch` beside `error`: both sides, each changed field by its dotted path, and the count. A value over 4 KiB is kept as its digest and size.

## Overlay

A Helm post-renderer makes three changes the chart leaves to the operator: webhooks select only this namespace and trust a local certificate, cert-manager objects are omitted, and the manager receives `TIDE_INFERENCE_ENDPOINTS`. `ChartTests` proves that nothing else differs.

## Cleanup

The script records each object it creates in `created.json` and deletes by UID, after failures too. Projects go first so the manager can settle them. If a Project still holds its accounting finalizer after three minutes, cleanup stops and keeps everything. Inspect it, then repeat with the same arguments:

```sh
scripts/stage-rollback-qualification/qualify.py cleanup ...same arguments...
```

## Not covered

Independent verification here comes from the deterministic fixture, so it does not assess a model.
