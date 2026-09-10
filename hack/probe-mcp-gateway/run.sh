#!/usr/bin/env bash
# Run from any directory. Owns and cleans up exactly one fresh Kind cluster.
set -euo pipefail
umask 077
probe_dir=$(cd "$(dirname "$0")" && pwd)
repo_dir=$(cd "$probe_dir/../.." && pwd)
spike_dir=$(mktemp -d "${TMPDIR:-/tmp}/tide-mcp-spike.XXXXXX")
cluster_name="tide-mcp-spike-$(date +%s)-$$"
spike_kubeconfig="$spike_dir/kubeconfig"
printf 'Local evidence directory (contains ephemeral test credentials): %s\n' "$spike_dir"

cat > "$spike_dir/kind.yaml" <<'EOF'
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
networking:
  disableDefaultCNI: true
nodes:
- role: control-plane
  image: kindest/node:v1.33.7@sha256:d26ef333bdb2cbe9862a0f7c3803ecc7b4303d8cea8e814b481b09949d353040
EOF

# Never reuse a cluster, and never install a cleanup trap against a preexisting one.
if kind get clusters 2>/dev/null | rg -qx "$cluster_name"; then
  printf 'Refusing an existing cluster name\n' >&2
  exit 1
fi
kind create cluster --name "$cluster_name" --config "$spike_dir/kind.yaml" --kubeconfig "$spike_kubeconfig"
trap 'kind delete cluster --name "$cluster_name"' EXIT

curl --fail --silent --show-error --location --max-time 120 \
  https://helm.cilium.io/cilium-1.20.1.tgz -o "$spike_dir/cilium.tgz"
printf '06210eef7c23d15f7699c79e2fe3a1ec9c389024c5c5c006ea04022d322449a2  %s\n' "$spike_dir/cilium.tgz" | shasum -a 256 -c -
helm install cilium "$spike_dir/cilium.tgz" --namespace kube-system --kubeconfig "$spike_kubeconfig" \
  --set operator.replicas=1 --set ipam.mode=kubernetes --set kubeProxyReplacement=false

docker build -t tide-mcp-spike:local "$probe_dir" > "$spike_dir/fixture-build.log" 2>&1
docker build -t tide-mcp-spike-egress:local -f "$repo_dir/images/tide-egress-proxy/Dockerfile" "$repo_dir" \
  > "$spike_dir/proxy-build.log" 2>&1
# Gateway is pulled by its digest in Kubernetes. Importing a host's partially
# downloaded multi-architecture registry index with Kind --all-platforms can fail.
kind load docker-image tide-mcp-spike:local tide-mcp-spike-egress:local --name "$cluster_name"
if [ "${TIDE_MCP_QUALIFY:-0}" = 1 ]; then
  docker build -t tide-mcp-qualified-client:local -f "$repo_dir/cmd/tide-langgraph-verifier/Dockerfile" "$repo_dir" \
    > "$spike_dir/runtime-build.log" 2>&1
  kind load docker-image tide-mcp-qualified-client:local --name "$cluster_name"
  (cd "$repo_dir" && go run ./hack/probe-mcp-gateway/issue) > "$spike_dir/qualification.json"
  export TIDE_MCP_QUALIFICATION_FILE="$spike_dir/qualification.json"
fi
uv run --no-project --python 3.13 --with-requirements "$probe_dir/requirements.txt" \
  python "$probe_dir/render.py" > "$spike_dir/resources.json"
kubectl --kubeconfig "$spike_kubeconfig" apply -f "$spike_dir/resources.json"
if [ "${TIDE_MCP_QUALIFY:-0}" = 1 ]; then
  python3 "$probe_dir/qualify.py" --kubeconfig "$spike_kubeconfig" --evidence "$spike_dir" | tee "$spike_dir/receipts.jsonl"
else
  python3 "$probe_dir/lifecycle.py" --kubeconfig "$spike_kubeconfig" | tee "$spike_dir/receipts.jsonl"
fi
kubectl --kubeconfig "$spike_kubeconfig" get pods -A -o json > "$spike_dir/pods.json"
printf 'Experiment completed; inspect acceptance gates in %s/receipts.jsonl\n' "$spike_dir"
