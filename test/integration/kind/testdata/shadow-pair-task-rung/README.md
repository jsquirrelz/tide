# shadow-pair-task-rung — the task-rung shadow-pair fixture

**HISTORICAL (Phase 63 D-02):** the CLI-backed subagent image this fixture
shadow-paired against the LangGraph candidate was removed once every rung
promoted (the task rung — the ladder's last — cleared its floor 2026-08-04,
per the decision doc's Parity Table). The apply sequence below can no longer
run end-to-end as written — the sibling-image substitution instructs an
image that no longer builds from source. The directory is preserved as the
historical record of the task rung's promotion evidence, not as a
currently-runnable fixture.

Plan 60-06, Task 1. The fifth and final rung fixture in the Phase 57/57.1/60
ladder: a Project scoped to the existing `examples/projects/medium`
in-cluster git remote, an N=2 tidepool Task carrying group-level `rung: task`
plus `siblingOverrides` (index 0 = the CLI subagent image, index 1 = the
LangGraph unified image), and a `SystemCandidate`/`SystemExperiment` pair
that judges the pair's cheap-tier mechanics lap output.

UNLIKE the four planner rungs (project/milestone/phase/plan), this rung's
siblings dispatch as ORDINARY EXECUTORS (`Role="executor"`, `Level="task"`,
Phase 60 D-01/D-02) against a REAL small coding task with a deterministic
gate command (D-18) — both siblings actually edit `main.go`/`main_test.go`,
run `go build`/`go test`, and commit real work, instead of decomposing a
prompt into child CRDs. See `fixture-prompt.md`'s own header comment.

This directory intentionally does NOT include its own git-http-server /
demo-remote-init plumbing — it reuses `examples/projects/medium`'s
already-shipped, permanent in-cluster git remote (namespace
`tide-sample-medium`) rather than duplicating a throwaway copy. See
`project.yaml`'s header comment.

## Files

| File | Purpose |
|------|---------|
| `project.yaml` | Namespace + workspace PVC + provider Secret (stub key, static-checks only) + Project + hand-authored Milestone/Phase/Plan. `spec.subagent.levels.task.image` is pinned to the pre-promotion CLI image — the task rung's config key matches the rung name directly, no level-offset. |
| `fixture-prompt.md` | The real small coding task BOTH siblings execute (add a `Farewell` function + a table-driven `TestFarewell`, TDD-ordered), rendered into `task_executor.tmpl`'s prompt body. |
| `tidepool-task.yaml` | The single config-declared reduce-shaped Task: `n: 2`, `rung: task`, `siblingOverrides` (CLI / LangGraph images), `reduce: {strategy: quorum, minSuccess: 2}`, and `verification.gateCommand` (Phase deliberately left unset — see the file's own header comment). The controller auto-expands this into the two sibling Tasks — no sibling YAML to hand-author. |
| `system-candidate.yaml` | The `SystemCandidate` (`kind: runtime`, `target: {level: task, field: image, value: <LangGraph image>}`) this pair's output feeds into evidence for. |
| `system-experiment.yaml` | The `SystemExperiment` with `shadowPair: {tidepoolGroup: shadow-pair-task-rung-reduce, rung: task}` — renders the EXECUTOR floor-semantics evaluator prompt (`RenderExecutorShadowFloorPrompt`, `templates/system_shadow_executor.tmpl`), an absolute floor, never a contest. `spec.baseline.ref` is a placeholder filled in from the CLI sibling's actual committed branch after the pair completes. |

## Apply order

1. Ensure `examples/projects/medium`'s namespace, `demo-remote-pvc.yaml`,
   `demo-remote-init-job.yaml`, and `git-http-server-deployment.yaml` are
   already applied in this cluster (in that directory's own documented
   order) — this fixture's `targetRepo` depends on that Service existing.

2. Substitute the sibling images and apply the hierarchy FIRST (this file
   also creates the `tide-shadow-pair-task-rung` Namespace — step 3's
   ServiceAccounts/Roles need it to already exist, unlike the plan-rung
   fixture's own README, whose step ordering this section deliberately
   corrects: a `per-namespace-resources.yaml`-before-`project.yaml` order
   fails live with `NotFound: namespaces "tide-shadow-pair-task-rung" not
   found` for every object in that file — found live, plan 60-06 Task 2):

   ```sh
   CLI_IMAGE=<the removed CLI-backed subagent image; see git history>
   LANGGRAPH_IMAGE=ghcr.io/jsquirrelz/tide-langgraph-verifier:test
   sed "s|__CLI_IMAGE__|${CLI_IMAGE}|" project.yaml | kubectl apply -f -
   ```

   (HISTORICAL — see the note at the top of this file; `CLI_IMAGE` no longer
   resolves to a buildable image post-Phase-63-D-02.)

   Note: the CLI subagent image itself needed NO Phase-60 code changes (the
   Pattern 1/2 fixes live in the manager binary, `internal/controller/`);
   only `controller`/`tide-reporter` (manager+reporter) and
   `tide-langgraph-verifier` need a fresh `:test` build from HEAD for this
   lap — see the "mechanics lap" note below. For a $0 lap (no real API key
   available), substitute the SAME kind-loaded stub image for both
   `CLI_IMAGE` and `LANGGRAPH_IMAGE` (`ghcr.io/jsquirrelz/tide-stub-subagent:test`)
   and also repoint the chart's `images.tideLanggraphVerifier.repository` at
   the stub image at helm-install time — mirrors
   `test/integration/kind/generate_filter_ceiling_test.go`'s own zero-spend
   precedent. See the "mechanics lap" note below for what this trades off.

3. Apply `per-namespace-resources.yaml` (ServiceAccounts + Roles/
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
     namespace: tide-shadow-pair-task-rung
   type: Opaque
   data:
     TIDE_SIGNING_KEY: ${SIGNING_KEY}
   EOF
   ```

   Without this step every dispatch Job in this namespace FailedCreates
   with `serviceaccount "tide-subagent"/"tide-reporter" not found` (the
   plan-rung fixture's own DEFECTS.md #3).

   3b. kind-only PVC prewarm (mirrors the plan-rung fixture's own
   DEFECTS.md #4): kind's `rancher.io/local-path` StorageClass is
   `WaitForFirstConsumer` — the Project reconciler's own PVC-Bound gate
   blocks the one thing (`tide-init` Job) that would normally trigger
   first-consumer binding, deadlocking forever with no consumer pod. Break
   it with a throwaway pause Pod (mirrors
   `test/integration/kind/suite_test.go`'s `pvcPrewarmPod`):

   ```sh
   kubectl apply -f - <<EOF
   apiVersion: v1
   kind: Pod
   metadata:
     name: tide-projects-prewarm
     namespace: tide-shadow-pair-task-rung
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
   until [ "$(kubectl get pvc tide-projects -n tide-shadow-pair-task-rung -o jsonpath='{.status.phase}')" = "Bound" ]; do sleep 3; done
   kubectl delete pod tide-projects-prewarm -n tide-shadow-pair-task-rung
   ```

   Wait for the Project to clone successfully
   (`kubectl get project shadow-pair-task-rung-project -n tide-shadow-pair-task-rung -o jsonpath='{.status.phase}'`
   reaches `Running`/`Initialized`).

4. Stamp the hand-authored Plan `Validated` (a directly-applied Plan runs no
   planner Job, so it never gets the stamp a real planner completion
   applies — without it, wave materialization never advances succession
   over the tidepool group's children):

   ```sh
   kubectl patch plan shadow-pair-task-rung-plan -n tide-shadow-pair-task-rung \
     --subresource=status --type=merge \
     -p '{"status":{"validationState":"Validated"}}'
   ```

5. **Delete the rogue plan-level planner Job before continuing.**
   Stamping the Plan `Validated` also unparks the ORDINARY hierarchy planner
   dispatch against this hand-authored Plan (Levels.plan resolves for ANY
   plan-level dispatch, regardless of what THIS fixture's Levels.task pin
   targets) — a Job this fixture never intends to run. Left alone, it spends
   real billable budget on nothing (the plan-rung fixture's own README
   documents the identical operational artifact):

   ```sh
   PLAN_UID=$(kubectl get plan shadow-pair-task-rung-plan \
     -n tide-shadow-pair-task-rung -o jsonpath='{.metadata.uid}')
   kubectl get jobs -n tide-shadow-pair-task-rung \
     -l tideproject.k8s/role=planner,tideproject.k8s/plan-uid="${PLAN_UID}"
   kubectl delete job -n tide-shadow-pair-task-rung \
     -l tideproject.k8s/role=planner,tideproject.k8s/plan-uid="${PLAN_UID}" \
     --ignore-not-found
   ```

   The selector (`tideproject.k8s/role=planner` + this Plan's own UID) can
   only ever match a hierarchy planner Job dispatched FOR this Plan — the
   two tidepool siblings (`shadow-pair-task-rung-reduce-s0` / `-s1`) are
   Task dispatches labeled `tideproject.k8s/role=executor`, so they are
   structurally excluded from this selector and never at risk of being
   deleted here.

6. Seed this Task's `promptPath` artifact onto the real per-Project PVC
   subpath, from `fixture-prompt.md`'s content (JSON-escaped via `jq -Rs`):

   ```sh
   PROJECT_UID=$(kubectl get project shadow-pair-task-rung-project \
     -n tide-shadow-pair-task-rung -o jsonpath='{.metadata.uid}')
   PROMPT_JSON=$(jq -Rn --rawfile p fixture-prompt.md '{"spec":{"prompt":$p}}')
   PROMPT_B64=$(printf '%s' "$PROMPT_JSON" | base64 | tr -d '\n')
   kubectl run shadow-pair-task-rung-seed-prompt \
     --image=busybox:1.36 --restart=Never -n tide-shadow-pair-task-rung \
     --overrides="$(jq -n --arg uid "$PROJECT_UID" --arg b64 "$PROMPT_B64" '
       {spec:{containers:[{name:"seed",image:"busybox:1.36",
         command:["/bin/sh","-c","mkdir -p /workspace/children && echo " + $b64 + " | base64 -d > /workspace/children/shadow-pair-task-rung-task.json"],
         volumeMounts:[{name:"workspace",mountPath:"/workspace",subPath:($uid+"/workspace")}]}],
         volumes:[{name:"workspace",persistentVolumeClaim:{claimName:"tide-projects"}}],
         restartPolicy:"Never"}}')"
   kubectl wait --for=jsonpath='{.status.phase}'=Succeeded \
     pod/shadow-pair-task-rung-seed-prompt -n tide-shadow-pair-task-rung --timeout=60s
   kubectl delete pod shadow-pair-task-rung-seed-prompt -n tide-shadow-pair-task-rung
   ```

7. Substitute both sibling images and apply the tidepool Task + the
   SystemCandidate:

   ```sh
   sed -e "s|__CLI_IMAGE__|${CLI_IMAGE}|" -e "s|__LANGGRAPH_IMAGE__|${LANGGRAPH_IMAGE}|" \
     tidepool-task.yaml | kubectl apply -f -
   sed "s|__LANGGRAPH_IMAGE__|${LANGGRAPH_IMAGE}|" system-candidate.yaml | kubectl apply -f -
   ```

8. After both siblings reach a terminal phase, derive the CLI sibling's
   (`shadow-pair-task-rung-reduce-s0`) own branch from its Task UID and
   substitute it into `system-experiment.yaml` before applying:

   ```sh
   CLI_BRANCH="tide/wt-$(kubectl get task shadow-pair-task-rung-reduce-s0 \
     -n tide-shadow-pair-task-rung -o jsonpath='{.metadata.uid}')"
   sed "s|__CLI_SIBLING_BRANCH__|${CLI_BRANCH}|" system-experiment.yaml | kubectl apply -f -
   ```

   This is the deterministic derivation, not a live status read:
   `pkg/git.TaskBranchName` (`pkg/git/worktree.go`) mints every
   write-capable dispatch's branch as `"tide/wt-" + taskUID`, so the Task's
   own `metadata.uid` fully determines it before the Task ever reaches a
   terminal phase — the same derivation the plan-rung fixture's own README
   documents.

   The experiment halts at `ConditionEvalBudgetHalt=EvalBudgetNotConfigured`
   unless `project.yaml`'s `spec.budget.evalCapCents` is set (it is, by
   default, in this fixture). If it still halts, resume explicitly:

   ```sh
   kubectl annotate project shadow-pair-task-rung-project \
     -n tide-shadow-pair-task-rung tideproject.k8s/resume-system=true --overwrite
   ```

9. **Assert the seam end-to-end.** This step's assertions are the OPPOSITE
   shape from the plan-rung fixture's own step 9 — do not reuse that
   fixture's "children must be non-empty under the Plan" assertion here.

   a. Both sibling Tasks reached `Succeeded`, each with a distinct
      `tide/wt-<uid>` branch carrying >=1 real commit (Pattern 1 holding:
      `EnvelopeIn.Rung` was correctly stamped `"task"` with
      `Role="executor"`/`Level="task"` unchanged, so the dispatch ran as an
      ordinary executor, not a planner):

      ```sh
      for s in s0 s1; do
        UID=$(kubectl get task shadow-pair-task-rung-reduce-${s} \
          -n tide-shadow-pair-task-rung -o jsonpath='{.metadata.uid}')
        echo "${s}: tide/wt-${UID}"
        # git log --oneline tide/wt-${UID} against the harness worktree/PVC
        # or the pushed remote — must show >=1 commit touching main.go.
      done
      ```

   b. The quorum reduce (`shadow-pair-task-rung-reduce`) converged to
      `Succeeded` — NOT `Failed`/`ReasonWinnerCarriedNothing`. This proves
      Pattern 2's fix (`ensureRungWinnerCarried` returning `carryViaBranch`
      for `Rung=="task"` without ever calling the fail-closed
      `resolveRungWinnerParent`) holds live, not just in envtest:

      ```sh
      kubectl get task shadow-pair-task-rung-reduce -n tide-shadow-pair-task-rung \
        -o jsonpath='{.status.phase}{"\n"}{.status.conditions}'
      ```

   c. **NEITHER sibling's branch appears in any boundary push's
      `--integrate-task-branches` value** (readable off a `tide-push` Job
      spec or its boundary-push log line). This is the CORRECT, deliberate
      behavior for a task-rung shadow pair (`internal/controller/git_writer.go`'s
      `succeededTaskBranches`, Phase 60 D-03): both siblings' branches are
      evidence for the floor judgment, never work destined for the run
      branch — unlike an ordinary (non-rung) executor Task, whose branch
      WOULD be the carrier. A branch from either sibling showing up in
      `--integrate-task-branches` here would be a regression, not a proof
      of success.

   d. The `SystemExperiment` rendered the EXECUTOR floor template
      (`system_shadow_executor.tmpl`) and its dispatched evaluator pod
      actually read BOTH siblings' real diffs — check the evaluator pod's
      own logs / the rendered prompt for non-vacuous per-sibling evidence
      (real `git diff`/gate-command PASS-FAIL output), not just a
      `childCount` number:

      ```sh
      kubectl get pods -n tide-shadow-pair-task-rung -l tideproject.k8s/role=verifier
      kubectl logs -n tide-shadow-pair-task-rung <evaluator-pod-name>
      ```

   e. A floor verdict was produced (`kubectl get systemexperiment
      shadow-pair-task-rung-experiment -n tide-shadow-pair-task-rung -o
      jsonpath='{.status.phase}'` reaches a terminal phase with a recorded
      verdict — `AwaitingApproval` on `APPROVED`, or an equivalent halt on
      `BLOCKED`/`REPAIRABLE`).

## Mechanics lap note (plan 60-06 Task 2)

Because Phase 60's Go/Python fixes (60-01..60-05) live in the manager
(`internal/controller/`), the reporter (`cmd/tide-reporter/`), and the
LangGraph image (`cmd/tide-langgraph-verifier/`), this rung's mechanics lap
needs FRESH `:test` builds of `controller`/`tide-reporter`/
`tide-langgraph-verifier` from HEAD before applying this fixture — a stale
image would silently miss the very fixes this lap exists to prove
(60-RESEARCH.md Pitfall 4: verify with a real `docker build`, not just
`pytest`/`go test`, before declaring the image ready). The CLI subagent
image needs no rebuild (see apply-order step 3's own note). Record the
mechanics-lap result under
`.planning/phases/60-executor-rung-migration/60-06-mechanics-lap/RESULT.md`.

## Reusing this fixture for another rung

This directory follows the same three-value parameterization the plan-rung
fixture established (see its own README's "Reusing this fixture for
another rung" section) — this fixture IS that reuse, applied to `rung:
task`. There is no further rung beyond `task` in the current ladder (D-01's
five rungs: project, milestone, phase, plan, task are now all legal
`TidepoolSpec.Rung` values).
