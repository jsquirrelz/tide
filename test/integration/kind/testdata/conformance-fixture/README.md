# conformance-fixture — PROV-03's three-leg live conformance driver fixture

Plan 63-09. Proves a single named vendor (Anthropic or OpenAI, chosen at
apply time) produces conformant structured output across the three D-14
legs — a verifier golden verdict, a planner child-CRD emission round-trip,
and an executor smoke — dispatched through the REAL controller -> Job ->
credproxy-sidecar -> `tide-langgraph-verifier` image path (D-16).

Driven end-to-end by `hack/scripts/conformance-provider.sh` (via
`make conformance-provider PROVIDER=<vendor> MODEL=<model>`). This README
documents the same steps that script automates, for manual reproduction or
debugging, and mirrors the numbered apply-order convention established by
`test/integration/kind/testdata/verify-panel-fixture/namespace.yaml` and
`shadow-pair-task-rung/README.md`.

## Files

| File | Purpose |
|------|---------|
| `namespace.yaml` | Namespace + `tide-projects` PVC + PVC-prewarm Pod + a PVC-mounted reader Pod (used to read each leg's real evidence off the shared workspace) + per-namespace `tide-subagent`/`tide-push`/`tide-reporter` ServiceAccounts/Roles/RoleBindings. |
| `hierarchy.yaml` | Project + Milestone + Phase + two Plans + one Task. `__VENDOR__`/`__MODEL__`/`__SECRET_NAME__` are substituted at apply time. |

## Prerequisites (NOT automated by this directory — the Makefile target's own prerequisite)

A kind cluster with the chart already installed from images built at HEAD
(controller, `tide-reporter`, `tide-langgraph-verifier`, `credproxy`,
`tide-push`, plus `tide-demo-init`/`tide-git-http-server` for the reused
`examples/projects/medium` git remote). Example:

```sh
kind create cluster --name tide-conformance
kubectl apply -f config/crd/bases/
helm upgrade --install tide charts/tide -n tide-system --create-namespace \
  --set controllerManager.manager.image.{repository=controller,tag=test,pullPolicy=IfNotPresent} \
  --set images.{claudeSubagent,credProxy,tideReporter,tideImport,tideLanggraph,tideLanggraphVerifier,tidePush}.tag=test \
  --set workspaces.pvc.accessModes='{ReadWriteOnce}' --set dashboard.enabled=false --wait --timeout 5m
```

No `--set subagent.*` overrides are needed at helm-install time — every
vendor/model/secret-name knob this fixture exercises lives on the Project CR
itself (`hierarchy.yaml`), substituted per invocation. The chart's own
default `subagent.verify.levels.task.enabled=true` already turns leg 1's
verifier dispatch on; `resolveVerifierVendor`/`resolveVerifierModel`
(`internal/controller/dispatch_helpers.go`) fall through to the SAME
`ResolveProvider(project, "task", ...)` call the executor uses, so the one
CR-level `Spec.Subagent.Vendor`/`.Model` override covers all three legs.

## Apply order

0. Ensure `examples/projects/medium`'s namespace, `demo-remote-pvc.yaml`,
   `demo-remote-init-job.yaml`, and `git-http-server-deployment.yaml` are
   already applied in this cluster (in that directory's own documented
   order) — this fixture's `targetRepo` depends on that Service existing.

1. `kubectl apply -f namespace.yaml`

   ```sh
   kubectl wait --for=jsonpath='{.status.phase}'=Succeeded \
     pod/tide-pvc-warmup -n tide-conformance-fixture --timeout=60s || true
   kubectl delete pod tide-pvc-warmup -n tide-conformance-fixture --ignore-not-found
   kubectl wait --for=condition=Ready pod/tide-conformance-reader \
     -n tide-conformance-fixture --timeout=60s
   ```

2. Mirror the cluster-unique signing-key Secret from `tide-system`:

   ```sh
   SIGNING_KEY=$(kubectl get secret tide-signing-key -n tide-system \
     -o jsonpath='{.data.TIDE_SIGNING_KEY}')
   kubectl apply -f - <<EOF
   apiVersion: v1
   kind: Secret
   metadata:
     name: tide-signing-key
     namespace: tide-conformance-fixture
   type: Opaque
   data:
     TIDE_SIGNING_KEY: ${SIGNING_KEY}
   EOF
   ```

3. Deploy the REAL provider credential under the vendor-specific Secret name
   (NEVER commit or echo the key; source is `~/.tide/<vendor>.key`, outside
   the repo — the driver script's own key-file guard refuses to run before
   this step if that file is absent or empty):

   ```sh
   VENDOR=anthropic   # or: openai
   MODEL=claude-haiku-4-5   # or an OpenAI model id, per D-06 no baked default
   SECRET_NAME="tide-secrets-${VENDOR}"
   KEY_ENV_NAME="ANTHROPIC_API_KEY"   # OPENAI_API_KEY for the openai lap
   kubectl create secret generic "${SECRET_NAME}" \
     --from-literal="${KEY_ENV_NAME}=$(cat ~/.tide/${VENDOR}.key)" \
     --from-literal=GIT_PAT="" \
     -n tide-conformance-fixture
   ```

4. Substitute and apply the hierarchy:

   ```sh
   sed -e "s|__VENDOR__|${VENDOR}|" -e "s|__MODEL__|${MODEL}|" \
       -e "s|__SECRET_NAME__|${SECRET_NAME}|" \
     hierarchy.yaml | kubectl apply -f -
   ```

   Confirm the Project's clone Job completes and `Status.Phase` reaches
   `Running`/`Initialized` before continuing.

5. Seed the executor Task's prompt onto the now-real per-Project PVC subpath
   (the `promptPath` file `internal/subagent`'s in-pod reader consumes):

   ```sh
   PROJECT_UID=$(kubectl get project conformance-fixture-project \
     -n tide-conformance-fixture -o jsonpath='{.metadata.uid}')
   PROMPT_JSON=$(jq -n '{"spec":{"prompt":"You are working inside a tiny Go module (module tide-demo-fixture) whose main.go currently defines only func Greeting(name string) string, which returns the literal string \"Hello, \" + name + \"!\". Create a NEW file named conform.go (package main) defining exactly one new exported function, func Conform(name string) string, that returns the literal string \"Conformant, \" + name + \"!\", written in the same one-line style as Greeting. In that SAME new file, also add a func init() that calls fmt.Println(Conform(\"world\")), importing \"fmt\" in conform.go. Do not create or modify main.go, go.mod, go.sum, or any other file, and do not add a test file. Commit only the new conform.go file."}}')
   kubectl exec -n tide-conformance-fixture tide-conformance-reader -- \
     sh -c "mkdir -p /workspace/${PROJECT_UID}/workspace/children && cat > /workspace/${PROJECT_UID}/workspace/children/conformance-fixture-task.json" <<< "${PROMPT_JSON}"
   ```

6. Stamp Plan A (the hand-authored Task's owning Plan) `Validated` — a
   directly-applied Plan runs no planner Job, so it never gets the stamp a
   real planner completion applies, and `reconcileWaveMaterialization`
   refuses to dispatch the Task until this is set. Applying it only NOW,
   after step 5's seed completes, removes the promptPath-seeding race
   entirely (mirrors `verify-panel-fixture/hierarchy.yaml`'s identical
   reasoning):

   ```sh
   kubectl patch plan conformance-fixture-verifier-task-plan \
     -n tide-conformance-fixture --subresource=status --type=merge \
     -p '{"status":{"validationState":"Validated"}}'
   ```

   Plan B (`conformance-fixture-planner-plan`) is deliberately left
   un-patched — its ordinary planner Job dispatches on its own (leg 2), and
   the REAL planner-completion path stamps its `ValidationState` when it
   materializes children.

7. Drive both Plans to a terminal state and capture evidence:

   - **Leg 1 (verifier):**
     `kubectl get task conformance-fixture-task -n tide-conformance-fixture`
     reaches `Succeeded` (or a terminal halt); its independent verifier Job
     (`kubectl get jobs -l tideproject.k8s/role=verifier -n tide-conformance-fixture`)
     ran and produced a `GateDecision`-shaped verdict — read the raw
     envelope off the shared PVC via the reader Pod (workspace layout is
     `/workspace/<project-uid>/workspace/envelopes/<task-uid>/out.json`,
     `internal/dispatch/podjob/backend.go`):
     `kubectl exec -n tide-conformance-fixture tide-conformance-reader -- \
     find /workspace/${PROJECT_UID}/workspace/envelopes -name out.json`.

   - **Leg 3 (executor):** TIDE's two-tier git model never pushes a task's
     own `tide/wt-<uid>` branch (`pkg/git.TaskBranchName`) to the remote —
     it is local to the shared bare repo on the PVC, merged in place by
     `pkg/git.IntegrateTaskBranches`. Only the resulting, integrated run
     branch is ever pushed (`internal/controller/artifact_push.go`'s
     `triggerBoundaryPush`, gated on a real `git merge-base --is-ancestor`
     check). Wait for `Project.Status.Conditions[type=BoundaryPushed].status`
     to reach `True`, read `Project.Status.Git.BranchName`, then clone that
     branch from the remote and confirm both `conform.go` (`func Conform`)
     and `salute.go` (`func Salute`) are present with the exact instructed
     content and that `git log --oneline` on that branch's tip shows >=2
     `tide: task <uid> authored` commits as ancestors.

   - **Leg 2 (planner):**
     `kubectl get tasks -n tide-conformance-fixture -l tideproject.k8s/project=conformance-fixture-project`
     shows a materialized child Task under `conformance-fixture-planner-plan`
     (its `planRef`), schema-valid (`filesTouched`/`declaredOutputPaths`
     present). The Plan's own `Status.ChildCount`/`Status.ValidationState`
     confirm the reporter materialized it for real.

8. Teardown (constrained-VM recipe — never leave a cluster running):

   ```sh
   kind delete cluster --name tide-conformance
   ```

## Reusing this fixture for another vendor

Re-run steps 3-8 with `VENDOR=openai`, a real OpenAI model id (D-06: no
baked default — pick one explicitly), and `KEY_ENV_NAME=OPENAI_API_KEY`.
Steps 0-2 (the git remote, the namespace's static resources, the
signing-key mirror) are vendor-independent and do not need repeating within
the same cluster lifetime, but the constrained-VM recipe (CLAUDE.md) still
calls for a fresh cluster per heavy run — so in practice every invocation
starts from step 0 on a newly created cluster.
