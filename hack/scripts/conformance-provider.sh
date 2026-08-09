#!/usr/bin/env bash
# conformance-provider.sh — PROV-03's three-leg live conformance driver
# (Phase 63, plan 63-09). Drives test/integration/kind/testdata/
# conformance-fixture/ against a NAMED vendor+model, through the REAL
# controller -> Job -> credproxy-sidecar -> tide-langgraph-verifier image
# path (D-16 — never a docker-direct bypass like
# hack/scripts/spike-langgraph-tls.sh), and asserts:
#
#   LEG 1 (verifier golden verdict)      — the Task's independent verifier
#                                           dispatch produces an
#                                           EnvelopeOut.Verdict that parses
#                                           as a GateDecision (pkg/dispatch.
#                                           ClassifyVerdict never returns
#                                           empty/unparseable here).
#   LEG 2 (planner child-CRD round-trip) — the un-materialized Plan's real
#                                           planner dispatch emits >=1
#                                           schema-valid child Task,
#                                           materialized by the reporter.
#   LEG 3 (executor smoke)               — the Task's own tide/wt-<uid>
#                                           branch carries >=1 real commit
#                                           touching only main.go.
#
# PREREQUISITE (named in the `make conformance-provider` help comment): a
# kind cluster with the chart already installed from :test images built at
# HEAD. This script does NOT create a cluster or install the chart — see
# test/integration/kind/testdata/conformance-fixture/README.md's own
# "Prerequisites" section for the exact recipe.
#
# Cost/DoS guard (T-63-09-04): refuses to run if the committed fixture's
# hierarchy.yaml has no explicit budget.absoluteCapCents field — a
# repo-level self-check, independent of the cluster.
#
# Key handling (T-63-09-01): the real API key is read from
# ~/.tide/<vendor>.key (outside the repo) and injected directly into a
# Kubernetes Secret; it is NEVER echoed, logged, or written to any file this
# script creates.
#
# Usage:
#   PROVIDER=anthropic MODEL=claude-haiku-4-5 \
#     bash hack/scripts/conformance-provider.sh [--record=<path>]
#
# Required env: PROVIDER, MODEL (D-06 — no baked defaults for either).
# Optional env: NAMESPACE (default tide-conformance-fixture),
#               TIMEOUT_SECS (default 900).
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
FIXTURE_DIR="${REPO_ROOT}/test/integration/kind/testdata/conformance-fixture"
NAMESPACE="${NAMESPACE:-tide-conformance-fixture}"
TIMEOUT_SECS="${TIMEOUT_SECS:-900}"
# D-14 "every role rides this image" — the unified LangGraph image, so the
# planner/executor legs exercise init_chat_model, same as the verifier leg
# always does. Overridable (e.g. a digest-pinned production build).
IMAGE="${IMAGE:-ghcr.io/jsquirrelz/tide-langgraph-verifier:test}"
RECORD_OUT=""

for arg in "$@"; do
  case "${arg}" in
    --record=*)
      RECORD_OUT="${arg#--record=}"
      ;;
    *)
      echo "ERROR: unrecognized argument: ${arg}" >&2
      echo "Usage: PROVIDER=<vendor> MODEL=<model> bash $0 [--record=<path>]" >&2
      exit 1
      ;;
  esac
done

# --- D-06: both required, no baked defaults --------------------------------
if [ -z "${PROVIDER:-}" ] || [ -z "${MODEL:-}" ]; then
  echo "ERROR: PROVIDER and MODEL are both required (D-06: no baked model defaults)." >&2
  echo "Usage: PROVIDER=<vendor> MODEL=<model> bash $0 [--record=<path>]" >&2
  echo "  e.g. PROVIDER=anthropic MODEL=claude-haiku-4-5 bash $0" >&2
  exit 1
fi

case "${PROVIDER}" in
  anthropic) KEY_ENV_NAME="ANTHROPIC_API_KEY" ;;
  openai) KEY_ENV_NAME="OPENAI_API_KEY" ;;
  *)
    echo "ERROR: unsupported PROVIDER '${PROVIDER}' (must be anthropic|openai)." >&2
    exit 1
    ;;
esac

# --- Key-file guard (T-63-09-01) — refuse before contacting ANY upstream ---
KEY_FILE="${HOME}/.tide/${PROVIDER}.key"
if [ ! -s "${KEY_FILE}" ]; then
  echo "ERROR: ${KEY_FILE} not found or empty — refusing to run the live conformance suite" >&2
  echo "       Place the durable real ${PROVIDER} API key at ${KEY_FILE} (outside the repo)." >&2
  exit 1
fi

# --- T-63-09-04: fixture must carry an explicit budget cap ----------------
if ! grep -q "CapCents" "${FIXTURE_DIR}/hierarchy.yaml"; then
  echo "ERROR: ${FIXTURE_DIR}/hierarchy.yaml carries no *CapCents field — refusing to run an uncapped live suite" >&2
  exit 1
fi

# --- kind-cluster prerequisite check ---------------------------------------
if ! command -v kubectl >/dev/null 2>&1; then
  echo "ERROR: kubectl not on PATH — required to drive the conformance suite" >&2
  exit 1
fi
if ! kubectl cluster-info >/dev/null 2>&1; then
  echo "ERROR: kubectl has no reachable cluster — this script requires an already-running kind cluster with the chart installed (see README.md's Prerequisites section)" >&2
  exit 1
fi
if ! kubectl get deployment -n tide-system -l app.kubernetes.io/name=tide >/dev/null 2>&1; then
  echo "ERROR: no tide-system deployment found — install the chart before running this script (see README.md's Prerequisites section)" >&2
  exit 1
fi
if ! kubectl get secret tide-signing-key -n tide-system >/dev/null 2>&1; then
  echo "ERROR: tide-signing-key Secret not found in tide-system — the chart install did not complete" >&2
  exit 1
fi

echo "conformance-provider: PROVIDER=${PROVIDER} MODEL=${MODEL} NAMESPACE=${NAMESPACE}"

SECRET_NAME="tide-secrets-${PROVIDER}"
SUBSTITUTED_HIERARCHY="$(mktemp)"
cleanup() {
  rm -f "${SUBSTITUTED_HIERARCHY}"
}
trap cleanup EXIT

# --- Step 0: the reused examples/projects/medium git remote -----------------
echo "applying examples/projects/medium's in-cluster git remote (idempotent)..."
kubectl apply -f "${REPO_ROOT}/examples/projects/medium/namespace.yaml"
kubectl apply -f "${REPO_ROOT}/examples/projects/medium/demo-remote-pvc.yaml"
kubectl apply -f "${REPO_ROOT}/examples/projects/medium/demo-remote-init-job.yaml"
kubectl wait --for=condition=Complete job/demo-remote-init -n tide-sample-medium --timeout=2m || true
kubectl apply -f "${REPO_ROOT}/examples/projects/medium/git-http-server-deployment.yaml"
kubectl wait --for=condition=Available deployment/git-http-server -n tide-sample-medium --timeout=2m

# --- Step 1: namespace + per-namespace resources -----------------------------
echo "applying namespace.yaml..."
kubectl apply -f "${FIXTURE_DIR}/namespace.yaml"
kubectl wait --for=jsonpath='{.status.phase}'=Succeeded pod/tide-pvc-warmup -n "${NAMESPACE}" --timeout=60s || true
kubectl delete pod tide-pvc-warmup -n "${NAMESPACE}" --ignore-not-found
kubectl wait --for=condition=Ready pod/tide-conformance-reader -n "${NAMESPACE}" --timeout=60s

# --- Step 2: mirror the signing-key Secret -----------------------------------
echo "mirroring tide-signing-key..."
SIGNING_KEY="$(kubectl get secret tide-signing-key -n tide-system -o jsonpath='{.data.TIDE_SIGNING_KEY}')"
kubectl apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Secret
metadata:
  name: tide-signing-key
  namespace: ${NAMESPACE}
type: Opaque
data:
  TIDE_SIGNING_KEY: ${SIGNING_KEY}
EOF

# --- Step 3: the real provider credential (never echoed/logged) -------------
echo "deploying the real ${PROVIDER} credential as Secret/${SECRET_NAME}..."
kubectl delete secret "${SECRET_NAME}" -n "${NAMESPACE}" --ignore-not-found >/dev/null
kubectl create secret generic "${SECRET_NAME}" \
  --from-literal="${KEY_ENV_NAME}=$(cat "${KEY_FILE}")" \
  --from-literal=GIT_PAT="" \
  -n "${NAMESPACE}" >/dev/null

# --- Step 4: substitute + apply the hierarchy --------------------------------
echo "applying hierarchy.yaml (vendor=${PROVIDER} model=${MODEL} image=${IMAGE})..."
sed -e "s|__VENDOR__|${PROVIDER}|g" \
    -e "s|__MODEL__|${MODEL}|g" \
    -e "s|__SECRET_NAME__|${SECRET_NAME}|g" \
    -e "s|__IMAGE__|${IMAGE}|g" \
  "${FIXTURE_DIR}/hierarchy.yaml" > "${SUBSTITUTED_HIERARCHY}"
kubectl apply -f "${SUBSTITUTED_HIERARCHY}"

echo "waiting for Project to clone (Running/Initialized)..."
DEADLINE=$((SECONDS + 120))
PROJECT_UID=""
while [ ${SECONDS} -lt ${DEADLINE} ]; do
  PHASE="$(kubectl get project conformance-fixture-project -n "${NAMESPACE}" -o jsonpath='{.status.phase}' 2>/dev/null || true)"
  if [ "${PHASE}" = "Running" ] || [ "${PHASE}" = "Initialized" ]; then
    PROJECT_UID="$(kubectl get project conformance-fixture-project -n "${NAMESPACE}" -o jsonpath='{.metadata.uid}')"
    break
  fi
  sleep 3
done
if [ -z "${PROJECT_UID}" ]; then
  echo "ERROR: Project did not reach Running/Initialized within 120s" >&2
  exit 1
fi
echo "Project UID: ${PROJECT_UID}"

# --- Step 5: seed the executor Task's promptPath -----------------------------
echo "seeding conformance-fixture-task's prompt onto the PVC..."
PROMPT_JSON=$(cat <<'JSONEOF'
{"spec":{"prompt":"You are working inside a tiny Go module (module tide-demo-fixture) whose main.go currently defines only func Greeting(name string) string, which returns the literal string \"Hello, \" + name + \"!\". Add exactly one new exported function, func Conform(name string) string, that returns the literal string \"Conformant, \" + name + \"!\", written in the same one-line style as Greeting. Update func main() to also call fmt.Println(Conform(\"world\")) on a new line immediately after the existing Greeting print. Do not modify go.mod, go.sum, or any other file, and do not add a test file. Commit only the change to main.go."}}
JSONEOF
)
kubectl exec -n "${NAMESPACE}" tide-conformance-reader -- \
  sh -c "mkdir -p /workspace/${PROJECT_UID}/workspace/children && cat > /workspace/${PROJECT_UID}/workspace/children/conformance-fixture-task.json" <<< "${PROMPT_JSON}"

# --- Step 6: stamp Plan A Validated (arms Task dispatch) ---------------------
echo "stamping conformance-fixture-verifier-task-plan Validated..."
kubectl patch plan conformance-fixture-verifier-task-plan -n "${NAMESPACE}" \
  --subresource=status --type=merge -p '{"status":{"validationState":"Validated"}}' >/dev/null

# --- Step 7: poll both Plans to a terminal state -----------------------------
echo "waiting for Task + planner Plan to reach terminal states (timeout ${TIMEOUT_SECS}s)..."
DEADLINE=$((SECONDS + TIMEOUT_SECS))
TASK_PHASE=""
PLANNER_PLAN_STATE=""
while [ ${SECONDS} -lt ${DEADLINE} ]; do
  TASK_PHASE="$(kubectl get task conformance-fixture-task -n "${NAMESPACE}" -o jsonpath='{.status.phase}' 2>/dev/null || true)"
  PLANNER_PLAN_STATE="$(kubectl get plan conformance-fixture-planner-plan -n "${NAMESPACE}" -o jsonpath='{.status.validationState}' 2>/dev/null || true)"
  echo "  [$(( DEADLINE - SECONDS ))s left] task.phase=${TASK_PHASE:-<none>} planner-plan.validationState=${PLANNER_PLAN_STATE:-<none>}"
  case "${TASK_PHASE}" in
    Succeeded|Failed|VerifyHalted) TASK_DONE=1 ;;
    *) TASK_DONE=0 ;;
  esac
  if [ "${TASK_DONE}" = "1" ] && [ -n "${PLANNER_PLAN_STATE}" ]; then
    break
  fi
  sleep 10
done

# --- Evidence gathering -------------------------------------------------------
LEG1_RESULT="FAIL"
LEG1_DETAIL=""
LEG2_RESULT="FAIL"
LEG2_DETAIL=""
LEG3_RESULT="FAIL"
LEG3_DETAIL=""

# LEG 1 — find a verifier envelope on the PVC and confirm its Verdict parses.
TASK_UID="$(kubectl get task conformance-fixture-task -n "${NAMESPACE}" -o jsonpath='{.metadata.uid}' 2>/dev/null || true)"
if [ -n "${TASK_UID}" ]; then
  OUT_JSON="$(kubectl exec -n "${NAMESPACE}" tide-conformance-reader -- \
    sh -c "cat /workspace/${PROJECT_UID}/workspace/envelopes/${TASK_UID}/out.json 2>/dev/null" || true)"
  if [ -n "${OUT_JSON}" ] && printf '%s' "${OUT_JSON}" | grep -q '"verdict"'; then
    VERDICT_VALUE="$(printf '%s' "${OUT_JSON}" | grep -o '"verdict"[^,}]*' | head -1)"
    case "${VERDICT_VALUE}" in
      *APPROVED*|*REPAIRABLE*|*BLOCKED*)
        LEG1_RESULT="PASS"
        LEG1_DETAIL="task ${TASK_UID} out.json carries a parsed GateDecision (${VERDICT_VALUE})"
        ;;
      *)
        LEG1_DETAIL="task ${TASK_UID} out.json verdict field did not parse to a recognized terminal: ${VERDICT_VALUE}"
        ;;
    esac
  else
    LEG1_DETAIL="no verifier envelope with a verdict field found at /workspace/${PROJECT_UID}/workspace/envelopes/${TASK_UID}/out.json"
  fi
else
  LEG1_DETAIL="conformance-fixture-task has no UID (never dispatched)"
fi

# LEG 2 — count materialized children under the planner-plan.
CHILD_COUNT="$(kubectl get tasks -n "${NAMESPACE}" -o json 2>/dev/null \
  | grep -c "\"planRef\": *\"conformance-fixture-planner-plan\"" || true)"
if [ -n "${CHILD_COUNT}" ] && [ "${CHILD_COUNT}" -ge 1 ] 2>/dev/null; then
  LEG2_RESULT="PASS"
  LEG2_DETAIL="${CHILD_COUNT} child Task(s) materialized under conformance-fixture-planner-plan"
else
  LEG2_DETAIL="0 child Tasks found under conformance-fixture-planner-plan (validationState=${PLANNER_PLAN_STATE:-<none>})"
fi

# LEG 3 — the executor Task's own branch carries a real commit touching only main.go.
if [ -n "${TASK_UID}" ]; then
  BRANCH="tide/wt-${TASK_UID}"
  GIT_CHECK_OUT="$(kubectl run "conformance-fixture-git-check-$$" --rm -i --restart=Never \
    --image=alpine/git:2.45.2 -n "${NAMESPACE}" --command -- \
    sh -c "git ls-remote http://git-http-server.tide-sample-medium.svc.cluster.local/demo-remote.git '${BRANCH}' 2>&1 && git clone -q --branch '${BRANCH}' http://git-http-server.tide-sample-medium.svc.cluster.local/demo-remote.git /tmp/wt >/dev/null 2>&1 && cd /tmp/wt && git log --name-only --pretty=format:'COMMIT %H' -1" 2>&1 || true)"
  if printf '%s' "${GIT_CHECK_OUT}" | grep -q "${BRANCH}"; then
    FILES_TOUCHED="$(printf '%s' "${GIT_CHECK_OUT}" | grep -v '^COMMIT' | grep -v "${BRANCH}" | grep -v '^$' || true)"
    if [ -n "${FILES_TOUCHED}" ] && [ "$(printf '%s\n' "${FILES_TOUCHED}" | sort -u)" = "main.go" ]; then
      LEG3_RESULT="PASS"
      LEG3_DETAIL="branch ${BRANCH} exists with a commit touching only main.go"
    else
      LEG3_DETAIL="branch ${BRANCH} exists but its commit touched: ${FILES_TOUCHED:-<none found>}"
    fi
  else
    LEG3_DETAIL="branch ${BRANCH} not found on the remote"
  fi
else
  LEG3_DETAIL="conformance-fixture-task has no UID (never dispatched)"
fi

echo ""
echo "LEG 1 verifier-golden-verdict: ${LEG1_RESULT} (${LEG1_DETAIL})"
echo "LEG 2 planner-child-crd-roundtrip: ${LEG2_RESULT} (${LEG2_DETAIL})"
echo "LEG 3 executor-smoke: ${LEG3_RESULT} (${LEG3_DETAIL})"
echo ""

OVERALL_EXIT=0
if [ "${LEG1_RESULT}" != "PASS" ] || [ "${LEG2_RESULT}" != "PASS" ] || [ "${LEG3_RESULT}" != "PASS" ]; then
  OVERALL_EXIT=1
fi

# --- Record emission ---------------------------------------------------------
if [ -n "${RECORD_OUT}" ]; then
  mkdir -p "$(dirname "${RECORD_OUT}")"
  RUN_DATE="$(date -u +%Y-%m-%d)"
  {
    echo "# Conformance record: ${PROVIDER}"
    echo ""
    echo "vendor: ${PROVIDER}"
    echo "model: ${MODEL}"
    echo "date: ${RUN_DATE}"
    echo "cluster: $(kubectl config current-context 2>/dev/null || echo unknown)"
    echo ""
    echo "LEG: verifier-golden-verdict"
    echo "RESULT: ${LEG1_RESULT}"
    echo "EVIDENCE: ${LEG1_DETAIL}"
    echo ""
    echo "LEG: planner-child-crd-roundtrip"
    echo "RESULT: ${LEG2_RESULT}"
    echo "EVIDENCE: ${LEG2_DETAIL}"
    echo ""
    echo "LEG: executor-smoke"
    echo "RESULT: ${LEG3_RESULT}"
    echo "EVIDENCE: ${LEG3_DETAIL}"
  } > "${RECORD_OUT}"
  echo "record written to ${RECORD_OUT}"
fi

exit "${OVERALL_EXIT}"
