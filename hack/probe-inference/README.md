# Zero-cost named inference Job fixture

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
