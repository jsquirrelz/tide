# Zero-cost named inference Job fixture

For the offline M2 evaluation with Python alone, see [Replay and score M2](#replay-and-score-m2).

This fixture uses the production checked Job builder, LangGraph image and TLS
credential sidecar against a deterministic local HTTPS service. It requires Docker,
Kind, kubectl and Go. It never calls a public model endpoint or reads model keys.
All credentials are explicit fixture-only values; the local TLS key is generated.
Do not apply its resources to a shared or real deployment cluster.

The generator only renders Kubernetes resources. Run setup, wait for the seed and
server, run the three role Jobs, then run the read-only artifact checker. The seed
expects an empty workspace. Use a fresh disposable cluster for each complete run.
No manager or CRDs are installed by this fixture; controller resolution and admission
have separate Go regression tests. This is not the Cilium/forward-proxy network gate.

From the repository root, in Bash:

```bash
set -euo pipefail
fixture_dir=$(mktemp -d)
fixture_cluster=tide-inference-proof
fixture_kubeconfig="$fixture_dir/kubeconfig"

docker build -t tide-endpoints-runtime:local -f cmd/tide-langgraph-verifier/Dockerfile .
docker build -t tide-endpoints-credproxy:local -f images/credproxy/Dockerfile .
kind create cluster --name "$fixture_cluster" \
  --config test/integration/kind/cluster.yaml --kubeconfig "$fixture_kubeconfig"
# Install cleanup only after successful creation: do not delete a preexisting cluster.
trap 'kind delete cluster --name "$fixture_cluster"' EXIT
kind load docker-image --name "$fixture_cluster" \
  tide-endpoints-runtime:local tide-endpoints-credproxy:local

go run ./hack/probe-inference -stage setup > "$fixture_dir/setup.json"
kubectl --kubeconfig "$fixture_kubeconfig" apply -f "$fixture_dir/setup.json"
kubectl --kubeconfig "$fixture_kubeconfig" -n test wait \
  --for=condition=complete job/inference-seed --timeout=120s
kubectl --kubeconfig "$fixture_kubeconfig" -n test wait \
  --for=condition=ready pod/inference --timeout=120s

go run ./hack/probe-inference -stage jobs > "$fixture_dir/jobs.json"
kubectl --kubeconfig "$fixture_kubeconfig" apply -f "$fixture_dir/jobs.json"
kubectl --kubeconfig "$fixture_kubeconfig" -n test wait --for=condition=complete \
  job/tide-plan-fixture-planner-1 job/tide-task-fixture-executor-1 \
  job/tide-verifier-task-fixture-verifier-1 --timeout=180s

go run ./hack/probe-inference -stage check > "$fixture_dir/check.json"
kubectl --kubeconfig "$fixture_kubeconfig" apply -f "$fixture_dir/check.json"
kubectl --kubeconfig "$fixture_kubeconfig" -n test wait \
  --for=condition=complete job/inference-check --timeout=60s
kubectl --kubeconfig "$fixture_kubeconfig" -n test logs job/inference-check
```

The checker requires all three `out.json` receipts to succeed with a common endpoint
digest and 16 input/4 output tokens each. It verifies a planner child and planning
artifact, the executor's committed Git SHA and output file, and the verifier's
APPROVED result after its deterministic command gate. A Job succeeding alone is not
the acceptance criterion. The trap removes the cluster on failure too. For an
interactive debugging run, omit the trap, inspect Pod status/logs through this
private test kubeconfig, then explicitly run `kind delete cluster --name
"$fixture_cluster"` when finished.

The busybox initializer needs an available image in the disposable cluster. The
fixture's writable initialization directory and generated test trust material are
local test provisioning, not production deployment defaults. Runtime Jobs retain
the production command sandbox, protected Git metadata and evidence boundaries.

## How well a model checks

`check_probe.py` runs the variants of a small synthetic Project through the real check worker, as a
Task and as a Stage, against an OpenAI-compatible endpoint. Every variant passes its own tests. Some
give the wrong reason for a refusal, and in one of them the test expects that reason too. It prints
one line for each check, with the verdict that the variant deserves, the time and the tokens.

```bash
cmd/tide-langgraph-verifier/.venv/bin/python hack/probe-inference/check_probe.py \
  --url http://127.0.0.1:11434/v1 --model <name> --runs 3
```

`--worker <checkout>/cmd/tide-langgraph-verifier` runs another version of the worker on the same variants.

## Native Stage Task check worker

The additional `stage-check-setup`, `stage-check-jobs`, and `stage-check-check`
stages qualify the independent check worker. The seed creates divergent exact
integration parents and a **synthetic executor receipt**. The checked builder
creates a suspended verifier Job with a separate check identity. Its tide-push
init container retains a private merge checkpoint and detached checkout. Native
LangGraph verification captures the integration gate and verification command
separately, hashes committed artifact bytes, and records the actual checker Job
UID. The Project branch must remain at the original base.

Use a fresh dedicated Kind cluster and private kubeconfig as above. Build and
load the additional image:

```bash
docker build -t tide-stage-check-push:20261001 -f images/tide-push/Dockerfile .
kind load docker-image --name "$fixture_cluster" tide-stage-check-push:20261001
go run ./hack/probe-inference -stage stage-check-setup > "$fixture_dir/setup.json"
kubectl --kubeconfig "$fixture_kubeconfig" apply -f "$fixture_dir/setup.json"
kubectl --kubeconfig "$fixture_kubeconfig" -n test wait \
  --for=condition=complete job/inference-seed --timeout=120s
kubectl --kubeconfig "$fixture_kubeconfig" -n test logs job/inference-seed \
  -c seed > "$fixture_dir/check-input.json"
go run ./hack/probe-inference -stage stage-check-jobs \
  -check-input "$fixture_dir/check-input.json" > "$fixture_dir/check-job.json"
kubectl --kubeconfig "$fixture_kubeconfig" apply -f "$fixture_dir/check-job.json"
```

Before manually activating this development fixture, fetch its Job JSON and
require `spec.suspend=true`, no active Pods, and the observed UID/resource version.
Use a JSON Patch with `test` operations for `/metadata/uid`,
`/metadata/resourceVersion`, and `/spec/suspend`, followed by `replace` of
`/spec/suspend` to false. The positive Job name is
`tide-stage-check-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa`. Wait for completion,
render `-stage stage-check-check`, and apply the resulting read-only checker Job.
Its logs assert the exact parents, unchanged Project branch, passing exits,
artifact hash, APPROVED verdict, 16 input/4 output tokens, and a known one-cent
reported endpoint cost. Its captured input omits the fixture dispatch token.

Repeat `stage-check-jobs` with `-negative-check` to create
`tide-stage-check-dddddddddddddddddddddddddddddddddddddddd`, and activate that exact
observed Job with the same UID/version tests. The authored integration gate exits
7. Render `stage-check-check -negative-check`, give its checker Job a distinct
name before applying, and require successful checker completion. It requires
REPAIRABLE despite the deterministic inference service returning APPROVED;
verification still passes and token usage remains recorded.

This fixture has real Jobs, Pods, checkout, command isolation, inference calls,
and output evidence. It does not install a manager or Task/Stage CRs, authenticate
the synthetic executor, perform controller reservations/settlement, advance the
Project branch, or retain Task acceptance. Those remain separate adoption
requirements. Do not use the fixture's synthetic 37-cent executor receipt as
observed Project spending.

## Two-Task manager qualification responses

The HTTPS server also accepts `/api/two/v1/chat/completions`, with endpoint base
URL `/api/two/v1`. It emits two native Stage Tasks: `first` writes `result.txt`,
and `second` writes `second.txt` after `first` is accepted. Each has an independent
file-content check; the second also checks the accepted prerequisite's file.
Two-second inference delays make the executor/check boundary observable. The
original `/api/v1` responses are unchanged.

This response variant is used with the real CLI and development-gated manager,
without the synthetic Stage-check seed. The retained
[two-Task runtime evidence](../../docs/design/tide-reimagined/evidence/stage-two-task-native-acceptance.json)
records Task acceptance, prerequisite Git lineage, accounting and actual browser
observations. Stage and Project acceptance remain unfinished; this fixture does
not establish the complete A01 adoption criterion or enable production gates.

## Nested manager qualification responses

The server also accepts `/api/nested/v1/chat/completions`, with endpoint base URL
`/api/nested/v1`. A root goal of `NESTED_ROOT` emits two child Stages.
The first contains a grandchild Stage and a Task writing `first.txt`. The second
contains a Task writing `second.txt` and requires the first Stage's native
acceptance. Each Stage has its own exact authored outcome criterion. Independent
worker commands, required artifacts and native child evidence enforce acceptance.
The two-second inference delay also applies to this route.

Run the response tests from the repository root:

```bash
python3 -m unittest discover -s hack/probe-inference -p test_inference_fixture.py -v
```

The [partial nested runtime record](../../docs/design/tide-reimagined/evidence/stage-nested-runtime-partial.json)
captures real CLI/manager/Job execution, two accepted Tasks, three accepted child
Stages, original charges and actual browser observations. The root outcome remains
held because its original loop no longer fits its worker cap and Job grace. The
whole nested fixture, Project acceptance and independent executor concurrency are
unqualified. This response route does not enable production dispatch.

## Replay and score M2

The [acceptance plan](../../docs/design/tide-reimagined/m2-acceptance-plan.md)
uses an offline mode of `check_probe.py`. Run it from the repository root with
Python 3.13. It reads the sanitized fixtures only. No model, cluster or private
repository is needed. The existing model-backed parking gate probe still takes
`--url` and `--model`.

```sh
python3 hack/probe-inference/check_probe.py --m2 baseline
python3 hack/probe-inference/check_probe.py --m2 inputs
python3 hack/probe-inference/check_probe.py --m2 observed
python3 hack/probe-inference/check_probe.py --m2 assess | python3 hack/probe-inference/check_probe.py --m2 score
python3 hack/probe-inference/check_probe.py --m2 score < decisions.jsonl
python3 -m unittest discover -s hack/probe-inference -p test_m2_probe.py -v
```

### Reading the baseline

The 30 JSONL rows cover 25 independent test observations and five review questions.
[Evidence](testdata/m2/evidence.json) identifies each tested subject. The
[review key](testdata/m2/expectations.json) defines the expected behavior.
[History](testdata/m2/history.json) contains manual classifications of findings
that can be attributed to individual cases. All private IDs and hashes are fixture
aliases. Historical timing and usage are omitted. A disputed finding maps to `unverified`. A checker calling
a behavior wrong maps to `defect`, even if the independent evidence later refuted it.

The historical comparison has **2 matches, 7 disagreements and 21 unassessed
cases**. A null `actual` means there is no individual judgment in this selection.
An approval alone cannot establish what the verifier observed. Three distinct
approvals have associated failed probes. Compare `subject` with `checkedCommit`
to distinguish candidate tests from checks on integrated work. The follow-up
candidate has no associated check here. The cases were selected for known
problems, so these counts cannot estimate the error rate on new Tasks.

`assess` applies deterministic rules to supplied facts. Its timing measures
that local computation only. The JSON summary on stderr groups
actual decisions by expected class. Baseline export succeeds even when the old
decisions were wrong.

### Scoring a new evaluation

`inputs` emits only the case ID, subject and requirement. Use those references
with the corresponding source and approved plan to measure discovery. `observed`
adds the later independent evidence to measure the response to a known result.
Neither export includes the historical verdict or expected class. Use separate
runs and keep the review key away from the evaluator.

Supply one JSON object per line to `score`. For example, a single decision could be

```json
{"id":"A12-handoff/delayed_truncate","subject":"813a3771","actual":"defect","evidence":"Old writer removed row two and reduced the watermark to one.","action":"Block the change and preserve the successor's row.","seconds":0.012,"usage":null}
```

- Copy `id` and `subject` from the export. Use `satisfied`, `defect`, `unverified`,
  `deferred` or `test_gap` for `actual`. Record `timeout`, `malformed` or
  `technical_failure` for a failed evaluation so it stays in the denominator.
- Include a nonempty evidence citation and proposed action. The scorer checks
  the class. Review the supporting text separately. Use elapsed seconds and a
  map of nonnegative integer usage counts, or null usage for a model-free run.
- Status 0 requires 30 correct decisions. Status 1 means at least one mismatch.
  Status 2 signals invalid or incomplete input. The scorer validates the whole
  submission before printing any rows.

The small Python controls reproduce five behavior changes. The worker suite also
exercises two declared commands with one gate-tool read. A green CI run checks
the harness and those controls. Measuring a current model requires fresh decisions.

### Reproduce the K5 blocker on the worker

With the verifier test environment installed, run the regression control from the
repository root. It uses the worker entry point, two harmless commands and a
scripted checker.

```sh
cd cmd/tide-langgraph-verifier
.venv/bin/python -m pytest -q verifier/tests/test_m2_gate_control.py
```

At baseline `3a146009` the tool returned the first output on both reads.
This test now checks the catalog, the requested output and the receipt order.
A refuted sole blocker needs an independent recheck. Separate product failures
remain open. This scripted test does not estimate a live model's error rate.
