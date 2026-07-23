---
phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
plan: 10
subsystem: testing
tags: [kind, tidepool, fanout, judge, git-http-server, billable-proof, fixture]

# Dependency graph
requires:
  - phase: 56-07
    provides: dispatchTidepoolJudge (the LLM reduce execution class this fixture's reduce Task dispatches)
  - phase: 56-09
    provides: the Layer B kind ceiling scenario + house fixture-repo precedent (medium sample) this plan's billable fixture reuses
provides:
  - "8-file kind fixture (test/integration/kind/testdata/billable-judge-fixture/) declaring a real N=3 tidepool judge shape against an in-cluster HTTP git remote, ready for a live operator-driven cluster run"
affects: [56-10 Task 2 (the billable live-run checkpoint), future FAN-03/04/05 wider-shape phases, phase verification/VERIFICATION.md for phase 56]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Config-declared tidepool authoring needs only ONE hand-authored Task CR (Spec.Tidepool.Reduce set, no group-membership label yet) — the controller's expandConfigDeclaredTidepool auto-expands it into N sibling Tasks + patches the original into the group's reduce CR; no sibling YAML to author by hand"
    - "Real (non-stub) kind fixtures reuse the house fixture-repo mechanism proven by examples/projects/medium/: an in-cluster git-http-server Deployment (nginx+fcgiwrap+git-http-backend) serving a bare repo bootstrapped by a demo-remote-init Job, anonymous http:// push, zero external repo dependency"
    - "Hand-authoring the full Milestone/Phase/Plan hierarchy (mirroring chaos-resume-three-task.yaml/up-stack-project.yaml) bypasses planner dispatch entirely at every level, so no tide-reporter SA/RBAC is needed when the hierarchy is fully config-declared"
    - "A Task's promptPath content lives on the per-Project PVC subpath (<project.UID>/workspace/...), server-assigned only after Project creation — a hand-authored (non-planner) fixture needing real prompt content for a real dispatch must seed it via a placeholder-templated Job (__PROJECT_UID__) applied AFTER the Project exists, matching the same class of dynamic post-apply step examples/projects/medium/README.md already uses for its tide-signing-key mirror"

key-files:
  created:
    - test/integration/kind/testdata/billable-judge-fixture/namespace.yaml
    - test/integration/kind/testdata/billable-judge-fixture/demo-remote-pvc.yaml
    - test/integration/kind/testdata/billable-judge-fixture/demo-remote-init-job.yaml
    - test/integration/kind/testdata/billable-judge-fixture/git-http-server-deployment.yaml
    - test/integration/kind/testdata/billable-judge-fixture/per-namespace-resources.yaml
    - test/integration/kind/testdata/billable-judge-fixture/hierarchy.yaml
    - test/integration/kind/testdata/billable-judge-fixture/seed-prompt-job.yaml
    - test/integration/kind/testdata/billable-judge-fixture/tidepool-task.yaml
    - .planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/deferred-items.md
  modified: []

key-decisions:
  - "Reused the EXACT house fixture-repo mechanism (ghcr.io/jsquirrelz/tide-demo-init:1.0.0 + ghcr.io/jsquirrelz/tide-git-http-server:1.0.0, the same examples/tide-demo-fixture/ Go module) already proven by the ~$5 medium sample, rather than inventing a new fixture repo — zero new image-build surface, maximum precedent reuse."
  - "Authored the tidepool shape as a SINGLE config-declared reduce-shaped Task (tidepool{n:3, reduce:{strategy:judge, minSuccess:2}}), not 3 hand-authored sibling Tasks — internal/controller/task_controller.go's expandConfigDeclaredTidepool (D-01) auto-expands it at reconcile time (confirmed by reading internal/reporter/materialize.go ExpandTidepool), matching the file-count savings the mechanism exists for."
  - "Left Project.Spec.Subagent.Model unset — charts/tide/values.yaml already defaults subagent.defaults.levels.task.model to claude-haiku-4-5 (the cheapest-capable tier the plan's logistics call for), for both ordinary Task dispatch and the judge reduce (dispatchTidepoolJudge resolves via the identical resolveImage(project,\"task\",...) chain). Only Subagent.Image is pinned (ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9, matching the current chart appVersion) to avoid the documented 'latest' default pitfall."
  - "Did NOT commit any Secret (provider key or tide-signing-key) — both are created live by the Task 2 operator (kubectl create secret ... from ~/.tide/anthropic.key; kubectl get secret tide-signing-key -n tide-system | apply mirror), exactly mirroring examples/projects/medium/README.md's own dynamic-step convention. This keeps T-56-10-01 (key leakage) structurally impossible from this fixture's committed files."
  - "Split the fixture into 8 small files (vs. one combined multi-doc YAML) so the Task 2 runbook's required apply ORDER — namespace/PVC → demo-remote-init Job → wait Complete → git-http-server Deployment → wait Available → per-namespace RBAC → dynamic signing-key + real-secret steps → hierarchy → dynamic prompt-seed step → tidepool Task — is enforceable one `kubectl apply -f <file>` at a time, matching examples/projects/medium/'s own multi-file + numbered-README apply sequence rather than chaos-resume-three-task.yaml's single-file convention (which has no comparable ordering constraint)."

requirements-completed: []  # FAN-01 NOT complete — Task 2 (the live billable D-14.2 run) has not executed. See "Task 2 Status" below.

# Metrics
duration: N/A (Task 1 code+static-check portion only; Task 2 is a separate operator-run checkpoint)
completed: 2026-07-23
---

# Phase 56 Plan 10 Task 1: Billable N=3 judge fixture (code + static checks) Summary

**Authored an 8-file kind fixture (`test/integration/kind/testdata/billable-judge-fixture/`) declaring a real N=3 tidepool judge shape — Project/Milestone/Phase/Plan + a single config-declared reduce Task, an in-cluster HTTP git remote reusing the proven `examples/projects/medium/` mechanism, and a UID-templated prompt-seed Job — with `go build ./...` and the focused `internal/controller` envtest suite both green; `make lint` is RED on a pre-existing, out-of-scope finding in a different plan's file.**

## Performance

- **Tasks:** 1 of 2 in plan 56-10 (Task 1's code+static-check portion only, per this executor's explicit scope limit — see below)
- **Files modified:** 9 created (8 fixture YAML + 1 deferred-items log)

## Scope of this SUMMARY

Plan 56-10 has two tasks:

1. **Task 1** (`type="auto"`): author the billable fixture + run no-cluster static pre-flight checks. **DONE — this SUMMARY's subject.** The plan's own Task 1 text also describes a stub-image cluster dry-run leg; per this executor's explicit instructions that leg is OUT OF SCOPE for this agent and was NOT run.
2. **Task 2** (`type="checkpoint:human-verify"`, `gate="blocking"`): stand up a fresh kind cluster, deploy `tide-secrets` from `~/.tide/anthropic.key`, apply this fixture per its documented 9-step order, drive the real N=3 judge run to completion, capture evidence, and record operator sign-off. **NOT EXECUTED — see "Task 2 Status" below.**

This executor stood up no cluster, deployed no secret, touched no `~/.tide/anthropic.key`, and spent no API tokens.

## Accomplishments

- **`namespace.yaml`** — Namespace + the full 9-step Task 2 apply-order runbook (mirroring `examples/projects/medium/README.md`'s proven sequence, extended with this fixture's two extra dynamic steps: `__PROJECT_UID__` prompt-seed substitution and the tidepool Task's deferred apply).
- **`demo-remote-pvc.yaml` / `demo-remote-init-job.yaml` / `git-http-server-deployment.yaml`** — the in-cluster HTTP git remote, byte-mirrored from `examples/projects/medium/`'s already-proven ~$5 real-Claude sample (same two images, same RWO-ordering discipline, new namespace).
- **`per-namespace-resources.yaml`** — `tide-projects` PVC (ReadWriteOnce, kind-direct — no RWX/delete-recreate dance needed since this fixture targets kind only) + PVC prewarm Pod + `tide-subagent` SA + `tide-push` SA/Role/RoleBinding. No `tide-reporter` SA: the full hierarchy is hand-authored, so no planner Job ever dispatches at any level.
- **`hierarchy.yaml`** — Project (real `tide-claude-subagent:1.0.9` image, real in-cluster git remote, `$2` hard budget cap, all gates `auto`) + Milestone + Phase + Plan, NO Task (deferred to `tidepool-task.yaml`, applied last).
- **`seed-prompt-job.yaml`** — a `__PROJECT_UID__`-templated one-shot Job writing `children/judge-fixture-task.json` (`{"spec":{"prompt":"..."}}`, verified valid JSON, 611-character tiny "add one exported Farewell function mirroring Greeting" instruction) onto the real per-Project PVC subpath, since `PromptPath` content is read in-pod by `readPromptArtifact` and the subpath needs the server-assigned Project UID.
- **`tidepool-task.yaml`** — the single config-declared reduce-shaped Task (`tidepool: {n: 3, reduce: {strategy: judge, minSuccess: 2}}`) the controller's `expandConfigDeclaredTidepool` (confirmed by reading `task_controller.go` + `internal/reporter/materialize.go`'s `ExpandTidepool`) auto-expands into 3 sibling Tasks — no sibling YAML hand-authored.
- **Static pre-flight checks** (all run, no cluster, zero spend):
  - `go build ./...` → **green** after `go generate ./cmd/tide-demo-init/...` (a required, gitignored, local-only step documented in that command's own package comment — unrelated to this task's changes; confirmed via `git status --short cmd/tide-demo-init/` showing no diff before/after).
  - `go test ./internal/controller/... -run TestControllers -count=1` → **green**: `ok github.com/jsquirrelz/tide/internal/controller 155.270s`, no `--- FAIL` lines. This is the single Ginkgo entrypoint for the whole `internal/controller` package, so it includes the quorum/judge/git-writer specs the plan's `<read_first>` named (`git_writer.go`/`git_writer_test.go`, `tidepool.go`).
  - `make lint` → **RED**, but on a single pre-existing finding unrelated to this task: `test/integration/kind/tidepool_ceiling_test.go:283:6` (`modernize: rangeint`), authored by plan 56-09 commit `88b65023` before this executor's work began. Confirmed via `git log --oneline -1 -- test/integration/kind/tidepool_ceiling_test.go` (shows only `88b65023`) and `git diff --stat` (empty). Not fixed here (SCOPE BOUNDARY — out of this task's declared file scope); logged to `deferred-items.md`.
- **Key-material grep gate**: `grep -rn "sk-" test/integration/kind/testdata/` was run. It returns 3 lines — all false-positive substring matches inside the string `task-0N` (pre-existing in `chaos-resume-three-task.yaml`, two occurrences) and this fixture's own comment documenting the grep command itself. Verified no real key material with a targeted follow-up grep for literal `ANTHROPIC_API_KEY: <value>` assignments in the new fixture — none found (the only mention is a shell command reading `~/.tide/anthropic.key` inside a doc comment, never a literal key).

## Task Commits

1. **Task 1 (code portion): author billable N=3 judge fixture** - `74766847` (test)
2. **Deferred-items log (pre-existing make-lint finding out of scope)** - `6fa364d8` (docs)

_No plan-metadata commit yet — that lands with the phase/plan-level docs commit once Task 2 also completes; per this executor's explicit instructions, STATE.md/ROADMAP.md are not touched here._

## Files Created/Modified

- `test/integration/kind/testdata/billable-judge-fixture/namespace.yaml` - Namespace + full Task 2 apply-order runbook (9 steps).
- `test/integration/kind/testdata/billable-judge-fixture/demo-remote-pvc.yaml` - bare-repo storage PVC.
- `test/integration/kind/testdata/billable-judge-fixture/demo-remote-init-job.yaml` - bootstraps the bare repo from `examples/tide-demo-fixture/`.
- `test/integration/kind/testdata/billable-judge-fixture/git-http-server-deployment.yaml` - in-cluster HTTP git remote (Deployment + Service).
- `test/integration/kind/testdata/billable-judge-fixture/per-namespace-resources.yaml` - `tide-projects` PVC + prewarm Pod + `tide-subagent`/`tide-push` SAs + push RBAC.
- `test/integration/kind/testdata/billable-judge-fixture/hierarchy.yaml` - Project + Milestone + Phase + Plan (no Task).
- `test/integration/kind/testdata/billable-judge-fixture/seed-prompt-job.yaml` - `__PROJECT_UID__`-templated prompt-seed Job.
- `test/integration/kind/testdata/billable-judge-fixture/tidepool-task.yaml` - the single config-declared reduce-shaped Task.
- `.planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/deferred-items.md` - logs the pre-existing `make lint` finding, out of this task's scope.

## Decisions Made

See `key-decisions` in the frontmatter above (fixture-repo reuse, single-Task config-declared authoring, chart-default model tier, no committed secrets, 8-file split for enforceable apply order).

## Deviations from Plan

**1. [Rule 3 - blocking issue, local dev environment] `go build ./...` required a one-time local `go generate` before it would compile.**
- **Found during:** Task 1's static pre-flight check step.
- **Issue:** `cmd/tide-demo-init/main.go`'s `//go:embed all:fixture` directive fails with `pattern all:fixture: no matching files found` until `cmd/tide-demo-init/fixture/` is materialized via `go generate ./cmd/tide-demo-init/...` — this directory is gitignored by design (`cmd/tide-demo-init/fixture/` in `.gitignore`) and the command's own doc comment documents the requirement.
- **Fix:** Ran `go generate ./cmd/tide-demo-init/...` (also `make lint`'s own `demo-fixture` prerequisite target does this automatically). Purely local/gitignored artifact materialization — zero tracked-file diff (confirmed via `git status --short cmd/tide-demo-init/`).
- **Files modified:** None tracked (gitignored directory only).
- **Verification:** `go build ./...` → exit 0 after the generate step; `git status --short` unchanged.
- **Committed in:** N/A (no tracked-file change).

**2. Out-of-scope, NOT fixed: `make lint` finding in a different plan's file.** See "Accomplishments" and `deferred-items.md` — logged, not fixed, per the SCOPE BOUNDARY rule (the finding is in `tidepool_ceiling_test.go`, authored entirely by plan 56-09, outside this task's declared `test/integration/kind/testdata/` file scope).

---

**Total deviations:** 1 auto-fixed (Rule 3, local-environment-only, zero tracked diff), 1 logged-not-fixed (out of scope).
**Impact on plan:** No scope creep. The fixture itself introduces no Go code and no lint surface of its own.

## Issues Encountered

None beyond the two items above.

## Task 2 Status

**PENDING — operator live-run checkpoint (not executed by this agent).**

Task 2 (`type="checkpoint:human-verify"`, `gate="blocking"`) requires: standing up a fresh kind cluster per the constrained-VM recipe (after any prior heavy run is torn down), deploying `tide-secrets` from `~/.tide/anthropic.key` (never committed or echoed), applying this fixture in the 9-step order documented in `namespace.yaml`'s header (including the two dynamic steps — the `tide-signing-key` mirror and the `__PROJECT_UID__` prompt-seed substitution), driving the real N=3 judge run to completion, and capturing evidence under `.planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/56-10-billable-proof/` (git log showing 3 `tide/wt-*` sibling branches, winner-only integration into the run branch, judge dispatch + `LabelTidepoolWinner` manager-log lines, budget reserve/settle/release captures, dashboard screenshot, actual cost). This executor was explicitly scoped to Task 1's code+static-check portion only and did **not**:

- stand up or delete any kind cluster
- run the stub-image mechanical dry-run leg of Task 1
- deploy `tide-secrets` or touch `~/.tide/anthropic.key`
- spend any API tokens
- write anything under `56-10-billable-proof/`

**FAN-01 remains incomplete** until Task 2 runs and an operator records "approved" against the live evidence. `requirements-completed` in this SUMMARY's frontmatter is intentionally empty for that reason.

## User Setup Required

None from this executor's work. Task 2's operator will need `~/.tide/anthropic.key` present (already durable per prior phases' precedent) and a fresh kind cluster.

## Next Phase Readiness

- The fixture exists, is committed, parses as valid YAML (verified all 8 files, correct multi-doc counts), and its embedded prompt JSON is verified well-formed.
- Task 2 must be dispatched next (as its own checkpoint continuation) to produce the live D-14.2 billable-proof evidence and operator approval plan 56-10's `<success_criteria>` requires before this plan can be considered closed.

---
*Phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails*
*Task 1 (code + static-check portion) completed: 2026-07-23*

## Self-Check: PASSED

- FOUND: test/integration/kind/testdata/billable-judge-fixture/namespace.yaml
- FOUND: test/integration/kind/testdata/billable-judge-fixture/demo-remote-pvc.yaml
- FOUND: test/integration/kind/testdata/billable-judge-fixture/demo-remote-init-job.yaml
- FOUND: test/integration/kind/testdata/billable-judge-fixture/git-http-server-deployment.yaml
- FOUND: test/integration/kind/testdata/billable-judge-fixture/per-namespace-resources.yaml
- FOUND: test/integration/kind/testdata/billable-judge-fixture/hierarchy.yaml
- FOUND: test/integration/kind/testdata/billable-judge-fixture/seed-prompt-job.yaml
- FOUND: test/integration/kind/testdata/billable-judge-fixture/tidepool-task.yaml
- FOUND: .planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/deferred-items.md
- FOUND: commit 74766847 (git log --oneline --all)
- FOUND: commit 6fa364d8 (git log --oneline --all)
