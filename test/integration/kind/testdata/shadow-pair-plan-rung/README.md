# shadow-pair-plan-rung — the plan-rung shadow-pair fixture

**HISTORICAL (Phase 63 D-02):** the CLI-backed subagent image this fixture
shadow-paired against the LangGraph candidate was removed once every rung
promoted (the plan rung cleared its floor 2026-07-30, per the decision doc's
Parity Table). The apply sequence below can no longer run end-to-end as
written — Step 3's substitution instructs an image that no longer builds
from source. The directory is preserved as the historical record of the
plan rung's promotion evidence, not as a currently-runnable fixture.

Plan 57-14, Task 1. The reusable rung fixture: a Project scoped to the
existing `examples/projects/medium` in-cluster git remote, an N=2 tidepool
Task carrying group-level `rung: plan` plus `siblingOverrides` (index 0 =
the CLI subagent image, index 1 = the LangGraph unified image), and a
`SystemCandidate`/`SystemExperiment` pair that judges the pair's cheap-tier
mechanics lap output.

This directory intentionally does NOT include its own git-http-server /
demo-remote-init plumbing — it reuses `examples/projects/medium`'s
already-shipped, permanent in-cluster git remote (namespace
`tide-sample-medium`) rather than duplicating a throwaway copy. See
`project.yaml`'s header comment.

## Files

| File | Purpose |
|------|---------|
| `project.yaml` | Namespace + workspace PVC + provider Secret (stub key, static-checks only) + Project + hand-authored Milestone/Phase/Plan. `spec.subagent.levels.plan.image` is pinned to the pre-promotion CLI image. |
| `fixture-prompt.md` | The plan-level decomposition prompt BOTH siblings run, rendered into `plan_planner.tmpl`'s "Original prompt:" section. Enumerates three named, checkable deliverables. |
| `tidepool-task.yaml` | The single config-declared reduce-shaped Task: `n: 2`, `rung: plan`, `siblingOverrides` (CLI / LangGraph images), `reduce: {strategy: quorum, minSuccess: 2}`. The controller auto-expands this into the two sibling Tasks — no sibling YAML to hand-author. |
| `system-candidate.yaml` | The `SystemCandidate` (`kind: runtime`, `target: {level: plan, field: image, value: <LangGraph image>}`) this pair's output feeds into evidence for. |
| `system-experiment.yaml` | The `SystemExperiment` with `shadowPair: {tidepoolGroup: shadow-pair-plan-rung-reduce, rung: plan}` — renders the floor-semantics evaluator prompt (an absolute floor, never a contest). `spec.baseline.ref` is a placeholder filled in from the CLI sibling's actual committed branch after the pair completes. |

## Apply order

1. Ensure `examples/projects/medium`'s namespace, `demo-remote-pvc.yaml`,
   `demo-remote-init-job.yaml`, and `git-http-server-deployment.yaml` are
   already applied in this cluster (in that directory's own documented
   order) — this fixture's `targetRepo` depends on that Service existing.

2. Apply `per-namespace-resources.yaml` (ServiceAccounts + Roles/
   RoleBindings for `tide-subagent`/`tide-push`/`tide-reporter` in THIS
   fixture's own namespace — the chart only provisions these in
   `tide-system`). Also mirror the signing-key Secret:

   ```sh
   kubectl apply -f per-namespace-resources.yaml
   SIGNING_KEY=$(kubectl get secret tide-signing-key -n tide-system \
     -o jsonpath='{.data.TIDE_SIGNING_KEY}')
   kubectl apply -f - <<EOF
   apiVersion: v1
   kind: Secret
   metadata:
     name: tide-signing-key
     namespace: tide-shadow-pair-plan-rung
   type: Opaque
   data:
     TIDE_SIGNING_KEY: ${SIGNING_KEY}
   EOF
   ```

   Without this step every dispatch Job in this namespace FailedCreates
   with `serviceaccount "tide-subagent"/"tide-reporter" not found`
   (found live, Task 2, DEFECTS.md #3).

3. Substitute the sibling images and apply the hierarchy (HISTORICAL — see
   the note at the top of this file; `CLI_IMAGE` no longer resolves to a
   buildable image post-Phase-63-D-02):

   ```sh
   CLI_IMAGE=<the removed CLI-backed subagent image; see git history>
   LANGGRAPH_IMAGE=ghcr.io/jsquirrelz/tide-langgraph-verifier:test
   sed "s|__CLI_IMAGE__|${CLI_IMAGE}|" project.yaml | kubectl apply -f -
   ```

   3b. kind-only PVC prewarm (DEFECTS.md #4): kind's `rancher.io/local-path`
   StorageClass is `WaitForFirstConsumer` — the Project reconciler's own
   PVC-Bound gate blocks the one thing (`tide-init` Job) that would
   normally trigger first-consumer binding, deadlocking forever with no
   consumer pod. Break it with a throwaway pause Pod (mirrors
   `test/integration/kind/suite_test.go`'s `pvcPrewarmPod`):

   ```sh
   kubectl apply -f - <<EOF
   apiVersion: v1
   kind: Pod
   metadata:
     name: tide-projects-prewarm
     namespace: tide-shadow-pair-plan-rung
   spec:
     restartPolicy: Never
     containers:
       - name: pause
         image: busybox:1.36
         command: ["sleep", "60"]
     volumes:
       - name: workspace
         persistentVolumeClaim:
           claimName: tide-projects
   EOF
   kubectl wait --for=jsonpath='{.status.phase}'=Bound pod/tide-projects-prewarm \
     -n tide-shadow-pair-plan-rung --timeout=60s 2>/dev/null || true
   # (the Pod itself won't report Bound; poll the PVC instead)
   until [ "$(kubectl get pvc tide-projects -n tide-shadow-pair-plan-rung -o jsonpath='{.status.phase}')" = "Bound" ]; do sleep 3; done
   kubectl delete pod tide-projects-prewarm -n tide-shadow-pair-plan-rung
   ```

   Wait for the Project to clone successfully
   (`kubectl get project shadow-pair-plan-rung-project -n tide-shadow-pair-plan-rung -o jsonpath='{.status.phase}'`
   reaches `Running`/`Initialized`).

4. Stamp the hand-authored Plan `Validated` (a directly-applied Plan runs no
   planner Job, so it never gets the stamp a real planner completion
   applies — without it, wave materialization never advances succession
   over the tidepool group's children):

   ```sh
   kubectl patch plan shadow-pair-plan-rung-plan -n tide-shadow-pair-plan-rung \
     --subresource=status --type=merge \
     -p '{"status":{"validationState":"Validated"}}'
   ```

5. **Delete the rogue plan-level planner Job before continuing.**
   `project.yaml`'s `spec.subagent.levels.plan.image` (the real, billable
   CLI image — pinned there for the tidepool group in step 3) resolves for
   ANY plan-level dispatch, not only the tidepool group's siblings. Stamping
   the Plan `Validated` above also unparks the ORDINARY hierarchy planner
   dispatch against this hand-authored Plan — a Job this fixture never
   intends to run (only the two tidepool siblings applied in step 7 are
   meant to spend). Left alone, it spends real billable budget on nothing.
   Find and remove it:

   ```sh
   PLAN_UID=$(kubectl get plan shadow-pair-plan-rung-plan \
     -n tide-shadow-pair-plan-rung -o jsonpath='{.metadata.uid}')
   kubectl get jobs -n tide-shadow-pair-plan-rung \
     -l tideproject.k8s/role=planner,tideproject.k8s/plan-uid="${PLAN_UID}"
   kubectl delete job -n tide-shadow-pair-plan-rung \
     -l tideproject.k8s/role=planner,tideproject.k8s/plan-uid="${PLAN_UID}" \
     --ignore-not-found
   ```

   The selector (`tideproject.k8s/role=planner` + this Plan's own UID) can
   only ever match a hierarchy planner Job dispatched FOR this Plan — the
   two tidepool siblings (`shadow-pair-plan-rung-reduce-s0` / `-s1`) are
   Task dispatches labeled `tideproject.k8s/role=executor`, so they are
   structurally excluded from this selector and never at risk of being
   deleted here.

6. Seed this Task's `promptPath` artifact onto the real per-Project PVC
   subpath, from `fixture-prompt.md`'s content (JSON-escaped via `jq -Rs`):

   ```sh
   PROJECT_UID=$(kubectl get project shadow-pair-plan-rung-project \
     -n tide-shadow-pair-plan-rung -o jsonpath='{.metadata.uid}')
   PROMPT_JSON=$(jq -Rn --rawfile p fixture-prompt.md '{"spec":{"prompt":$p}}')
   # base64 round-trip, NOT a heredoc: a heredoc nested inside this jq-built
   # shell string breaks under a real shell ("syntax error: unexpected word
   # (expecting ")")" — found live, Task 2, DEFECTS.md #5).
   PROMPT_B64=$(printf '%s' "$PROMPT_JSON" | base64 | tr -d '\n')
   kubectl run shadow-pair-plan-rung-seed-prompt \
     --image=busybox:1.36 --restart=Never -n tide-shadow-pair-plan-rung \
     --overrides="$(jq -n --arg uid "$PROJECT_UID" --arg b64 "$PROMPT_B64" '
       {spec:{containers:[{name:"seed",image:"busybox:1.36",
         command:["/bin/sh","-c","mkdir -p /workspace/children && echo " + $b64 + " | base64 -d > /workspace/children/shadow-pair-plan-rung-task.json"],
         volumeMounts:[{name:"workspace",mountPath:"/workspace",subPath:($uid+"/workspace")}]}],
         volumes:[{name:"workspace",persistentVolumeClaim:{claimName:"tide-projects"}}],
         restartPolicy:"Never"}}')"
   kubectl wait --for=jsonpath='{.status.phase}'=Succeeded \
     pod/shadow-pair-plan-rung-seed-prompt -n tide-shadow-pair-plan-rung --timeout=60s
   kubectl delete pod shadow-pair-plan-rung-seed-prompt -n tide-shadow-pair-plan-rung
   ```

7. Substitute both sibling images and apply the tidepool Task + the
   SystemCandidate:

   ```sh
   sed -e "s|__CLI_IMAGE__|${CLI_IMAGE}|" -e "s|__LANGGRAPH_IMAGE__|${LANGGRAPH_IMAGE}|" \
     tidepool-task.yaml | kubectl apply -f -
   sed "s|__LANGGRAPH_IMAGE__|${LANGGRAPH_IMAGE}|" system-candidate.yaml | kubectl apply -f -
   ```

8. After both siblings reach a terminal phase, derive the CLI sibling's
   (`shadow-pair-plan-rung-reduce-s0`) own branch from its Task UID and
   substitute it into `system-experiment.yaml` before applying:

   ```sh
   CLI_BRANCH="tide/wt-$(kubectl get task shadow-pair-plan-rung-reduce-s0 \
     -n tide-shadow-pair-plan-rung -o jsonpath='{.metadata.uid}')"
   sed "s|__CLI_SIBLING_BRANCH__|${CLI_BRANCH}|" system-experiment.yaml | kubectl apply -f -
   ```

   This is the deterministic derivation, not a live status read: `Task.status`
   carries no `branchName` field today — `pkg/git.TaskBranchName`
   (`pkg/git/worktree.go`) mints every write-capable dispatch's branch as
   `"tide/wt-" + taskUID`, so the Task's own `metadata.uid` fully determines
   it before the Task ever reaches a terminal phase. This is the same
   derivation `EnvelopeIn.Branch` is documented against at
   `pkg/dispatch/envelope.go:247`.

   The run-branch fallback this README previously documented (reading the
   shared run branch off the Project's own git status) is now WRONG, not
   merely obsolete: DEFECTS.md #2's three root causes (the
   `EnsureWorktree` write-capability gate, the `claude` subprocess's
   `cmd.Dir`, and `plan_planner.tmpl`'s worktree directive) are closed as of
   plan 57-18, so the CLI sibling's commit lands on its own `tide/wt-<uid>`
   branch, not on the shared run branch — following the old fallback would
   hand `baseline.ref` a branch now empty of the sibling's work.

   The experiment halts at `ConditionEvalBudgetHalt=EvalBudgetNotConfigured`
   unless `project.yaml`'s `spec.budget.evalCapCents` is set (it is, by
   default, in this fixture). If it still halts, resume explicitly:

   ```sh
   kubectl annotate project shadow-pair-plan-rung-project \
     -n tide-shadow-pair-plan-rung tideproject.k8s/resume-system=true --overwrite
   ```

9. **Assert the winner-materialization fix end-to-end (Plan 57-19).** After
   the quorum reduce (`shadow-pair-plan-rung-reduce`) converges to
   `Succeeded`, the winner's plan decomposition MUST exist as real child
   `Task` CRDs owned by the Plan `shadow-pair-plan-rung-plan` — never zero:

   ```sh
   kubectl get task -n tide-shadow-pair-plan-rung -o json | \
     jq -r '.items[] | select((.metadata.ownerReferences // []) |
       any(.kind=="Plan" and .name=="shadow-pair-plan-rung-plan")) | .metadata.name'
   ```

   This list MUST be non-empty and MUST resolve to the winner sibling's own
   emitted children (cross-check the winner's `out.json` — whichever sibling
   `stampTidepoolWinner` labeled `tideproject.k8s/tidepool-winner=true` —
   the names printed above must match the child names that sibling's
   `EnvelopeOut.ChildCRDs` declared, not the loser's).

   Separately, confirm the winner's own `tide/wt-<uid>` branch is NOT the
   carrier — it must never appear in the boundary push's
   `--integrate-task-branches` value (readable off the `tide-push` Job spec
   or the boundary-push log line that echoes it):

   ```sh
   kubectl get task -n tide-shadow-pair-plan-rung \
     -l tideproject.k8s/tidepool-winner=true \
     -o jsonpath='{.items[0].metadata.uid}'
   # "tide/wt-<that uid>" must be ABSENT from --integrate-task-branches
   ```

   **A green push with ZERO materialized children under the Plan is the
   exact false-green Plan 57-19 closes — it MUST fail this lap, never pass
   silently.** Before 57-19, a write-capable (LangGraph) winner's empty
   worktree branch merged as a silent "Already up to date" no-op and the
   reduce reported `Succeeded` having promoted nothing; 57-19's
   `ensureRungWinnerCarried` leg + the `--require-children` reporter
   guardrail make that outcome structurally unreachable — a winner that
   carries no product now fails the reduce with `ReasonWinnerCarriedNothing`
   instead of reporting green.

## Reusing this fixture for another rung

This directory is deliberately parameterized so Phase 57.1's three
remaining rungs reuse it by changing exactly three values, not by copying
the tree:

- `tidepool-task.yaml`'s `spec.tidepool.rung`
- `system-candidate.yaml`'s `spec.target.level`
- `system-experiment.yaml`'s `spec.shadowPair.rung`

`fixture-prompt.md` also changes if — and only if — the new rung needs a
different artifact shape than "decompose into Task children" (e.g. a
project-rung fixture prompt would need to be answerable by
`project_planner.tmpl`'s MILESTONE.md-authoring behavior instead).

A `project` rung is the one case where the config key does NOT match the
rung name: per `levelOverrideKey` (`internal/controller/dispatch_helpers.go`),
a `project` rung's dispatch resolves through `Levels.milestone`
(`target.level: milestone`), not a nonexistent `Levels.project` key — a
project-scoped dispatch authors `MILESTONE.md`, so the artifact-naming
convention offsets by one level. Do not add a `project` enum value to
`Levels`.
