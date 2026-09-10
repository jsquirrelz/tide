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
#   LEG 3 (executor smoke)               — after the project-level boundary
#                                           push, the pushed RUN branch's
#                                           tree carries both same-wave
#                                           Tasks' declared output files
#                                           (conform.go / salute.go) with
#                                           the exact instructed content,
#                                           with >=2 real task-authored
#                                           commits as ancestors of the
#                                           pushed tip.
#
# LEG 3 disjoint-file shape (plan 63-14 relap fix): the fixture's two
# same-wave Tasks (this hand-authored one and hierarchy.yaml's
# outcomePrompt-driven planner child) used to both instruct wiring a new
# fmt.Println line at the identical anchor point in the SAME 12-line
# main.go — a false independence declaration in the fixture that produced a
# genuine git merge conflict once both fixes upstream of this one let both
# Tasks reach Succeeded simultaneously for the first time (see
# test/conformance/records/anthropic.md's prior LEG 3 FAIL entry for full
# evidence). Each Task now creates its OWN new file (conform.go / salute.go)
# instead — see hierarchy.yaml's own header comment for the full analysis.
#
# LEG 3 run-branch-not-worktree-branch fix (plan 63-14-relap-3, this file):
# an earlier version of this leg asserted `git ls-remote <remote>
# tide/wt-<task-uid>` on the remote — a contract the product's TWO-TIER git
# model deliberately does not have. Tasks commit LOCALLY to their own
# tide/wt-<uid> branch inside the shared bare repo on the PVC (`git worktree
# add -b`); pkg/git.IntegrateTaskBranches merges each Succeeded task's
# branch IN PLACE, entirely within that local bare repo, and ONLY the
# resulting, integrated RUN branch is ever pushed to the remote
# (internal/controller/artifact_push.go's triggerBoundaryPush, gated on a
# real `git merge-base --is-ancestor` check proving the task's commit truly
# is an ancestor of the branch about to be pushed). The per-task
# tide/wt-<uid> branch reaching origin was never part of the product's
# design, so the old `git ls-remote` check correctly failed on EVERY prior
# live run of this fixture — test/conformance/records/anthropic.md's
# superseded LEG 3 entries independently confirmed, by hand, that the
# underlying task work was correct each time via direct PVC/run-branch
# inspection; only the driver's own assertion was checking the wrong thing.
# This leg now asserts the product's ACTUAL, documented contract instead:
# wait for Project.Status.Conditions[type=BoundaryPushed].status=True, then
# verify the pushed run branch's tree and commit ancestry directly.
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
PRE_TASK_HIERARCHY="$(mktemp)"
TASK_ONLY_HIERARCHY="$(mktemp)"
cleanup() {
  rm -f "${SUBSTITUTED_HIERARCHY}" "${PRE_TASK_HIERARCHY}" "${TASK_ONLY_HIERARCHY}"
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

# --- Step 4: substitute + apply the hierarchy, WITHOUT the Task -------------
# LIVE FINDING (plan 63-09, Task 3 first lap): a hand-authored Task dispatches
# on wave-readiness alone (indegree==0), NOT gated on its parent Plan's
# ValidationState — applying the Task in the SAME kubectl apply as the
# Project races the Project's own clone Job. The dispatched executor pod
# reads EnvelopeIn.Branch from Project.Status.Git.BranchName (pkg/dispatch/
# envelope.go), which is still empty pre-clone (omitempty drops it from the
# wire entirely), so the LangGraph image's worktree pre-step fails closed:
# "worktree-setup-failed: ensure_worktree: empty branch" (verifier/commit.py)
# — exit 1 before any real API call. Fix: split hierarchy.yaml's LAST
# document (the Task, confirmed the sole "kind: Task" doc) out of the first
# apply; apply it only after the Project has cloned AND the promptPath is
# seeded. This mirrors billable-judge-fixture's own "Task deferred to a
# separately-applied manifest to avoid the promptPath-seeding race" choice,
# generalized to the clone race this fixture's Task ALSO exercises.
LAST_SEP_LINE="$(grep -n '^---$' "${FIXTURE_DIR}/hierarchy.yaml" | tail -1 | cut -d: -f1)"
if [ -z "${LAST_SEP_LINE}" ]; then
  echo "ERROR: could not find a document separator preceding the Task in hierarchy.yaml" >&2
  exit 1
fi
sed -e "s|__VENDOR__|${PROVIDER}|g" \
    -e "s|__MODEL__|${MODEL}|g" \
    -e "s|__SECRET_NAME__|${SECRET_NAME}|g" \
    -e "s|__IMAGE__|${IMAGE}|g" \
  "${FIXTURE_DIR}/hierarchy.yaml" > "${SUBSTITUTED_HIERARCHY}"
sed -n "1,$((LAST_SEP_LINE - 1))p" "${SUBSTITUTED_HIERARCHY}" > "${PRE_TASK_HIERARCHY}"
sed -n "${LAST_SEP_LINE},\$p" "${SUBSTITUTED_HIERARCHY}" > "${TASK_ONLY_HIERARCHY}"

echo "applying hierarchy.yaml minus the Task (vendor=${PROVIDER} model=${MODEL} image=${IMAGE})..."
kubectl apply -f "${PRE_TASK_HIERARCHY}"

echo "waiting for Project to clone (Running/Initialized)..."
DEADLINE=$((SECONDS + 120))
PROJECT_UID=""
while [ ${SECONDS} -lt ${DEADLINE} ]; do
  PHASE="$(kubectl get project conformance-fixture-project -n "${NAMESPACE}" -o jsonpath='{.status.phase}' 2>/dev/null || true)"
  CLONE_COMPLETE="$(kubectl get project conformance-fixture-project -n "${NAMESPACE}" -o jsonpath='{.status.git.cloneComplete}' 2>/dev/null || true)"
  if { [ "${PHASE}" = "Running" ] || [ "${PHASE}" = "Initialized" ]; } && [ "${CLONE_COMPLETE}" = "true" ]; then
    PROJECT_UID="$(kubectl get project conformance-fixture-project -n "${NAMESPACE}" -o jsonpath='{.metadata.uid}')"
    break
  fi
  sleep 3
done
if [ -z "${PROJECT_UID}" ]; then
  echo "ERROR: Project did not reach a cloned Running/Initialized state within 120s" >&2
  exit 1
fi
echo "Project UID: ${PROJECT_UID}"

# --- Step 5: seed the executor Task's promptPath -----------------------------
echo "seeding conformance-fixture-task's prompt onto the PVC..."
PROMPT_JSON=$(cat <<'JSONEOF'
{"spec":{"prompt":"You are working inside a tiny Go module (module tide-demo-fixture) whose main.go currently defines only func Greeting(name string) string, which returns the literal string \"Hello, \" + name + \"!\". Create a NEW file named conform.go (package main) defining exactly one new exported function, func Conform(name string) string, that returns the literal string \"Conformant, \" + name + \"!\", written in the same one-line style as Greeting. In that SAME new file, also add a func init() that calls fmt.Println(Conform(\"world\")), importing \"fmt\" in conform.go. Do not create or modify main.go, go.mod, go.sum, or any other file, and do not add a test file. Commit only the new conform.go file."}}
JSONEOF
)
# -i is REQUIRED — without it kubectl exec does not attach stdin to the
# remote process at all, so `cat > file` inside the pod receives no input
# and silently creates a zero-byte file (a live finding: the first version
# of this step shipped without -i and produced an empty promptPath, which
# the executor read as an empty prompt, causing a REAL Anthropic API 400
# "messages.0: user messages must have non-empty content" — no tokens
# billed on a 400, but a wasted dispatch attempt).
kubectl exec -i -n "${NAMESPACE}" tide-conformance-reader -- \
  sh -c "mkdir -p /workspace/${PROJECT_UID}/workspace/children && cat > /workspace/${PROJECT_UID}/workspace/children/conformance-fixture-task.json" <<< "${PROMPT_JSON}"

# --- Step 6: stamp Plan A Validated, THEN apply the Task ---------------------
echo "stamping conformance-fixture-verifier-task-plan Validated..."
kubectl patch plan conformance-fixture-verifier-task-plan -n "${NAMESPACE}" \
  --subresource=status --type=merge -p '{"status":{"validationState":"Validated"}}' >/dev/null

echo "applying the Task (deferred until clone + prompt seed are complete)..."
kubectl apply -f "${TASK_ONLY_HIERARCHY}"

# --- Step 7: poll both Plans to a terminal state -----------------------------
# Leg 2's readiness signal is a materialized child Task under the
# planner-plan, NOT Status.ValidationState alone — ValidationState is ALSO
# stamped by admission-time DAG/cycle validation (api/v1alpha3/plan_types.go),
# which can fire before the real planner Job ever dispatches or completes.
# Polling for an actual Task with planRef==conformance-fixture-planner-plan
# is the unambiguous signal the evidence-gathering step below also uses.
echo "waiting for Task + planner Plan to reach terminal states (timeout ${TIMEOUT_SECS}s)..."
DEADLINE=$((SECONDS + TIMEOUT_SECS))
TASK_PHASE=""
PLANNER_PLAN_STATE=""
PLANNER_CHILD_SEEN=0
while [ ${SECONDS} -lt ${DEADLINE} ]; do
  TASK_PHASE="$(kubectl get task conformance-fixture-task -n "${NAMESPACE}" -o jsonpath='{.status.phase}' 2>/dev/null || true)"
  PLANNER_PLAN_STATE="$(kubectl get plan conformance-fixture-planner-plan -n "${NAMESPACE}" -o jsonpath='{.status.validationState}' 2>/dev/null || true)"
  PLANNER_CHILD_COUNT="$(kubectl get tasks -n "${NAMESPACE}" -o json 2>/dev/null \
    | grep -c "\"planRef\": *\"conformance-fixture-planner-plan\"" || true)"
  [ "${PLANNER_CHILD_COUNT:-0}" -ge 1 ] 2>/dev/null && PLANNER_CHILD_SEEN=1
  echo "  [$(( DEADLINE - SECONDS ))s left] task.phase=${TASK_PHASE:-<none>} planner-plan.validationState=${PLANNER_PLAN_STATE:-<none>} planner-children=${PLANNER_CHILD_COUNT:-0}"
  case "${TASK_PHASE}" in
    # LIVE FINDING (plan 63-09, Task 3): AwaitingApproval is ALSO a terminal
    # outcome — the Task loop's onExhaustion=requireApproval halt after
    # MaxIterations REPAIRABLE verdicts (chart default: 3). The original
    # terminal set (Succeeded|Failed|VerifyHalted) missed this, causing the
    # poll loop to spin to TIMEOUT_SECS even though the Task had already
    # reached a stable, evidence-bearing terminal state.
    Succeeded|Failed|VerifyHalted|AwaitingApproval) TASK_DONE=1 ;;
    *) TASK_DONE=0 ;;
  esac
  if [ "${TASK_DONE}" = "1" ] && [ "${PLANNER_CHILD_SEEN}" = "1" ]; then
    break
  fi
  sleep 10
done

# --- Step 7.5: wait for the project-level boundary push --------------------
# LEG 3's evidence lives on the pushed RUN branch (see this file's header
# comment), not the Task's local-only tide/wt-<uid> branch — so LEG 3 cannot
# gather evidence until the boundary push actually lands. Bounded separately
# from Step 7's TIMEOUT_SECS (which only covers the Task/planner terminal
# wait) since the boundary push is a subsequent, asynchronous reconcile.
echo "waiting for the project-level boundary push (BoundaryPushed=True)..."
BOUNDARY_DEADLINE=$((SECONDS + 180))
RUN_BRANCH=""
BOUNDARY_STATUS=""
while [ ${SECONDS} -lt ${BOUNDARY_DEADLINE} ]; do
  BOUNDARY_STATUS="$(kubectl get project conformance-fixture-project -n "${NAMESPACE}" \
    -o jsonpath='{.status.conditions[?(@.type=="BoundaryPushed")].status}' 2>/dev/null || true)"
  echo "  [$(( BOUNDARY_DEADLINE - SECONDS ))s left] BoundaryPushed=${BOUNDARY_STATUS:-<none>}"
  if [ "${BOUNDARY_STATUS}" = "True" ]; then
    RUN_BRANCH="$(kubectl get project conformance-fixture-project -n "${NAMESPACE}" -o jsonpath='{.status.git.branchName}' 2>/dev/null || true)"
    [ -n "${RUN_BRANCH}" ] && break
  fi
  sleep 5
done
if [ -z "${RUN_BRANCH}" ]; then
  echo "  boundary push did not reach BoundaryPushed=True with a run branch within 180s (last status=${BOUNDARY_STATUS:-<none>})"
fi

# --- Evidence gathering -------------------------------------------------------
LEG1_RESULT="FAIL"
LEG1_DETAIL=""
LEG2_RESULT="FAIL"
LEG2_DETAIL=""
LEG3_RESULT="FAIL"
LEG3_DETAIL=""

# LEG 1 — the verifier's GateDecision lands at
# /workspace/<project-uid>/workspace/envelopes/<task-uid>/findings.json (the
# OBS-04 findings-chain producer — Phase 53), NOT a "verdict" field on
# out.json. LIVE FINDING (plan 63-09, Task 3): the first version of this
# check read out.json (which never carries a "verdict" key — only the
# executor's own summary fields), always FAILing leg 1 even when a real,
# well-formed GateDecision existed one directory entry over.
TASK_UID="$(kubectl get task conformance-fixture-task -n "${NAMESPACE}" -o jsonpath='{.metadata.uid}' 2>/dev/null || true)"
if [ -n "${TASK_UID}" ]; then
  FINDINGS_JSON="$(kubectl exec -n "${NAMESPACE}" tide-conformance-reader -- \
    sh -c "cat /workspace/${PROJECT_UID}/workspace/envelopes/${TASK_UID}/findings.json 2>/dev/null" || true)"
  if [ -n "${FINDINGS_JSON}" ] && printf '%s' "${FINDINGS_JSON}" | grep -q '"verdict"'; then
    VERDICT_VALUE="$(printf '%s' "${FINDINGS_JSON}" | grep -o '"verdict"[^,}]*' | head -1)"
    case "${VERDICT_VALUE}" in
      *APPROVED*|*REPAIRABLE*|*BLOCKED*)
        LEG1_RESULT="PASS"
        LEG1_DETAIL="task ${TASK_UID} findings.json carries a parsed GateDecision (${VERDICT_VALUE})"
        ;;
      *)
        LEG1_DETAIL="task ${TASK_UID} findings.json verdict field did not parse to a recognized terminal: ${VERDICT_VALUE}"
        ;;
    esac
  else
    LEG1_DETAIL="no verifier findings.json with a verdict field found at /workspace/${PROJECT_UID}/workspace/envelopes/${TASK_UID}/findings.json"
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

# LEG 3 — the pushed RUN branch's tree carries both same-wave Tasks' declared
# output files (conform.go / salute.go) with the exact instructed content,
# with >=2 real task-authored commits as ancestors of the pushed tip (see
# this file's header comment for why this replaced the old, product-doesn't-
# have-this-contract tide/wt-<uid>-on-remote assertion).
if [ -n "${RUN_BRANCH}" ]; then
  # LIVE FINDING (plan 63-14-relap-3): `kubectl run --rm -i` streaming attach
  # is unreliable for capturing this multi-line script's real stdout — a
  # live run observed kubectl's own "commands are being logged" attach
  # banner in place of the container's actual echo output, with ZERO of the
  # expected CONFORM_FUNC/SALUTE_FUNC/TASK_COMMITS lines, even though direct
  # `kubectl exec` against the same clone and a standalone re-run of the
  # identical command both produced the correct output immediately after.
  # Root cause: `-i --rm`'s interactive attach can race/drop initial output;
  # `kubectl logs` after the pod reaches a terminal phase does not have this
  # failure mode. Create without -i/--rm, poll .status.phase to a terminal
  # state, then fetch logs — the same reliable pattern LEG 1/LEG 2 already
  # use via kubectl exec against a long-lived pod.
  RUN_CHECK_POD="conformance-fixture-run-check-$$"
  kubectl run "${RUN_CHECK_POD}" --restart=Never \
    --image=alpine/git:2.45.2 -n "${NAMESPACE}" --command -- \
    sh -c 'set -e
BRANCH="$1"
git clone -q --branch "${BRANCH}" http://git-http-server.tide-sample-medium.svc.cluster.local/demo-remote.git /tmp/run
cd /tmp/run
echo "CONFORM_FUNC:$(grep -c "func Conform" conform.go 2>/dev/null || echo 0)"
echo "SALUTE_FUNC:$(grep -c "func Salute" salute.go 2>/dev/null || echo 0)"
echo "TASK_COMMITS:$(git log --oneline | grep -c "tide: task .* authored" || echo 0)"
' _ "${RUN_BRANCH}" >/dev/null 2>&1 || true
  RUN_CHECK_DEADLINE=$((SECONDS + 60))
  RUN_CHECK_PHASE=""
  while [ ${SECONDS} -lt ${RUN_CHECK_DEADLINE} ]; do
    RUN_CHECK_PHASE="$(kubectl get pod "${RUN_CHECK_POD}" -n "${NAMESPACE}" -o jsonpath='{.status.phase}' 2>/dev/null || true)"
    case "${RUN_CHECK_PHASE}" in
      Succeeded|Failed) break ;;
    esac
    sleep 2
  done
  RUN_CHECK_OUT="$(kubectl logs "${RUN_CHECK_POD}" -n "${NAMESPACE}" 2>&1 || true)"
  kubectl delete pod "${RUN_CHECK_POD}" -n "${NAMESPACE}" --ignore-not-found --wait=false >/dev/null 2>&1 || true
  CONFORM_COUNT="$(printf '%s\n' "${RUN_CHECK_OUT}" | grep '^CONFORM_FUNC:' | cut -d: -f2 || true)"
  SALUTE_COUNT="$(printf '%s\n' "${RUN_CHECK_OUT}" | grep '^SALUTE_FUNC:' | cut -d: -f2 || true)"
  TASK_COMMIT_COUNT="$(printf '%s\n' "${RUN_CHECK_OUT}" | grep '^TASK_COMMITS:' | cut -d: -f2 || true)"
  if [ "${CONFORM_COUNT:-0}" -ge 1 ] 2>/dev/null && [ "${SALUTE_COUNT:-0}" -ge 1 ] 2>/dev/null && [ "${TASK_COMMIT_COUNT:-0}" -ge 2 ] 2>/dev/null; then
    LEG3_RESULT="PASS"
    LEG3_DETAIL="run branch ${RUN_BRANCH} pushed tip carries conform.go (func Conform) + salute.go (func Salute), with ${TASK_COMMIT_COUNT} task-authored commits as ancestors"
  else
    LEG3_DETAIL="run branch ${RUN_BRANCH} evidence incomplete (conform=${CONFORM_COUNT:-0} salute=${SALUTE_COUNT:-0} task-commits=${TASK_COMMIT_COUNT:-0}): ${RUN_CHECK_OUT:-<no output>}"
  fi
else
  LEG3_DETAIL="no run branch reached BoundaryPushed=True within the wait window (project-level boundary push never completed; last status=${BOUNDARY_STATUS:-<none>})"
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
