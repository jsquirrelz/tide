#!/usr/bin/env bash
# Phase 5 D-A4 / Phase 6 D-05 — maintainer acceptance ritual.
#
# Two modes:
#   ACCEPTANCE_SAMPLE=large (default): $25 hard cap; requires ANTHROPIC_API_KEY + GH_PAT.
#     Spins a fresh kind cluster, helm-installs the two charts, creates the
#     tide-secrets Secret in the large-sample namespace, applies the large-
#     sample Project, waits up to 4h for Status.Phase=Complete (or BudgetExceeded),
#     captures evidence under .acceptance-runs/<unix-ts>/, then invokes the
#     7-check D-A3 verifier (Check 2 asserts 3-of-4 commit shapes per MEDIUM-6
#     — milestone shape is N/A for D-A1 Single Phase scope).
#
#   ACCEPTANCE_SAMPLE=small ($0 mode, D-05): no API key or PAT required.
#     Uses stub-subagent (cmd/stub-subagent) — zero LLM cost. Applies
#     examples/projects/small/project.yaml, waits 10m for Complete.
#     Skips acceptance-verify.sh large-sample git/budget/gitleaks assertions (D-06).
#
# NOT wired into CI per D-A4 — maintainer ritual only.
# Cost: $25 per large-sample run; $0 per small-sample run.
# Env vars required for large mode (fail-fast):
#   ANTHROPIC_API_KEY   — provider key for the credproxy / subagent (Phase 2 D-C1)
#   GH_PAT              — git PAT for the per-run-branch push (Phase 3 D-B6)
#
# Evidence under .acceptance-runs/<ts>/:
#   controller.log      — kubectl logs deploy/tide-controller-manager --since=<run-start>
#   crds.yaml           — kubectl get project,phase,plan,task,wave,job -A -o yaml
#   run-branch.log      — git log of tide/run-large-project-* per-run branch (D-A3 #1, large only)
#   verifier.log        — output of acceptance-verify.sh (large only)
#   (dashboard screenshot is manual per RESEARCH §"Open Questions Q5")
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"

# ACCEPTANCE_SAMPLE controls which project is applied and whether API creds are required.
# large (default): the $25 large-project run (D-A1..D-A4)
# small:           the $0 stub-subagent run (D-05 / ACC-01 BOOT-04 revalidation)
ACCEPTANCE_SAMPLE="${ACCEPTANCE_SAMPLE:-large}"
case "${ACCEPTANCE_SAMPLE}" in small|large) ;; *) echo "ACCEPTANCE_SAMPLE must be small or large" >&2; exit 2 ;; esac
IMAGE_TAG="$(awk '$1 == "appVersion:" {gsub(/[\042\047]/, "", $2); print $2}' "${REPO_ROOT}/charts/tide/Chart.yaml")"
if [[ ! "${IMAGE_TAG}" =~ ^[0-9]+\.[0-9]+\.[0-9]+([-+][A-Za-z0-9.-]+)?$ ]]; then
  echo "invalid chart appVersion" >&2; exit 2
fi
# Checkout acceptance builds local images by default, even when a release exists.
export TIDE_IMAGE_SOURCE="${TIDE_IMAGE_SOURCE:-local}"
if [ "${1:-}" = "--check" ]; then
  bash "${REPO_ROOT}/hack/scripts/load-images-if-needed.sh" offline "${IMAGE_TAG}" --list
  echo "acceptance configuration valid: sample=${ACCEPTANCE_SAMPLE} tag=${IMAGE_TAG}"
  exit 0
fi
if [ "$#" -ne 0 ]; then echo "usage: acceptance-v1.sh [--check]" >&2; exit 2; fi

# ── Env-gate (fail-fast before doing anything destructive) ──────────────────
# Small-sample mode ($0) explicitly requires no API key or git PAT — failing
# fast on their absence would prevent the $0 path from working (D-05).
if [ "${ACCEPTANCE_SAMPLE}" != "small" ]; then
  : "${ANTHROPIC_API_KEY:?ANTHROPIC_API_KEY required for acceptance-v1 — see docs/INSTALL.md}"
  : "${GH_PAT:?GH_PAT required for git creds Secret — see docs/INSTALL.md for PAT scopes (repo:write minimum)}"
fi

TIMESTAMP=$(date +%s)
RUN_START=$(date -u +%Y-%m-%dT%H:%M:%SZ)
ACCEPTANCE_DIR="${REPO_ROOT}/.acceptance-runs/${TIMESTAMP}"
mkdir -p "${ACCEPTANCE_DIR}"
# Never switch or inherit the operator's current kubeconfig/context.
PRIVATE_DIR=$(mktemp -d)
chmod 700 "${PRIVATE_DIR}"
export KUBECONFIG="${PRIVATE_DIR}/kubeconfig"
trap 'rm -f "${PRIVATE_DIR}/kubeconfig" "${PRIVATE_DIR}/api-key" "${PRIVATE_DIR}/git-pat"; rmdir "${PRIVATE_DIR}"' EXIT

CLUSTER_NAME="tide-acceptance-${TIMESTAMP}"

# Project name and namespace vary by sample mode (D-05 / CHANGE 2).
if [ "${ACCEPTANCE_SAMPLE}" = "small" ]; then
  PROJECT_NAME="small-project"
  PROJECT_NAMESPACE="tide-sample-small"
else
  PROJECT_NAME="large-project"
  PROJECT_NAMESPACE="tide-sample-large"
fi

echo "Phase 5/6 acceptance-v1 starting:"
echo "  ACCEPTANCE_DIR    = ${ACCEPTANCE_DIR}"
echo "  RUN_START         = ${RUN_START}"
echo "  CLUSTER_NAME      = ${CLUSTER_NAME}"
echo "  PROJECT_NAME      = ${PROJECT_NAME} (in ${PROJECT_NAMESPACE})"
echo "  Budget cap        = \$25 (no bypass — D-A2)"
echo ""

# ── Cluster bring-up ────────────────────────────────────────────────────────
echo "==> creating fresh kind cluster ${CLUSTER_NAME}..."
kind create cluster --name "${CLUSTER_NAME}" --kubeconfig "${KUBECONFIG}" --config "${REPO_ROOT}/test/integration/kind/cluster.yaml"

# Auto-detect: pull published images or build+kind-load locally (IMG-LOAD-01 / RESEARCH Pitfall 1).
# Uses docker manifest inspect probe; never delegates to a Makefile target that hardcodes
# the cluster name. Ensures all nine release images are present before helm install.
bash "${REPO_ROOT}/hack/scripts/load-images-if-needed.sh" "${CLUSTER_NAME}" "${IMAGE_TAG}"

# ── cert-manager (required by charts/tide webhook + metrics Certificates) ───
# The tide chart references cert-manager.io/v1 Certificate + Issuer resources
# in charts/tide/templates/{serving-cert,selfsigned-issuer,metrics-certs}.yaml.
# Helm refuses to apply CRs whose CRDs aren't present, so cert-manager MUST be
# installed BEFORE the helm-install steps below. Mirrors the Layer B
# integration test pattern at test/integration/kind/suite_test.go:329-369.
# Pinned v1.20.2 per Phase 02.2 cert-manager bump decision (K8s 1.33-compatible).
CERT_MANAGER_VERSION="${TIDE_CERT_MANAGER_VERSION:-v1.20.2}"
echo "==> installing cert-manager ${CERT_MANAGER_VERSION}..."
kubectl apply -f "https://github.com/cert-manager/cert-manager/releases/download/${CERT_MANAGER_VERSION}/cert-manager.yaml"
echo "==> waiting for cert-manager Deployments to roll out..."
for deploy in cert-manager cert-manager-cainjector cert-manager-webhook; do
  kubectl -n cert-manager rollout status deployment/"${deploy}" --timeout=120s
done

# ── Helm install (both charts) ──────────────────────────────────────────────
echo "==> helm-installing tide-crds + tide..."
helm install tide-crds "${REPO_ROOT}/charts/tide-crds" -n tide-system --create-namespace

# Phase 13 D-01/D-02: the --subagent-image startup flag has been dropped from the
# chart (it was silently forcing the stub in every production install). The stub is
# now an explicit opt-in via subagent.defaults.image.
# small ($0) mode uses the stub (no API key, no real dispatch); the real-sample mode
# does nothing here — the chart default (LangGraph runtime) is correct out of the box.
HELM_EXTRA_SUBAGENT_ARGS=""
if [ "${ACCEPTANCE_SAMPLE}" = "small" ]; then
  HELM_EXTRA_SUBAGENT_ARGS="--set subagent.defaults.image=ghcr.io/jsquirrelz/tide-stub-subagent:${IMAGE_TAG}"
fi

# Override the chart's default RWX PVC accessModes → RWO for single-node kind:
# kind's default StorageClass (rancher.io/local-path) only supports ReadWriteOnce,
# so the chart's ReadWriteMany tide-projects PVC stays Pending and the controller
# never reaches Available. RWO is correct on a single node (same-node pods share it).
# Mirrors the proven Layer B pattern at test/integration/kind/suite_test.go:480.
# shellcheck disable=SC2086
helm install tide "${REPO_ROOT}/charts/tide" -n tide-system \
  --set 'workspaces.pvc.accessModes={ReadWriteOnce}' \
  ${HELM_EXTRA_SUBAGENT_ARGS}
kubectl wait --for=condition=Available deploy/tide-controller-manager -n tide-system --timeout=5m

# ── Apply project + watch (mode-specific, D-05 / CHANGE 4) ─────────────────
# $0 small-sample mode — stub-subagent, no API key, no per-run branch (D-05).
  # absoluteCapCents: 0 in small/project.yaml enforces zero API cost at controller level.

  # ── Per-namespace resources (cascade-5) ────────────────────────────────────
  # The ProjectReconciler (PVC-Bound gate) and Task Jobs require tide-projects
  # PVC + tide-subagent SA + tide-signing-key Secret in the PROJECT's namespace.
  # The chart provisions these only in tide-system, so mirror them into
  # ${PROJECT_NAMESPACE}. Mirrors the proven Layer B helpers
  # (ensureProjectsPVC / ensureSubagentSA / ensureSigningKeySecret) in
  # test/integration/kind/suite_test.go.
  echo "==> provisioning per-namespace resources in ${PROJECT_NAMESPACE} (cascade-5)..."
  kubectl create namespace "${PROJECT_NAMESPACE}" --dry-run=client -o yaml | kubectl apply -f -
  SIGNING_KEY="$(kubectl get secret tide-signing-key -n tide-system -o jsonpath='{.data.TIDE_SIGNING_KEY}')"
  kubectl apply -f - <<EOF
apiVersion: v1
kind: PersistentVolumeClaim
metadata: { name: tide-projects, namespace: ${PROJECT_NAMESPACE} }
spec:
  accessModes: [ReadWriteOnce]
  resources: { requests: { storage: 1Gi } }
---
apiVersion: v1
kind: ServiceAccount
metadata: { name: tide-subagent, namespace: ${PROJECT_NAMESPACE} }
automountServiceAccountToken: true
---
apiVersion: v1
kind: Secret
metadata: { name: tide-signing-key, namespace: ${PROJECT_NAMESPACE} }
type: Opaque
data: { TIDE_SIGNING_KEY: ${SIGNING_KEY} }
EOF

  # Reuse chart RBAC definitions so both modes have the same reporter grants.
  helm template tide "${REPO_ROOT}/charts/tide" --namespace "${PROJECT_NAMESPACE}" \
    --show-only templates/reporter-rbac.yaml | kubectl apply -f -
  if [ "${ACCEPTANCE_SAMPLE}" = "large" ]; then
    helm template tide "${REPO_ROOT}/charts/tide" --namespace "${PROJECT_NAMESPACE}" \
      --show-only templates/push-rbac.yaml | kubectl apply -f -
  fi

  # Prewarm the WaitForFirstConsumer PVC — kind's rancher.io/local-path won't
  # bind until a consumer Pod is scheduled, but the reconciler's PVC-Bound gate
  # blocks dispatch until it binds (deadlock). A throwaway pause Pod breaks it.
  # Mirrors pvcPrewarmPod in test/integration/kind/suite_test.go.
  echo "==> prewarming tide-projects PVC (WaitForFirstConsumer)..."
  kubectl apply -f - <<EOF
apiVersion: v1
kind: Pod
metadata: { name: tide-projects-prewarm, namespace: ${PROJECT_NAMESPACE} }
spec:
  restartPolicy: Never
  containers:
    - name: pause
      image: busybox:1.36
      command: ["sleep", "60"]
      volumeMounts: [ { name: workspace, mountPath: /workspaces } ]
  volumes:
    - name: workspace
      persistentVolumeClaim: { claimName: tide-projects }
EOF
  kubectl wait --for=jsonpath='{.status.phase}'=Bound pvc/tide-projects -n "${PROJECT_NAMESPACE}" --timeout=90s
  kubectl delete pod tide-projects-prewarm -n "${PROJECT_NAMESPACE}" --ignore-not-found --wait=false

if [ "${ACCEPTANCE_SAMPLE}" = "small" ]; then
  echo "==> applying examples/projects/small/project.yaml (\$0 stub mode — D-05)..."
  kubectl apply -f "${REPO_ROOT}/examples/projects/small/project.yaml"

  echo "==> waiting up to 10m for Project Status.Phase=Complete..."
  kubectl wait \
    --for=jsonpath="{.status.phase}"=Complete \
    "project/${PROJECT_NAME}" \
    -n "${PROJECT_NAMESPACE}" \
    --timeout=10m

else
  # Separate provider and Git credentials; Secret names match project.yaml.
  # Private files avoid putting secret values into kubectl's process arguments.
  (umask 077; printf '%s' "${ANTHROPIC_API_KEY}" > "${PRIVATE_DIR}/api-key"; printf '%s' "${GH_PAT}" > "${PRIVATE_DIR}/git-pat")
  kubectl create secret generic anthropic-creds \
    --from-file=ANTHROPIC_API_KEY="${PRIVATE_DIR}/api-key" \
    -n "${PROJECT_NAMESPACE}" --dry-run=client -o yaml | kubectl apply -f -
  kubectl create secret generic tide-secrets \
    --from-file=GIT_PAT="${PRIVATE_DIR}/git-pat" \
    -n "${PROJECT_NAMESPACE}" --dry-run=client -o yaml | kubectl apply -f -
  rm -f "${PRIVATE_DIR}/api-key" "${PRIVATE_DIR}/git-pat"

  # ── Apply the large Project + watch ───────────────────────────────────────
  echo "==> applying examples/projects/large/project.yaml..."
  kubectl apply -f "${REPO_ROOT}/examples/projects/large/project.yaml"

  echo "==> waiting up to 4h for Project Status.Phase=Complete (D-A3 #3)..."
  # kubectl wait returns non-zero if the Project enters a non-matching phase
  # (e.g. BudgetExceeded fires before Complete). The verifier catches both
  # success and failure modes via the 7-check sweep — wait failure here is
  # captured but doesn't short-circuit evidence capture.
  kubectl wait \
    --for=jsonpath="{.status.phase}"=Complete \
    "project/${PROJECT_NAME}" \
    -n "${PROJECT_NAMESPACE}" \
    --timeout=4h \
    || echo "WARN: kubectl wait did not see Complete within 4h — verifier will report final state."
fi

# ── Evidence capture (D-A4) ─────────────────────────────────────────────────
echo "==> capturing evidence under ${ACCEPTANCE_DIR}/..."

# Controller logs since run-start (Check 4 reads this for ERROR-level filtering).
kubectl logs -n tide-system deploy/tide-controller-manager --since-time="${RUN_START}" \
  > "${ACCEPTANCE_DIR}/controller.log" 2>&1 || true

# All TIDE CRDs + Jobs in YAML form (Checks 3, 5, 7 read this).
kubectl get project,phase,plan,task,wave,job -A -o yaml \
  > "${ACCEPTANCE_DIR}/crds.yaml" 2>&1 || true

# Per-run-branch git log (Check 1 + Check 2 read this; large-sample only).
if [ "${ACCEPTANCE_SAMPLE}" != "small" ]; then
  # Fetch the per-run branch from the configured remote; if the branch is not
  # pushed yet (e.g. acceptance failed mid-Phase), the verifier surfaces the
  # absence as Check 1 fail.
  (
    cd "${REPO_ROOT}"
    git fetch origin "+refs/heads/tide/run-${PROJECT_NAME}-*:refs/remotes/origin/tide/run-${PROJECT_NAME}-*" 2>/dev/null || true
    git log --all --oneline --decorate \
      --grep="^tide:" \
      --branches="origin/tide/run-${PROJECT_NAME}-*" \
      > "${ACCEPTANCE_DIR}/run-branch.log" 2>&1 || true
  )
fi

echo ""
echo "Acceptance evidence captured. Open dashboard at http://localhost:8080 and"
echo "screenshot it for the release notes (manual per RESEARCH Q5)."
echo "    kubectl port-forward -n tide-system svc/tide-dashboard 8080:80"
echo ""

# ── 7-check verifier (large-sample only — D-06) ─────────────────────────────
# The small-sample path skips acceptance-verify.sh: the small project has no
# per-run branch, no budget spent, and no gitleaks output to verify. Running
# acceptance-verify.sh unconditionally on the small path would assert large-
# sample invariants (D-A3 checks 1–2, budget counter, gitleaks) that do not
# apply — producing false failures (D-06).
if [ "${ACCEPTANCE_SAMPLE}" != "small" ]; then
  echo "==> running acceptance-verify.sh (7 D-A3 checks, 3-of-4 commit shapes per D-A1)..."
  set +e
  bash "${REPO_ROOT}/hack/scripts/acceptance-verify.sh" \
    "${PROJECT_NAME}" \
    "${PROJECT_NAMESPACE}" \
    "${RUN_START}" \
    2>&1 | tee "${ACCEPTANCE_DIR}/verifier.log"
  VERIFIER_EXIT=${PIPESTATUS[0]}
  set -e

  if [ "${VERIFIER_EXIT}" -ne 0 ]; then
    echo ""
    echo "ACCEPTANCE FAIL — verifier exited with ${VERIFIER_EXIT}"
    echo "Evidence at ${ACCEPTANCE_DIR}/"
    exit "${VERIFIER_EXIT}"
  fi
else
  echo "==> small-sample mode: skipping acceptance-verify.sh (D-06 — large-sample assertions not applicable)"
fi

echo ""
echo "ACCEPTANCE PASS — evidence at ${ACCEPTANCE_DIR}/"
exit 0
