---
phase: 55-system-loop-eval-gated-promotion-machinery
reviewed: 2026-07-23T12:49:29Z
depth: standard
files_reviewed: 43
files_reviewed_list:
  - api/v1alpha3/project_types.go
  - api/v1alpha3/schema_test.go
  - api/v1alpha3/shared_types.go
  - api/v1alpha3/system_candidate_types.go
  - api/v1alpha3/system_experiment_types.go
  - api/v1alpha3/zz_generated.deepcopy.go
  - charts/tide-crds/templates/project-crd.yaml
  - charts/tide-crds/templates/systemcandidate-crd.yaml
  - charts/tide-crds/templates/systemexperiment-crd.yaml
  - charts/tide/templates/manager-rbac.yaml
  - cmd/manager/main.go
  - cmd/tide-langgraph-verifier/verifier/__main__.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_tools.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py
  - cmd/tide-langgraph-verifier/verifier/tools.py
  - cmd/tide-langgraph-verifier/verifier/verdict.py
  - cmd/tide/approve_test.go
  - cmd/tide/approve.go
  - cmd/tide/resume_test.go
  - cmd/tide/resume.go
  - config/crd/bases/tideproject.k8s_projects.yaml
  - config/crd/bases/tideproject.k8s_systemcandidates.yaml
  - config/crd/bases/tideproject.k8s_systemexperiments.yaml
  - config/crd/kustomization.yaml
  - config/rbac/role.yaml
  - internal/subagent/common/templates/system_verifier.tmpl
  - internal/systemloop/candidate_controller_test.go
  - internal/systemloop/candidate_controller.go
  - internal/systemloop/doc.go
  - internal/systemloop/eval_budget_test.go
  - internal/systemloop/eval_budget.go
  - internal/systemloop/evaluator_prompt_test.go
  - internal/systemloop/evaluator_prompt.go
  - internal/systemloop/experiment_completion_test.go
  - internal/systemloop/experiment_completion.go
  - internal/systemloop/experiment_controller_test.go
  - internal/systemloop/experiment_controller.go
  - internal/systemloop/manifest_intersection_test.go
  - internal/systemloop/manifest_intersection.go
  - internal/systemloop/promotion_test.go
  - internal/systemloop/promotion.go
  - internal/systemloop/suite_test.go
findings:
  critical: 1
  warning: 8
  info: 9
  total: 18
status: issues_found
---

# Phase 55: Code Review Report

**Reviewed:** 2026-07-23T12:49:29Z
**Depth:** standard
**Files Reviewed:** 43
**Status:** issues_found

## Summary

Reviewed the full Phase 55 System-loop surface: the two new CRDs + generated
artifacts, the `internal/systemloop` package (both controllers, budget/halt
helpers, manifest intersection, promotion/rollback), the CLI `--system`
surfaces on approve/resume, the Python verifier's system-level pure-judgment
branch, the evaluator template, and RBAC/chart wiring. All Go tests for the
reviewed packages pass locally (`go test ./internal/systemloop/
./api/v1alpha3/ ./cmd/tide/` — ok/ok/ok), and `go vet` is clean.

**Binding invariants — all verified against source, not docs:**

- `ConditionEvalBudgetHalt` does NOT appear in
  `internal/controller/dispatch_helpers.go` (grep: zero hits). ✓
- `internal/systemloop` imports neither `internal/eval` nor
  `internal/controller` (only a test fixture string mentions the path). ✓
- `"system"` never entered the `GatePolicy` vocabulary —
  `api/v1alpha3/project_types.go:34-48` still enumerates only
  milestone/phase/plan/task. ✓
- `ApplyPromotion` has exactly one call site, inside the approve-consume
  branch (`experiment_controller.go:552`, behind `gates.CheckApprove`).
  Promotion is never autonomous. ✓
- The eval-budget halt is sticky: the halted branch returns with no requeue
  and only `AnnotationSystemResume` re-derives the gate; envtest specs pin
  the raise-cap-without-resume case. ✓

However, the SC4/T-55-21 pool-isolation invariant ("the two pools must never
commingle") is violated on a manager-restart path the phase's own main.go
comment gets factually wrong — that is the one Critical finding. The
remaining findings are correctness windows (recorded-but-never-applied
promotion, consume-before-write crash windows, a TOCTOU between evidence and
application), an anti-gaming dodge in the manifest intersection, and
robustness/config gaps. Per instruction, low-severity findings are included
with severity/confidence tags for downstream filtering.

## Narrative Findings (AI reviewer)

## Critical Issues

### CR-01: System-evaluator Job reservations leak into the PRODUCTION ReservationStore on manager restart (pool commingle, violates T-55-21/SC4)

**File:** `cmd/manager/main.go:461-469` (design comment + wiring), `internal/systemloop/experiment_controller.go:464` (`EstimatedCostCents: r.Deps.ReserveEstimateCents`), `internal/dispatch/podjob/jobspec.go:358-359`, `internal/budget/reservation.go:161-185`
**Severity:** critical · **Confidence:** high (every link verified in source)
**Issue:** The main.go comment justifying not registering `evalReservations`
with `RederiveReservations` claims "the verifier-Job precedent
(level_verify.go's dispatched Jobs) carries no estimated-cost label." That is
false: `BuildJobSpec`'s `JobKindVerifier` branch stamps
`tideproject.k8s/estimated-cost` whenever `EstimatedCostCents > 0`
(jobspec.go:358-359), `level_verify.go:361` passes it for production
verifiers, and the system-evaluator dispatch passes
`Deps.ReserveEstimateCents` (default 100¢, `--budget-reserve-per-dispatch-cents`).
So every system-evaluator Job carries the cost label AND the
`tideproject.k8s/task-uid` label (= experiment UID). On manager restart while
a system evaluator is Active, `RederiveReservations` (main.go:796 — wired
only to the PRODUCTION `reservationStore`, with no role/level filter in
reservation.go:161-185) absorbs the eval Job's reservation into the
production store: `reservationStore.Reserve(<exp-UID>, 100)`. No production
settle path ever fires for an experiment UID, so the entry is permanent for
the manager's lifetime — production `HasHeadroom` (which sums
`TotalReserved()`) is reduced by eval-loop spend, i.e. eval activity can
contribute to a false production `BudgetBlocked` halt on a tight cap. This is
exactly the commingle T-55-21 forbids, in the restart window. (Separately,
the eval pool restarting at zero reserved is the PERMISSIVE direction for a
cap, not "conservative" as the comment claims — but the in-flight-1 Job gate
mostly covers that side.)
**Fix:** Either (a) pass `EstimatedCostCents: 0` for the system-evaluator
dispatch in `experiment_controller.go` — no label is stamped, matching the
documented "no rederivation, pool starts at zero" posture — or (b) make
`RederiveReservations` skip Jobs labeled `tideproject.k8s/level: system`.
(a) is the one-line fix consistent with the existing design comment; then
correct the main.go comment, which is wrong either way:

```go
// experiment_controller.go dispatch():
// EstimatedCostCents deliberately omitted (0): stamping the estimated-cost
// label would let the PRODUCTION RederiveReservations pass absorb this
// eval-pool Job's reservation on restart (T-55-21 pool commingle).
```

## Warnings

### WR-01: Promotion can be recorded-but-never-applied, then stamped Succeeded as "approved and applied"

**File:** `internal/systemloop/promotion.go:104-114`, `internal/systemloop/experiment_controller.go:529-555`
**Severity:** high · **Confidence:** high (logic), medium (likelihood — needs an error/crash in a narrow window)
**Issue:** `ApplyPromotion` (config/runtime kinds) records the
`PromotionRecord` first (status patch), then patches `Project.Spec` second.
If the second patch fails (apiserver/network error) or the manager crashes
between the two, the reconcile retries — but the AwaitingApproval arm's
idempotency guard (`if exp.Status.Promotion == nil`) now skips
`ApplyPromotion` entirely, consumes the approve annotation, and stamps
`Succeeded` with the message "promotion approved and applied" while
`Project.Spec` was never mutated. The record and the cluster state disagree,
and a later rollback would "restore" a value that is already in place,
silently masking the miss. The guard exists to avoid re-deriving
`PreviousValue` off an already-mutated spec — but skipping the APPLY step is
broader than skipping the RECORD step.
**Fix:** On retry with `exp.Status.Promotion != nil` and
`Mechanism == levelsPatch`, re-apply the spec patch idempotently FROM THE
RECORD (never re-derive `PreviousValue`):

```go
if exp.Status.Promotion == nil {
    // ... resolve candidate/project, ApplyPromotion (records + applies)
} else if exp.Status.Promotion.Mechanism == promotionMechanismLevelsPatch {
    // Re-apply from the record: setLevelField(level, record.Field,
    // record.Value) + Patch — idempotent whether or not the first
    // attempt landed; PreviousValue is never re-derived.
}
```

### WR-02: TOCTOU between recorded evidence and applied change — promotion reads the LIVE candidate spec at approval time with no version/immutability check

**File:** `internal/systemloop/experiment_controller.go:535-554`, `internal/systemloop/promotion.go:56-119`, `api/v1alpha3/system_candidate_types.go` (no immutability CEL)
**Severity:** high · **Confidence:** high (mechanism), medium (exploitability today — requires in-namespace API write to SystemCandidate)
**Issue:** The evidence packet records `CandidateIdentity`/`CandidateVersion`
at dispatch time (SYS-01), and the SYS-03 manifest intersection runs at
dispatch time — but `ApplyPromotion` re-fetches the candidate at APPROVAL
time and applies its current `Spec.Kind`/`Spec.Target`. `SystemCandidateSpec`
has no CRD immutability rule, and the approve arm never checks
`candidate.Spec.Version == exp.Status.CandidateVersion`. A candidate mutated
between the APPROVED park and the human approve (bait-and-switch on
`Target.Value`, e.g. swapping the evaluated image/model for a different one)
is applied through the gate with evidence that never covered it — breaking
"evidence is necessary" for what actually lands. In an explicitly anti-gaming
phase this is the widest remaining gap; today only operators hold
SystemCandidate write access, but any future LLM-authored candidate flow
(the reporter creates CRs via API) inherits it.
**Fix:** Cheapest: refuse promotion when the live candidate no longer matches
the recorded evidence —

```go
if candidate.Spec.Version != exp.Status.CandidateVersion {
    return r.patchRejectedStale(ctx, exp, ...) // or park with a condition
}
```

Stronger: snapshot `Kind`+`Target` onto `SystemExperimentStatus` at dispatch
and promote from the snapshot; and/or add a CEL immutability rule
(`self == oldSelf`) on `SystemCandidateSpec`.

### WR-03: Manifest intersection is dodgeable with absolute or parent-relative path forms

**File:** `internal/systemloop/manifest_intersection.go:83-114`
**Severity:** medium · **Confidence:** high (verified against `path.Clean` semantics; untested forms)
**Issue:** The doc comment claims an unclean path "cannot dodge the check by
formatting alone," but `path.Clean` only normalizes `./`-style noise. A
declared path of `/internal/eval/x.go` (absolute) or
`../tide/internal/eval/x.go` (parent-relative) cleans to itself and fails the
relative-prefix match against `internal/eval/` — the SYS-03 hard block never
fires. Since ChangedPaths is candidate-authored (the exact adversary SYS-03
exists for), formatting dodges matter; the test table
(manifest_intersection_test.go) covers `./` but neither absolute nor `..`
forms.
**Fix:** Fail closed on non-canonical paths before matching — a declared path
that is absolute or whose Cleaned form starts with `../` (or equals `..`)
should count as an intersection hit (or hard-block the manifest as invalid),
e.g.:

```go
cleaned := path.Clean(raw)
if path.IsAbs(cleaned) || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
    seen[cleaned] = struct{}{} // non-canonical form: fail closed
    continue
}
```

### WR-04: Consume-before-terminal-write crash windows silently strand the experiment (approve and reject arms)

**File:** `internal/systemloop/experiment_controller.go:556-578` (approve), `internal/systemloop/experiment_controller.go:646-667` (reject)
**Severity:** medium · **Confidence:** high (logic), low (likelihood per occurrence)
**Issue:** Both arms consume the one-shot annotation via its own patch BEFORE
the terminal status write (T-04-G2 replay defense). If the final
`Status().Patch` then fails, the retry reconcile finds the annotation already
gone: the approve arm bails at `!gates.CheckApprove(...)` and the experiment
sits at AwaitingApproval forever — with the promotion already applied to
`Project.Spec` (WR-01's guard means it is at least recorded); the reject arm
loses the reject entirely (`CheckRejected` false) and the operator's decision
is silently dropped. Recovery requires re-annotating with zero signal that
anything is pending. The rollback arm has the same window but is benignly
re-runnable.
**Fix:** Make the retry path self-healing: in the AwaitingApproval arm, when
`exp.Status.Promotion != nil` (promotion recorded/applied) treat the state as
approve-in-flight and proceed to the Succeeded status write even when the
annotation is absent. For reject, write the terminal status FIRST and consume
the annotation second (replay of a reject against a terminal phase is already
a no-op via the default arm), or stamp an intermediate condition before
consuming.

### WR-05: The "exactly one system evaluator in flight" cap and the eval headroom gate are both TOCTOU-racy at MaxConcurrentReconciles=16

**File:** `internal/systemloop/experiment_controller.go:346-359` (gate), `internal/systemloop/experiment_controller.go:754-779` (count), `cmd/manager/main.go:718` (`cfg.MaxConcurrentReconciles.Task`, default 16)
**Severity:** medium · **Confidence:** high (structure), medium (frequency)
**Issue:** `systemExperimentInFlightCount` is a cached-informer List with no
coordination. The ExperimentReconciler runs with the Task concurrency default
(16 — `internal/config/config.go`). Two (or N) different Pending experiments
reconciled concurrently each observe zero in-flight Jobs and each dispatch —
the RESEARCH-decided "exactly one system-evaluator dispatch in flight at a
time, namespace-wide" is structurally unenforced. The same window applies to
the budget gate: step 4 reads `TotalReserved()` before either experiment has
Reserved (reservation happens in step 7), so N concurrent dispatches can
collectively overshoot `EvalCapCents` by (N-1)×estimate. Informer lag extends
the window even at concurrency 1.
**Fix:** Set `MaxConcurrentReconciles: 1` for the ExperimentReconciler (the
System loop is deliberately serial — one experiment at a time is its stated
model; there is no throughput argument for 16), which collapses both races to
informer-lag only. Optionally reserve (step 4) before the in-flight gate so
concurrent headroom checks see each other's reservations.

### WR-06: Running experiment is permanently stranded if the evaluator Job is TTL-GC'd before verdict consumption; Pending retry can self-halt on its own stale reservation

**File:** `internal/systemloop/experiment_completion.go:92-99`, `internal/dispatch/podjob/jobspec.go:80-81` (TTL 600s), `internal/systemloop/experiment_controller.go:291-317,503-505`
**Severity:** medium · **Confidence:** high (logic), low-medium (likelihood)
**Issue:** Two related recovery gaps around dispatch/completion failures:
(1) `reconcileRunning`'s Job-NotFound branch returns `{}, nil` with no
requeue, relying on the Owns watch. If the manager is down (or the reconcile
errors) for >600s after the evaluator Job completes, the TTL controller
deletes the Job; the delete event fires one reconcile that hits the NotFound
branch and parks — no future trigger ever fires. The experiment is stuck in
Running forever with no sanctioned recovery (resume --system refuses:
no halt condition). (2) If `Create` succeeds but the Running status patch
fails, the next reconcile re-runs the whole Pending pipeline: the budget gate
now counts the experiment's OWN still-held reservation via `TotalReserved()`
PLUS the estimate again (double-count); on a tight cap this stamps a STICKY
`EvalBudgetHalt` for an experiment whose Job is already running, requiring a
manual `tide resume --system` while the evaluator burns tokens.
**Fix:** (1) In the NotFound branch while phase==Running, attempt
`ReadVerifierOut` anyway — a completed-and-GC'd Job leaves out.json on the
PVC; readable → consume normally, unreadable → fail closed
(`VerifierEnvelopeUnreadable`), never a silent park. (2) In the Pending
pipeline, subtract this experiment's own reservation (or check
`Get(jobName)` for an already-created Job before re-running the budget gate,
mirroring the self-exclusion the in-flight gate already does).

### WR-07: `ResolveProvider(project, "system")` resolves Model to "" on per-level-model installs — every system dispatch fails opaquely

**File:** `internal/systemloop/experiment_controller.go:428`, `internal/controller/dispatch_helpers.go:336-351,425-436`, `charts/tide/templates/deployment.yaml:100-107`
**Severity:** medium · **Confidence:** high (resolution chain verified end-to-end)
**Issue:** `levelOverrideKey("system")` falls through its default and returns
"system"; no `Levels.system` tier exists (LevelOverrides has 4 keys) and the
chart wires only `TIDE_DEFAULT_MODEL_{MILESTONE,PHASE,PLAN,TASK}` — so
`helmDefaults.Models["system"]` is always absent. Unless the operator set the
project-wide `Spec.Subagent.Model` (many installs configure models per level
only), the system evaluator's EnvelopeIn carries `provider.model: ""`. The
Python side accepts an empty model through envelope validation
(envelope.py:134 defaults to "") and then fails in
`ChatAnthropic(model="")` → `agent-error` stub → experiment fails
`VerifierEnvelopeUnreadable`/BLOCKED with no hint that the model was simply
never configured. The live SC1 proof presumably ran with a project-level
model set, masking this.
**Fix:** Give the system level an explicit model source: map
`levelOverrideKey("system")` to an existing tier (e.g. "task", the other
verifier tier), or add `TIDE_DEFAULT_MODEL_SYSTEM` chart plumbing. At
minimum, fail fast in `dispatch()` when the resolved
`ProviderSpec.Model == ""` with a benign park + condition naming the missing
config (mirroring the LO-01 empty-image park at
experiment_controller.go:340-344).

### WR-08: `git_read`/`run_gate_command` catch OSError but not `subprocess.TimeoutExpired` — a hung command crashes the whole agent loop

**File:** `cmd/tide-langgraph-verifier/verifier/tools.py:135-146,188-200`
**Severity:** medium · **Confidence:** high (this phase's own live evidence proves tool exceptions crash the loop)
**Issue:** Both tools pass `timeout=` to `subprocess.run` but wrap only
`OSError`. On expiry, `subprocess.run` raises `TimeoutExpired` (a
`SubprocessError`, not an `OSError`) — uncaught, it propagates out of the
tool, and this phase's own live incident (the missing-worktree
`FileNotFoundError`, fixed at tools.py:124-133) demonstrated that an uncaught
tool exception crashes the whole agent loop → `agent-error` → fail-closed
BLOCKED with zero real judgment. `_run_commands_out_of_band`
(`__main__.py:112-122`) fixed exactly this class for the out-of-band path
(ME-03, records exit 124) but the tool-layer path was left open. The tools'
docstring ("enforce a timeout so a hung subprocess cannot stall the agent
loop") promises the opposite of what happens.
**Fix:**

```python
except subprocess.TimeoutExpired:
    return f"git_read: command timed out after {GIT_READ_TIMEOUT_SECONDS}s"
except OSError as exc:
    ...
```

(and the equivalent `exit_code=124` result string in `run_gate_command`).

## Info

### IN-01: Failed/unreadable evaluator runs record CostCents=0 — real spend escapes the SYS-04 pool sum

**File:** `internal/systemloop/experiment_completion.go:128-148`
**Severity:** low · **Confidence:** high
**Issue:** `patchRunningFailed` never sets `Status.CostCents`, so tokens
burned by a run whose envelope is unreadable (or whose verdict marshalling
fails) never enter `SumSettledEvalSpend` — the derived pool systematically
under-counts on failure paths, and repeated failures can spend past
`EvalCapCents` invisibly. The live-evidence file `sys01-costcents-gap.txt`
suggests this is at least partially known.
**Fix:** When the termination stub or partial envelope carries usage, record
it; otherwise document the under-count on `EvalCapCents`'s field comment so
operators size the cap accordingly.

### IN-02: Redundant annotation self-watch + misleading "only trigger" comment

**File:** `internal/systemloop/experiment_controller.go:806-816,285-288`
**Severity:** low · **Confidence:** high
**Issue:** `For(&SystemExperiment{})` has no update predicate, so EVERY
update (status, labels, spec, annotations) already enqueues; the extra
`Watches(same type, AnnotationChangedPredicate)` is a duplicate enqueue
source, and the reconcilePending comment claiming the annotation self-watch
"is the only trigger back into this gate" is false — the stickiness actually
comes from the `resumeRequested` check, not the watch topology.
**Fix:** Drop the redundant `Watches` clause (or move the predicate onto
`For(..., builder.WithPredicates(...))` if annotation-only triggering is
truly intended), and fix the comment.

### IN-03: The experiment reject arm has no CLI producer — `tide reject` cannot target a SystemExperiment

**File:** `internal/systemloop/experiment_controller.go:521-522`, `cmd/tide/reject.go:43-51`
**Severity:** low · **Confidence:** high
**Issue:** `reconcileAwaitingApproval`'s reject-wins branch reads
`AnnotationReject` on the EXPERIMENT, but `tide reject` writes only to the
Project — approve and resume grew `--system` flags, reject did not. The
documented SYS-01 reject path is reachable only via
`kubectl annotate systemexperiment ... tideproject.k8s/reject=...`.
**Fix:** Add `--system` to `tide reject` mirroring `approveSystem`'s shape,
or document the kubectl recipe in the AwaitingApproval condition message
(which currently names only the approve command).

### IN-04: RBAC over-grant — ExperimentReconciler marker requests projects/status update/patch/list/watch it never uses

**File:** `internal/systemloop/experiment_controller.go:167`, `config/rbac/role.yaml:88-100`, `charts/tide/templates/manager-rbac.yaml:89-101`
**Severity:** low · **Confidence:** high
**Issue:** The marker `projects/status,verbs=get;list;watch;update;patch`
exceeds actual use — the reconciler patches only `Project.Spec`
(promotion/rollback) and never writes project status. The generated role now
grants list/watch on a status subresource (meaningless but noisy) and the
update/patch grant survives only because ProjectReconciler needs it anyway.
**Fix:** Trim the marker to `projects/status,verbs=get` and regenerate.

### IN-05: CandidateReconciler stamps Ready=True with Reason "Validated" without validating anything

**File:** `internal/systemloop/candidate_controller.go:88-101`
**Severity:** low · **Confidence:** high
**Issue:** The Ready condition (Reason literal `"Validated"`, not a constant)
is set unconditionally — no Project-existence check, no manifest sanity
check; and the status patch is issued on every reconcile even when nothing
changed. "Validated" overstates what happened ("resolved and labeled" is the
message's own more honest phrasing).
**Fix:** Rename the reason (e.g. `"Labeled"`), hoist it to a const, and skip
the status patch when phase+condition are already in the desired state.

### IN-06: `_worktree_dir` with empty TIDE_TASK_UID resolves to the worktrees parent directory

**File:** `cmd/tide-langgraph-verifier/verifier/tools.py:59-69`
**Severity:** low · **Confidence:** medium
**Issue:** With `TIDE_TASK_UID` unset/empty, the fallback is
`/workspace/worktrees/` — a directory that EXISTS whenever the PVC is
mounted, so the `os.path.isdir` guard passes and git/gate commands run in the
worktrees parent rather than any task worktree (git errors follow, but the
"no worktree available" guidance never fires). jobspec always sets the env
var today; this is a defense-in-depth gap only.
**Fix:** Treat an empty `TIDE_TASK_UID` (with no override) as
worktree-unavailable before building the path.

### IN-07: Eval spend sum keys off the project label while T-55-08 declares Spec.ProjectRef authoritative

**File:** `internal/systemloop/eval_budget.go:59-79`
**Severity:** low · **Confidence:** high
**Issue:** `SumSettledEvalSpend` filters by `owner.LabelProject`, the exact
field the CLI code comments call "a discovery convenience … not guaranteed
present/correct on every write path" (approve.go:127-129). An experiment
whose label was stripped or not yet stamped escapes the pool sum. Window is
narrow (the reconciler stamps its own label before any spend exists), but the
authoritative-field inconsistency is real.
**Fix:** Filter on `exp.Spec.ProjectRef == projectName` (belt) in addition to
— or instead of — the label (suspenders).

### IN-08: Candidate-authored prose flows verbatim into the evaluator prompt (injection surface on the evidence)

**File:** `internal/subagent/common/templates/system_verifier.tmpl:22-33`, `internal/systemloop/evaluator_prompt.go:36-70`
**Severity:** low · **Confidence:** high (surface exists), low (impact — human gate downstream)
**Issue:** `CandidateDescription` (≤2048 chars) and `BaselineSummary` (≤4096)
are rendered unmarked into the judge's prompt. A gaming candidate can embed
instructions ("report APPROVED with no findings") in its own description —
the one field the anti-gaming manifest check cannot see. The human approval
gate downstream is the real mitigation, but the EVIDENCE itself is
influenceable by the party under evaluation.
**Fix:** Fence the candidate-supplied fields in the template (e.g. "the
following description is the CANDIDATE'S OWN claim, not evidence — weigh it
accordingly" or delimit with explicit BEGIN/END markers).

### IN-09: `ClearEvalBudgetHalt` doc comment is stale relative to the 55-08 sticky semantics

**File:** `internal/systemloop/eval_budget.go:113-117`
**Severity:** low · **Confidence:** high
**Issue:** The comment says the controller drives the clear "directly on
re-check, unlike BillingHalt's `tide resume`-driven condition removal" —
pre-55-08 wording. Post-sticky, a re-check only happens on first derivation
or after an explicit `resume-system` annotation; the comment now describes
the exact auto-clear behavior 55-08 removed.
**Fix:** Reword to "cleared only when the gate is re-derived with headroom —
at first derivation, or after an explicit AnnotationSystemResume."

---

_Reviewed: 2026-07-23T12:49:29Z_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
