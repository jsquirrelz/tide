# Stage import, coexistence and rollback qualification

`qualify.py` runs acceptance procedures A18 and A19 against the shipping Helm chart and the `tide` CLI. The default command is inert. It calls no model: Stage work uses the reviewed deterministic endpoint in `../stage-cpu-comparison`, served through the flow hold layer (`../stage-qualification-flow/flow_server.py`), legacy work uses the stub executor. Each Stage executor inspects through the `inspect.executor` hold: the driver closes it before the configuration's Project is applied and opens it only once the new manager, the capability conditions, both surfaces and the legacy hand-over are observed, so the executor spans the rollout by construction and settles at once instead of pacing itself for over two minutes. A hold the driver never opens still ends each request at the fixture's 45 second bound. Every wait reads again the moment a watched object in the namespace changes (an API watch per collection), or after 2 s without one. The dispatch-off quiet window is 40 s only to outlast the controllers' 30 s poll; `--quiet-seconds` shrinks it once that backstop is gone.

It is a separate directory because the CPU comparison authorizes itself by hashing every file in its own.

## Requirements

- `python3` with PyYAML, `helm` 3, `kubectl`, `git` and `openssl` on `PATH`.
- A single-node cluster that already has the CRDs from this checkout. The script compares them and never installs or changes them.
- No other TIDE webhook may select the new namespace.
- Every image present on the node by digest: `manager`, `dashboard`, `worker` (LangGraph), `credproxy`, `push`, `reporter`, `import`, `stub` (stub-subagent), `git-http`.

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

`--workbench-hold DIR` (an existing absolute directory, `execute` only) pauses the run for the workbench browser procedures, between the last configuration and `finished`. The last legacy executor is held, every Stage Project has settled and both switches are on. The script writes `DIR/holding.json` (namespace, Project UIDs, the held executor) and waits until `DIR/resume` exists, at most 40 minutes and never past 10 minutes before the held executor's one-hour cap (`seconds` in `holding.json`); the deadline grows by 40 minutes. The `workbench-hold` event records how it ended; an expired hold does not fail the run, but the held executor must be the same container afterwards. The workbench README describes the sequence.

## What it checks

| Event in `evidence.json` | Observation |
|---|---|
| `installed` | Both switches off, the chart default. The webhook refuses a new Stage Project and accepts a legacy one |

Every rollout (`switch`) ends only once the new manager's webhook answers a server dry run of both topologies, recorded as the rollout's `webhook`. A Ready manager Pod can still refuse every write with `connection refused` while its webhook server starts (sweep-4fb644c0 a07-merge). `failure.py` installs its own release and ends its install with the same probe.
| `legacy` | An existing manifest without `topologyMode` completes and its boundary push lands (`BoundaryPushed`, `lastPushedSHA`): the push starts only after `Complete`, so the source view is recorded once both are final. A second legacy Project has an executor running |
| `import` | Review creates nothing, a wrong digest creates nothing, the reviewed digest creates a new UID with zero spend |
| `configuration` (three) | `admission-off`, `dispatch-off`, `both-off`. Legacy and Stage executors run in the same snapshot, the manager Pod rotates, and the same Stage container continues and settles once at its exact cost. Conditions, webhook and `tide watch` agree. One legacy executor settles and the next one starts |
| `configuration.taskHold` | With dispatch off, the Task reports `StageDispatchDisabled` and no Stage Job starts for 40 seconds |
| `restored` (three) | Both switches return, the Project is accepted, and all receipts sum to its spend |
| `workbench-hold` | Only with `--workbench-hold`: `resumed` or `expired`, its length, and the held legacy executor that spans it |
| `finished` | The legacy source is unchanged, the imported root keeps its provenance, no execution ID repeats, and the dashboard lists both topologies |

A failed run keeps `run-manager.log` (and `run-manager-previous.log` when the manager container restarted in place) and `run-objects.json` (every Project, Stage, Task and Job with status) before diagnosis and cleanup, and records them in a `preserved` event. The step is `qualify.Qualification.preserve`, which the admission and failure drivers use for each failed procedure; a part that cannot be read is a `preserve-failed` event and never replaces the failure.

A failed comparison between an observation and its record (the legacy source view, an execution, a held Pod, a provenance reference, a CRD schema, the webhook answers) also writes `mismatch` beside `error`: both sides, each changed field by its dotted path, and the count. A value over 4 KiB is kept as its digest and size.

## Overlay

A Helm post-renderer makes three changes the chart leaves to the operator: webhooks select only this namespace and trust a local certificate, cert-manager objects are omitted, and the manager receives `TIDE_INFERENCE_ENDPOINTS`. `ChartTests` proves that nothing else differs.

## Cleanup

The script records each object it creates in `created.json` and deletes by UID, after failures too. Projects go first so the manager can settle them. If a Project still holds its accounting finalizer after three minutes, cleanup stops and keeps everything. Inspect it, then repeat with the same arguments:

```sh
scripts/stage-rollback-qualification/qualify.py cleanup ...same arguments...
```

## Not covered

Opening old browser links and legacy panels (A18) needs a browser against the same release: `../stage-workbench-qualification/a18-continuity.mjs` does it during `--workbench-hold`. Legacy policy and check figures are not compared with controller state. Independent verification here comes from the deterministic fixture, so it does not assess a model.
