# reduce-langgraph-fixture — MIG-06's live reduce proof on the LangGraph image

Plan 63-11 Task 1. Proves a real tidepool judge/reduce dispatch — TWO
siblings plus ONE judge reduce, all resolving to the LangGraph image, no CLI
subagent pin anywhere — selects a winner through the REAL controller ->
Job -> credproxy-sidecar -> `tide-langgraph-verifier` image path (D-16), and
that winner reaches the controller's `handleTidepoolJudgeCompletion` read
path. This is the gate on `charts/tide/values.yaml`'s default-image flip
(Task 2 of this same plan).

Mirrors the numbered apply-order convention established by
`billable-judge-fixture/namespace.yaml` (the config-declared tidepool
precedent) and `conformance-fixture/README.md` (the LangGraph-dispatch,
two-file-fixture precedent this README follows most closely).

## Files

| File | Purpose |
|------|---------|
| `namespace.yaml` | Namespace + `tide-projects` PVC + PVC-prewarm Pod + a PVC-mounted reader/seeder Pod + per-namespace `tide-subagent`/`tide-push` ServiceAccounts/Role/RoleBinding. |
| `hierarchy.yaml` | Project + Milestone + Phase + Plan + ONE config-declared tidepool Task (`spec.tidepool.n: 2`, `.reduce.strategy: judge`) — auto-expands into 2 siblings + the reduce CR. `Project.Spec.Subagent.Levels.Task.Image` pins the LangGraph image for both. |

No `tide-reporter` ServiceAccount here (unlike `conformance-fixture/`) — this
fixture hand-authors its whole hierarchy including the Task, so no planner
Job ever dispatches and no reporter Job ever needs to materialize children
from an `out.json`; mirrors `billable-judge-fixture/`'s identical reasoning.

## Prerequisites (NOT automated by this directory)

A fresh kind cluster with the chart installed from images built at HEAD
(controller, `tide-langgraph-verifier`, `credproxy`, `tide-push`) — the
constrained-VM recipe (CLAUDE.md): delete any existing cluster, create and
pre-warm a new one, build+load images, install, apply, observe, tear down.

```sh
kind delete cluster --name tide-reduce-langgraph || true
kind create cluster --name tide-reduce-langgraph
kubectl cluster-info --context kind-tide-reduce-langgraph

TAG=test
docker build -t ghcr.io/jsquirrelz/tide-controller:${TAG} -f Dockerfile .
docker build -t ghcr.io/jsquirrelz/tide-langgraph-verifier:${TAG} -f cmd/tide-langgraph-verifier/Dockerfile .
docker build -t ghcr.io/jsquirrelz/tide-credproxy:${TAG} -f images/credproxy/Dockerfile .
docker build -t ghcr.io/jsquirrelz/tide-push:${TAG} -f images/tide-push/Dockerfile .
for img in tide-controller tide-langgraph-verifier tide-credproxy tide-push; do
  kind load docker-image "ghcr.io/jsquirrelz/${img}:${TAG}" --name tide-reduce-langgraph
done

# Record pre-spend digests (acceptance criterion — copy into RESULT.md):
docker inspect --format '{{.Id}}' ghcr.io/jsquirrelz/tide-langgraph-verifier:${TAG}
docker inspect --format '{{.Id}}' ghcr.io/jsquirrelz/tide-controller:${TAG}

kubectl apply -f config/crd/bases/
helm upgrade --install tide charts/tide -n tide-system --create-namespace \
  --set controllerManager.manager.image.repository=ghcr.io/jsquirrelz/tide-controller \
  --set controllerManager.manager.image.tag=${TAG} \
  --set controllerManager.manager.image.pullPolicy=IfNotPresent \
  --set images.credProxy.tag=${TAG} --set images.tidePush.tag=${TAG} \
  --set images.tideLanggraph.tag=${TAG} --set images.tideLanggraphVerifier.tag=${TAG} \
  --set workspaces.pvc.accessModes='{ReadWriteOnce}' --set dashboard.enabled=false \
  --wait --timeout 5m
```

`subagent.defaults.image` stays at the chart's CLI-image default at this
point in the phase (Task 1 runs BEFORE Task 2's flip) — irrelevant here
since `hierarchy.yaml`'s `Levels.task.image` override always wins for this
Project's task-level dispatches, the only level this fixture exercises.

## Apply order

0. Ensure `examples/projects/medium`'s namespace, `demo-remote-pvc.yaml`,
   `demo-remote-init-job.yaml`, and `git-http-server-deployment.yaml` are
   already applied in this cluster (in that directory's own documented
   order) — this fixture's `targetRepo` depends on that Service existing.

1. `kubectl apply -f namespace.yaml`

   ```sh
   kubectl wait --for=jsonpath='{.status.phase}'=Succeeded \
     pod/tide-pvc-warmup -n tide-reduce-langgraph-fixture --timeout=60s || true
   kubectl delete pod tide-pvc-warmup -n tide-reduce-langgraph-fixture --ignore-not-found
   kubectl wait --for=condition=Ready pod/tide-reduce-langgraph-reader \
     -n tide-reduce-langgraph-fixture --timeout=60s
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
     namespace: tide-reduce-langgraph-fixture
   type: Opaque
   data:
     TIDE_SIGNING_KEY: ${SIGNING_KEY}
   EOF
   ```

3. Deploy the REAL provider credential (NEVER commit or echo the key; source
   is `~/.tide/anthropic.key`, outside the repo):

   ```sh
   kubectl create secret generic tide-secrets \
     --from-literal=ANTHROPIC_API_KEY="$(cat ~/.tide/anthropic.key)" \
     --from-literal=GIT_PAT="" \
     -n tide-reduce-langgraph-fixture
   ```

   (`GIT_PAT=""` is safe to commit as a literal empty string — anonymous
   push against the medium sample's git-http-server, same pattern
   `examples/projects/medium/project.yaml` and `billable-judge-fixture/`
   use.)

4. Apply the Project/Milestone/Phase/Plan WITHOUT the Task yet — the
   config-declared tidepool Task dispatches the instant it exists
   (`expandConfigDeclaredTidepool` runs inside `TaskReconciler`'s own
   reconcile loop, NOT gated by `Status.ValidationState` the way an
   ordinary planner-emitted Task is), and racing it against the Project's
   own clone Job produces a real `worktree-setup-failed: empty branch`
   failure (confirmed live — see `hierarchy.yaml`'s own header comment):

   ```sh
   yq eval-all 'select(.kind != "Task")' hierarchy.yaml | kubectl apply -f -
   ```

   Confirm the Project's clone Job completes and `Status.Phase` reaches
   `Running`/`Initialized` before continuing — the real committing shape
   needs a real clone of the demo-remote fixture on the shared PVC before
   any Task branch can be created off it.

4a. Delete the rogue milestone/phase/plan-level authoring Jobs the Project/
    Milestone/Phase reconcilers dispatch unconditionally on every fresh
    apply (the "Rogue-Job" phenomenon, `.planning/STATE.md`) — IMMEDIATELY,
    before they can spend real money against the chart's still-CLI default
    image (confirmed live: left running once, cost ~$0.91 before being
    caught):

   ```sh
   kubectl get jobs -n tide-reduce-langgraph-fixture \
     -o jsonpath='{range .items[?(@.status.active==1)]}{.metadata.name}{"\n"}{end}' \
     | xargs -r -n1 kubectl delete job -n tide-reduce-langgraph-fixture --ignore-not-found
   ```

   Repeat once or twice a few seconds apart — the Project/Milestone/Phase
   reconcilers may re-dispatch a fresh rogue Job on the next reconcile pass
   until this fixture's own Task exists and the hierarchy reaches a
   terminal-enough state that no reconciler considers itself un-authored
   anymore.

5. Seed the shared executor prompt onto the now-real per-Project PVC
   subpath (the `promptPath` file both siblings AND the reduce CR's own
   deep-copied Spec point at):

   ```sh
   PROJECT_UID=$(kubectl get project reduce-langgraph-fixture-project \
     -n tide-reduce-langgraph-fixture -o jsonpath='{.metadata.uid}')
   PROMPT_JSON=$(jq -n '{"spec":{"prompt":"You are working inside a tiny Go module (module tide-demo-fixture) whose main.go currently defines only func Greeting(name string) string, which returns the literal string \"Hello, \" + name + \"!\". Add exactly one new exported function, func Ebb(name string) string, that returns the literal string \"Ebb, \" + name + \"!\", written in the same one-line style as Greeting. Update func main() to also call fmt.Println(Ebb(\"world\")) on a new line immediately after the existing Greeting print. Do not modify go.mod, go.sum, or any other file, and do not add a test file. Commit only the change to main.go."}}')
   kubectl exec -n tide-reduce-langgraph-fixture -i tide-reduce-langgraph-reader -- \
     sh -c "mkdir -p /workspace/${PROJECT_UID}/workspace/children && cat > /workspace/${PROJECT_UID}/workspace/children/reduce-langgraph-fixture-task.json" <<< "${PROMPT_JSON}"
   ```

   (`-i` is REQUIRED — omitting it silently attaches no stdin and writes a
   0-byte file with exit code 0, no error; confirmed live in this proof's
   own first attempt.)

6. Stamp `ValidationState=Validated` on the Plan (REQUIRED for the Plan's
   OWN succession/winner-integration bookkeeping once the group settles —
   a directly-applied Plan runs no planner Job, so it never gets the stamp
   `handlePlannerJobCompletion` applies on real planner completion; this
   does NOT gate the config-declared Task's own dispatch, see step 7's own
   note, but apply it now regardless, after step 5's seed completes,
   removing the promptPath-seeding race entirely for any ordinary
   materialization path):

   ```sh
   kubectl patch plan reduce-langgraph-fixture-plan -n tide-reduce-langgraph-fixture \
     --subresource=status --type=merge \
     -p '{"status":{"validationState":"Validated"}}'
   ```

7. Apply the Task now that the clone has completed and the prompt is
   seeded (step 4's split — this is the piece withheld from step 4):

   ```sh
   yq eval-all 'select(.kind == "Task")' hierarchy.yaml | kubectl apply -f -
   ```

   Repeat step 4a's rogue-Job sweep once more — the Task's own existence
   can trigger one more planner-dispatch reconsideration on the owning
   Plan before `expandConfigDeclaredTidepool` claims it.

8. Drive to completion and capture evidence:

   - Watch the group expand and both siblings + the reduce CR reach a
     terminal phase:
     ```sh
     kubectl get tasks -n tide-reduce-langgraph-fixture -w
     ```
   - Read the reduce Task's real `out.json` off the shared PVC (the
     `reduce.winner` field, plus zero-tools evidence if the image surfaces
     it in the rendered prompt/response):
     ```sh
     kubectl exec -n tide-reduce-langgraph-fixture tide-reduce-langgraph-reader -- \
       find /workspace/${PROJECT_UID}/workspace/envelopes -name out.json
     kubectl exec -n tide-reduce-langgraph-fixture tide-reduce-langgraph-reader -- \
       cat /workspace/${PROJECT_UID}/workspace/envelopes/<reduce-task-uid>/out.json
     ```
   - Read the reduce Job's termination message (the `reduceWinner` field —
     the second, independent channel T-63-11-05 requires):
     ```sh
     kubectl get job -n tide-reduce-langgraph-fixture \
       -l tideproject.k8s/task=reduce-langgraph-fixture-reduce -o yaml
     ```
   - Confirm the winning sibling is labeled and the reduce CR reached
     `Succeeded`:
     ```sh
     kubectl get task reduce-langgraph-fixture-reduce -n tide-reduce-langgraph-fixture -o yaml
     ```
   - Capture the observed spend:
     ```sh
     kubectl get project reduce-langgraph-fixture-project -n tide-reduce-langgraph-fixture \
       -o jsonpath='{.status.budget}'
     ```

9. Teardown (constrained-VM recipe — never leave a cluster running):

   ```sh
   kind delete cluster --name tide-reduce-langgraph
   ```
