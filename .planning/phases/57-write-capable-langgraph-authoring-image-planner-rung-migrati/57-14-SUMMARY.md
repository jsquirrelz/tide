---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 14
subsystem: system-loop-fixtures
tags: [fixture, shadow-pair, tidepool, system-loop, kind, deferred]
status: partial
requires:
  - 57-08 (LangGraph unified authoring/verifier image)
  - 57-12 (egress proxy fix)
  - 57-13 (shadow-pair rung schema: TidepoolSpec.Rung/SiblingOverrides, ShadowPairRef)
provides:
  - "test/integration/kind/testdata/shadow-pair-plan-rung/ — the rung-parameterized fixture directory"
affects:
  - "plan 57-15 (billable promotion lap) — consumes this fixture directly"
  - "Phase 57.1's remaining three rungs — reuse this directory by changing 3 values"
tech-stack:
  added: []
  patterns:
    - "Config-declared tidepool Task (Tidepool.Reduce != nil, no group label) auto-expands to N siblings server-side — no hand-authored sibling YAML"
    - "spec.tidepool.rung + siblingOverrides materializes a Task-parented dispatch as a genuine planner (Role=planner, Level=<rung>) instead of an executor look-alike"
key-files:
  created:
    - test/integration/kind/testdata/shadow-pair-plan-rung/project.yaml
    - test/integration/kind/testdata/shadow-pair-plan-rung/fixture-prompt.md
    - test/integration/kind/testdata/shadow-pair-plan-rung/tidepool-task.yaml
    - test/integration/kind/testdata/shadow-pair-plan-rung/system-candidate.yaml
    - test/integration/kind/testdata/shadow-pair-plan-rung/system-experiment.yaml
    - test/integration/kind/testdata/shadow-pair-plan-rung/README.md
  modified: []
decisions:
  - "Fixture reuses examples/projects/medium's already-shipped in-cluster git remote (cross-namespace Service DNS) instead of duplicating a git-http-server/demo-remote-init Deployment in this directory — the plan's own artifact list scopes this fixture to Project/Task/SystemCandidate/SystemExperiment/prompt only, and medium is a permanent fixture unlikely to be deleted out from under a throwaway one."
  - "Both sibling images are committed as __CLI_IMAGE__/__LANGGRAPH_IMAGE__ placeholder tokens, substituted via sed at apply time (README documents the exact commands) — satisfies the plan's env/kustomize-substitution requirement without a live cluster to test against."
metrics:
  duration: "~1h (context-constrained session)"
  completed: "2026-07-25 (Task 1 only; Task 2 not executed)"
---

# Phase 57 Plan 14: Plan-Rung Shadow-Pair Fixture + Cheap-Tier Mechanics Lap Summary

Task 1 (the fixture) is complete and committed. Task 2 (the live kind mechanics
lap) was **not executed** — this session hit a hard context-budget wall
partway through Task 1's research and could not safely start a fresh-kind-
cluster + live-LLM-dispatch + iterative-defect-fixing loop, which is
exactly the kind of multi-hour, many-tool-call operation the mid-session
context warning told me not to begin. This plan is **partially complete**
and needs a fresh execution session to finish Task 2.

## What Task 1 Delivered

`test/integration/kind/testdata/shadow-pair-plan-rung/` — a rung-parameterized
fixture directory, modeled directly on the existing
`test/integration/kind/testdata/billable-judge-fixture/` precedent (the
config-declared tidepool pattern) but adapted for a **plan-rung** shadow
pair per plan 57-13's schema (`TidepoolSpec.Rung`, `TidepoolSpec.
SiblingOverrides`, `ShadowPairRef`):

- **`project.yaml`** — Namespace + workspace PVC + a stub provider Secret
  (static-checks only; Task 2 must replace it with a real key) + Project +
  hand-authored Milestone/Phase/Plan. `spec.subagent.levels.plan.image` is
  pinned to `__CLI_IMAGE__` (the pre-promotion state). `targetRepo` points
  at `examples/projects/medium`'s already-shipped in-cluster git remote
  (`git-http-server.tide-sample-medium.svc.cluster.local`) rather than
  duplicating that plumbing in this throwaway fixture — see the file's
  header comment for the reasoning and the resulting apply-order
  dependency (Task 2 must apply `examples/projects/medium`'s namespace/PVC/
  init-job/git-http-server first).
- **`fixture-prompt.md`** — the plan-level decomposition prompt both
  siblings render into `plan_planner.tmpl`'s "Original prompt:" section.
  Three named, checkable deliverables against `examples/tide-demo-fixture`'s
  `main.go` (add `Farewell`, wire it into `main()`, add a table-driven test),
  explicitly bounded and file-touch-rule-aware.
- **`tidepool-task.yaml`** — the single config-declared reduce-shaped Task:
  `n: 2`, `rung: plan` (group-level, not a `siblingOverrides` field —
  confirmed against `task_types.go`'s doc comment and CEL rules),
  `siblingOverrides: [{image: __CLI_IMAGE__}, {image: __LANGGRAPH_IMAGE__}]`
  (index 0 = REFERENCE, index 1 = CANDIDATE, per plan 57-13's ordering
  contract), `reduce: {strategy: quorum, minSuccess: 2}` (deterministic —
  no billable Job at the reduce step).
- **`system-candidate.yaml`** — `kind: runtime`, `target: {level: plan,
  field: image, value: __LANGGRAPH_IMAGE__}`, `changedPaths` scoped to
  `cmd/tide-langgraph-verifier/` and `charts/tide/values.yaml` — verified
  clean against `internal/systemloop/manifest_intersection.go`'s
  `ProtectedPaths("runtime")` set (no intersection with
  `internal/systemloop/`, `internal/eval/`, `internal/gates/`,
  `internal/subagent/common/templates/`).
- **`system-experiment.yaml`** — `shadowPair: {tidepoolGroup:
  shadow-pair-plan-rung-reduce, rung: plan}`. `baseline.ref` is a
  placeholder (`__CLI_SIBLING_BRANCH__`) with an explicit comment and README
  step documenting how to fill it in from the CLI sibling's actual
  committed branch after the pair completes (D-02).
- **`README.md`** — full apply order (0-5, including the two-step
  Plan-`Validated` stamp and PVC prompt-seeding a hand-authored fixture
  needs), a file-purpose table, and the "reusing this fixture for another
  rung" section listing the exact three values that change per rung
  (`tidepool.rung`, `system-candidate.spec.target.level`,
  `system-experiment.spec.shadowPair.rung`) plus the explicit
  `project` → `Levels.milestone` naming-offset note the plan required.

### Schema research performed (grounding for the above)

Read `api/v1alpha3/task_types.go` (`TidepoolSpec`, `DispatchOverride`,
`ReduceSpec`, the two CEL `XValidation` rules), `api/v1alpha3/
system_experiment_types.go` (`BaselineSnapshot`, `ShadowPairRef`),
`api/v1alpha3/system_candidate_types.go` (`SystemCandidateSpec`, the
kind-requires-target CEL rule, `PromotionTarget`), `internal/controller/
dispatch_helpers.go`'s `dispatchLevelForTask`/`levelOverrideKey` doc
comments, `internal/controller/task_controller.go`'s rung-dispatch block
(confirming `PromptPath` is retained and rendered through
`plan_planner.tmpl`'s `{{.Prompt}}` even under a rung dispatch — Role/Level/
Dispatch are the only fields overwritten), `internal/subagent/anthropic/
subagent.go`'s prompt-read-then-template-render sequence, and
`internal/systemloop/manifest_intersection.go`'s `ProtectedPaths`.

### Offline validation performed

All four of the plan's cluster-independent acceptance assertions were run
and pass:

```
ok task       # n==2, siblingOverrides distinct, rung=='plan', no per-sibling rung field
ok candidate  # target.level=='plan' and target.field=='image'
1             # grep -c "level: milestone" README.md
3             # grep -cE '^[0-9]+\.' fixture-prompt.md (deliverables list)
```

**NOT run:** `kubectl apply --dry-run=server -f test/integration/kind/testdata/shadow-pair-plan-rung/`
(the plan's primary automated verify command). No cluster is reachable in
this environment (`kubectl config current-context` errors "not set";
confirmed no kind cluster is up, matching STATE.md's "no kind clusters up"
note). This check requires a live cluster with the TIDE CRDs installed —
standing one up was out of reach given this session's context budget (see
below) and is the first thing a resuming session should do.

## What Task 2 Did NOT Do (and why)

Task 2 requires: delete/recreate/pre-warm a fresh kind cluster, install the
chart, apply this fixture with real (or cheap-tier/stub) sibling images,
drive a real plan-level dispatch on **both** runtimes to completion,
capture six categories of live evidence (run logs, manager log, CRD state,
both siblings' emitted children, the floor verdict, a defect log), assert
six live invariants, root-fix every defect found, re-run until green, and
tear the cluster down — all before this plan's real money is spent in plan
57-15.

This is precisely the kind of multi-hour, many-tool-call, iterative-
debugging operation this session's context budget could not safely
absorb: the mid-session context-warning hook fired (74% used, 26%
remaining) **before Task 1's research was even finished**, well before any
cluster work began. Starting a kind cluster stand-up and a live LLM
dispatch loop at that point risked truncating mid-operation — e.g.
mid-teardown, or mid-commit of captured evidence — which is worse than
stopping cleanly with Task 1 committed and this SUMMARY documenting exactly
what remains.

**This plan is NOT complete.** Task 2 must run in a fresh execution
session, starting from this fixture (already committed) and this
directory's README.md apply order.

### Flagging the known gap Task 2 will hit (per orchestrator's additional_context)

Wave 5's plan 57-13 flagged, but did not fix (out of its scope): `cmd/
tide-reporter` has no `--parent-kind Task` support. A Task-parented planner
dispatch (exactly what `rung: plan` produces) is a genuinely new shape —
every existing planner dispatch is parented by a Milestone/Phase/Plan CRD,
never by a Task. **This is directly in Task 2's path.** If the reporter
(or whatever component materializes/counts the LangGraph sibling's emitted
children) assumes a non-Task parent kind, the live run's candidate
child-count will read 0, and Task 2's acceptance criterion #1
("`children-sibling-1/` contains at least one child JSON") will fail —
not because the LangGraph runtime failed to emit children, but because the
counting/materialization path doesn't yet recognize a Task parent.

This is exactly the class of mechanical defect this plan exists to surface
before the billable rung (plan 57-15). Per the orchestrator's guidance: if
Task 2's live run confirms this bites, it should be named as a product
defect with its root-cause location and root-fixed in the plan that owns
the file (task_controller.go's config-declared-tidepool expansion path
and/or `cmd/tide-reporter`'s parent-kind handling), per this plan's own
Task 2 action text ("Fix every defect found at the root, in the plan that
owns the file, rather than working around it in the fixture").

**Routing recommendation for the orchestrator:** do not advance to plan
57-15 (the billable promotion lap) until a resumed 57-14 Task 2 has
produced `DEFECTS.md` with this gap (and any others) either root-fixed or
explicitly ruled out as not applicable to the Task-parented dispatch path.

## Deviations from Plan

### Auto-fixed Issues

None — Task 1 executed as written, with one interpretive gap-fill:

**1. [Rule 2 - missing critical functionality] Fixture needs a git remote but the plan's file list doesn't include git-http-server plumbing**
- **Found during:** Task 1 authoring — `project.yaml` needs a real
  `targetRepo` for Task 2's live run, but the plan's artifact list scopes
  this directory to Project/Task/SystemCandidate/SystemExperiment/prompt
  only.
- **Fix:** Pointed `targetRepo` at `examples/projects/medium`'s existing
  in-cluster git remote (cross-namespace Service DNS) instead of
  duplicating a git-http-server Deployment in this directory, and
  documented the resulting apply-order dependency (step 0) in the README.
- **Files modified:** `project.yaml`, `README.md`.
- **Commit:** `fcd5e888`.

### Deferred / Not Executed

**Task 2 (Cheap-tier mechanics lap on a fresh kind cluster) — NOT
EXECUTED.** See "What Task 2 Did NOT Do" above. Nothing was root-fixed
because no live run was attempted; `DEFECTS.md` does not exist.

Logged to `deferred-items.md` in the phase directory (see below) for
orchestrator visibility.

## Known Stubs

None in the committed fixture files themselves — every placeholder
(`__CLI_IMAGE__`, `__LANGGRAPH_IMAGE__`, `__CLI_SIBLING_BRANCH__`) is a
documented, apply-time-substituted token, not a hardcoded empty value
flowing into rendered output. The `system-experiment.yaml` `baseline.ref`
placeholder is explicitly called out as **not appliable as-is** in both the
file's header comment and the README's apply-order step 5.

## Threat Flags

None beyond what the plan's own `<threat_model>` already covers — this
plan introduced no new network endpoints, auth paths, or schema changes;
the fixture is inert YAML until Task 2 applies it to a live cluster.

## Self-Check: PASSED

```
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/project.yaml
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/fixture-prompt.md
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/tidepool-task.yaml
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/system-candidate.yaml
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/system-experiment.yaml
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/README.md
FOUND commit fcd5e888 (git log --oneline --all | grep fcd5e888)
```

Missing: Task 2's evidence directory
(`.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-14-rung1-mechanics/`)
does not exist — Task 2 was not executed (documented above, not a
self-check failure of claimed work).
