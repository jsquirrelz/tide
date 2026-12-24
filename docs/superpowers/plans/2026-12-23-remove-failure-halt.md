# Remove `failureProfile` and `FailureHalt` Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** No API field, condition or document promises that a failure stops unrelated work, and the billing resume command runs as printed.

**Architecture:** Delete one concept from the API down. Policy content changes, so every retained fixture bound to a policy digest is re-derived with the product's own formulas, never hand-edited.

**Tech Stack:** Go, Kubebuilder generators, Python worker and qualification drivers.

**Spec:** `docs/superpowers/specs/2026-12-23-remove-failure-halt-design.md`

## Global Constraints

- `charts/tide/values.yaml` does not change. Charts, CRDs, DeepCopy and the worker model change only through their generators.
- Remaining dispatch holds keep their order and 30 s intervals.
- Dated evidence and `adoption-record.md` history stay as written.
- Heavy commands run one at a time. Commits carry no attribution trailer.

## Review Focus

- A Project manifest that still sets `spec.failureProfile`: strict validation refuses it by name (Task 1).
- A Stage or `stageDefaults` that still sets `policy.failure`: strict validation refuses it by name (Task 1).
- A planner that still emits `policy.failure`: the proposal is refused, not silently accepted (Task 1).
- A failed Task beside independent work: the independent Task and Stage dispatch, the dependent does not (Task 2).
- A Project outside the CLI's current namespace: the printed resume command names its namespace (Task 3).

---

### Task 1: Remove the policy setting

**Files:** `api/v1alpha3/{project,stage,shared}_types.go`, `internal/stage/policy.go`, `internal/stage/policy_validation.go`; generated CRDs, chart CRDs, DeepCopy and `stage_planner_emission.py`; fixtures under `internal/stage/testdata` and `pkg/dispatch/testdata`. Tests: `internal/stage/policy_test.go`, `policy_validation_test.go` and the existing envtest API admission file.

- [ ] Write failing tests: strict create of a Project with `failureProfile`, and of a Stage and `stageDefaults` with `policy.failure`, is refused naming the field; `DecodeStageProposals` refuses `policy.failure`; `ResolvePolicy()` has no `failure.profile` source and its JSON has no `failure` key.
- [ ] Run them and see each fail.
- [ ] Delete the fields, types, defaults, override and validation; run `make manifests generate helm gen-langgraph-models`.
- [ ] Re-derive `outcome-subject` and `tidepool-outcome`: a one-off converter reproduces every recorded policy digest, plan digest, seal and execution ID from the old content first, then recomputes them without the setting and rewrites blobs, commits and references to a fixed point. Record the conversion in `provenance.json`. Regenerate both wire goldens with their `TIDE_UPDATE_*` variables.
- [ ] `go test ./internal/stage ./pkg/dispatch` and the worker tests pass; commit.

### Task 2: Remove the halt

**Files:** `internal/stage/task_holds.go`, `internal/controller/{dispatch_helpers,stuck_gauges,task_controller}.go`, `internal/metrics/registry.go`, `internal/systemloop/doc.go`, `cmd/dashboard/api/projects.go`, `scripts/stage-qualification-failure/failure.py`. Delete `internal/controller/failure_halt.go` and its test.

- [ ] Write the rule test: after one Task fails, its dependent holds while an independent sibling and an independent Stage dispatch. Extend an existing test where one covers a case. This pins existing behavior, so prove it by mutation rather than RED.
- [ ] Delete the condition, reason, annotation, check, hold entry, metric label and unused succession vocabulary; move tests that used `FailureHalt` as a sample hold to `VerifyHalt`.
- [ ] Focused controller tests and the failure kit's offline tests pass; commit.

### Task 3: Print a runnable resume command

**Files:** `internal/controller/billing_halt.go`, `stage_outcome_completion_test.go`, `cmd/tide/resume.go`, `docs/cli.md`, `scripts/stage-qualification-failure/`.

- [ ] Change the message test and the kit's `advertised_billing` test to expect `tide resume <project> --namespace <namespace> --billing --project-uid <uid>`; see both fail.
- [ ] Add the namespace to the message; the kit runs the advertised arguments without adding a second namespace.
- [ ] Tests pass; commit.

### Task 4: Documents, review and gates

- [ ] Update the documents and example the spec lists. A search for the removed names returns only dated history, the spec and this plan.
- [ ] An independent reviewer checks the whole branch; fix what it finds.
- [ ] Run the full gate once, serially. Merge, push once to PR #16, then qualify with the live sweep.
