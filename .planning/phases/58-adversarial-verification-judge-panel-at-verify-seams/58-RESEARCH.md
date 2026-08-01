# Phase 58: Adversarial Verification (Judge Panel) at Verify Seams - Research

**Researched:** 2026-08-01
**Domain:** K8s controller dispatch fan-out; LLM-judge verdict aggregation; TIDE's existing verifier seam
**Confidence:** MEDIUM-HIGH (code paths are directly read/verified; the K-sibling dispatch mechanism is a genuine open design fork the planner must resolve, not something training data or docs settle)

## Summary

Phase 58 (FAN-03) asks one existing verify seam to run K independent verifier
Jobs against the SAME already-completed artifact and converge their K
`GateDecision`s into ONE `GateDecision` via a deterministic (in-controller,
non-billable) reduce rule — never touching the wire schema
(`pkg/dispatch.GateDecision`/`Verdict`) that `ClassifyVerdict` and every
downstream consumer already trust. ROADMAP.md's success criteria say "A
verify seam" (singular) and "K sibling verifier Jobs" — this is scoped to
**one** seam, not all five (Task/Plan/Phase/Milestone/Project), matching the
project's grow-per-consumer convention.

The central research finding is that **Phase 56's tidepool CR-fan-out
primitive does not fit this shape as-is**. `ExpandTidepool`
(`internal/reporter/materialize.go:451`) fans out by deep-cloning the WHOLE
base `Task` (`FilesTouched`/`DeclaredOutputPaths`/`PromptPath`/
`Verification`) into N sibling Task CRs that each independently attempt the
SAME work, then D-07's branch-per-sibling git isolation and the D-A4
winner-carry machinery pick ONE winning **product**. That is exactly right
for a shadow-pair (Phase 57) or generate-and-filter (Phase 59, FAN-04) — it
is the wrong shape for a judge panel, where there is only ONE product (the
executor's already-completed output) and K **opinions** about it. There is
no "winner branch" to carry; there is only a vote to converge. Reusing
`ExpandTidepool` literally would require inventing a verify-specific
materialization path that clones nothing and dispatches Verifier-kind
(read-only) Jobs instead of Executor-kind Jobs — schema and code surface
roughly as large as building the K-Job fan-out directly inside the EXISTING
`dispatchVerifier`/`handleVerifierCompletion` pair.

The concrete, code-grounded recommendation (see Architecture Patterns) is:
**extend the existing single-verifier dispatch/consume functions
(`task_controller.go:2545` `dispatchVerifier`, `task_controller.go:3891`
`handleVerifierCompletion`) to fan out K verifier Jobs with per-seat
overrides, read all K termination envelopes by seat label (not "highest
attempt" — the existing `ReadVerifierOut` selection rule silently breaks
under K same-attempt pods), and fold K `GateDecision`s into ONE in Go before
the code hits `ClassifyVerdict`.** This satisfies SC2 ("verdict schema rides
unchanged") for free — every downstream function
(`hasDeterministicFailure`, `repairOrHalt`, `markVerifiedSucceeded`,
`haltVerify`) stays byte-identical, seeing exactly one `GateDecision` same
as today. It does NOT touch `TidepoolSpec`/`ExpandTidepool`/tidepool CR
materialization at all — those stay Phase 56/57/59's exclusive territory.

**Primary recommendation:** Build the K-judge panel as a parallel, lighter
mechanism scoped to the verifier dispatch/consume pair for the Task level
only — a `PanelSeat` config array (Vendor/Model/Lens, mirroring
`DispatchOverride`'s shape) resolved from a new chart surface under
`subagent.verify.levels.task.panel`, K Jobs labeled by seat index, and an
in-controller `reduceGateDecisions([]GateDecision, strategy, minSuccess)
GateDecision` function living beside `countQuorumApprovals` in spirit but
operating on verdicts, not on sibling Task CRs.

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| K-Job dispatch admission (concurrency/cost rails) | Manager (controller) | Chart config | Same tier as today's single-verifier dispatch (`dispatchVerifier`) — no new tier introduced |
| Per-seat prompt/model diversity | Manager (Go template render) | Chart config (seat list) | Prompts render controller-side today (`buildVerifierEnvelopeIn` + `common.LoadPromptTemplate`); K prompts are K renders of the SAME template with a per-seat lens variable, not K new template files |
| Judge execution (each seat) | LangGraph verifier image (`cmd/tide-langgraph-verifier`) | — | Unchanged — each seat is an ordinary read-only verifier Job, Role="verifier" |
| Verdict aggregation (reduce) | Manager (controller, Go) | — | SC1 says "deterministic reduce policy" — in-controller, no billable Job, mirrors Phase 56 D-04's deterministic execution class |
| Verdict consumption (repair/approve/halt routing) | Manager (controller, Go) | — | UNCHANGED — `handleVerifierCompletion`'s `ClassifyVerdict` switch never learns K exists |
| Cost/concurrency bounding | Manager (controller, Go) | Chart config | Two EXISTING, currently-uncoordinated rails collide here (`defaultVerifierConcurrencyCap=2` and FAN-02's `maxShape`/aggregate-cap) — must be reconciled, see Common Pitfalls |

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| FAN-03 | Adversarial verification runs at verify seams — N independent refuter-evaluators with a deterministic reduce policy (quorum/dominance rules recorded in config), diversity-aware (distinct prompts/lenses), riding the existing verdict schema | Architecture Patterns (K-Job fan-out inside `dispatchVerifier`/`handleVerifierCompletion`), Code Examples (seat config + reduce function), Common Pitfalls (concurrency cap collision, pod-selection-by-attempt breakage), Validation Architecture |
</phase_requirements>

## Standard Stack

No new external libraries. This phase is pure extension of TIDE's own Go
controller code and existing Python LangGraph verifier image — the
`ROLE_REGISTRY["verifier"]` role, `ToolStrategy(GateDecision)`, and
`create_agent` wiring in `cmd/tide-langgraph-verifier/verifier/agent.py`
already exist and need zero Python-side changes for K judges to run (each
seat is an ordinary, unmodified verifier-role dispatch — only the Go
dispatch/consume/reduce layer changes).

### Core
| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| (none — internal extension only) | — | — | — |

### Package Legitimacy Audit

Not applicable — this phase introduces no new external package
dependencies in any ecosystem (Go, Python, or otherwise). `slopcheck` was
not run because there is nothing to check.

## Architecture Patterns

### System Architecture Diagram

```
Task (contract-bearing, executor attempt already Succeeded)
   |
   v
checkVerifyingState (task_controller.go:990)
   |
   v
dispatchVerifier  --- TODAY: dispatches ONE Job ------------------------> 1 verifier pod
   |                                                                          |
   |  PHASE 58: loop seats 0..K-1                                            |
   +--> resolve K PanelSeats (chart: subagent.verify.levels.task.panel)      |
   +--> buildVerifierEnvelopeIn(seat)  [renders task_verifier.tmpl           |
   |      with {{.Verify.Lens}} = seat.Lens, Provider = seat.Vendor/Model]   |
   +--> BuildJobSpec x K, JobName = VerifierJobName(...)+"-seat"+i           |
   +--> label each Job/Pod: role=verifier, task-uid=<task.UID>,              |
   |      NEW: verify-seat=<i>                                               |
   v                                                                          v
K verifier pods run in parallel (read-only, ReadOnly:true)         each writes its own
   |                                                                TerminationStub
   |  (concurrency-cap + cost-reservation admission — see Pitfalls)  {GateDecision, ...}
   v
handleVerifierCompletion  --- TODAY: reads ONE envelope ------------> readVerifierEnvelope
   |
   |  PHASE 58: readVerifierPanelOut lists ALL K pods by
   |    {task-uid, role=verifier, attempt} and selects by verify-seat
   |    label (NOT "highest attempt" — that rule silently picks 1 of K)
   v
K GateDecisions
   |
   v
reduceGateDecisions(decisions, strategy, minSuccess)   <-- NEW, in-controller,
   |                                                        deterministic, no Job
   |   quorum:    >= minSuccess seats APPROVED -> APPROVED; else majority verdict
   |   dominance: ANY seat BLOCKED -> BLOCKED; else ANY REPAIRABLE -> REPAIRABLE;
   |              else APPROVED
   v
ONE GateDecision  (byte-identical shape to today's single-verifier output)
   |
   v
json.Marshal + pkgdispatch.ClassifyVerdict   <-- UNCHANGED (SC2)
   |
   v
handleVerifierCompletion's existing switch: repairOrHalt / markVerifiedSucceeded / haltVerify
   (UNCHANGED — every downstream function is verdict-count-blind)
```

### Recommended Project Structure

No new top-level packages. Additions land in existing files by convention:

```
internal/controller/
├── task_controller.go       # dispatchVerifier extended to loop K seats;
│                             # handleVerifierCompletion extended to read K
│                             # and call the new reduce function first
├── verify_panel.go          # NEW — mirrors tidepool.go's file-header-as-
│                             # design-doc convention: reduceGateDecisions,
│                             # PanelSeat resolution, seat-label helpers
├── dispatch_helpers.go       # resolveVerifyPanelSeats (chart precedence,
│                             # mirrors resolveVerifierModel/Vendor's shape)
api/v1alpha3/
├── shared_types.go           # (only if config needs CRD-level override —
│                             # see Open Questions on chart-only vs CRD)
internal/dispatch/podjob/
├── backend.go                # ReadVerifierOut generalized or a new
│                             # ReadVerifierPanelOut sibling method
internal/subagent/common/templates/
├── task_verifier.tmpl        # add ONE new optional {{if .Verify.Lens}}
│                             # block — NOT K new template files
charts/tide/values.yaml
├── subagent.verify.levels.task.panel: {k, seats: [{vendor,model,lens}],
│    reduce: {strategy, minSuccess}}   # NEW chart surface
test/integration/kind/
├── verify_panel_ceiling_test.go   # zero-spend mechanics prong (mirrors
│                                   # tidepool_ceiling_test.go)
├── testdata/verify-panel-fixture/ # billable prong fixture
```

### Pattern 1: Deterministic reduce over K verdicts (quorum/dominance)

**What:** An in-controller Go function that takes K `*pkgdispatch.GateDecision`
values plus a strategy name and `minSuccess`/threshold, and returns exactly
one `GateDecision`. No billable Job — matches SC1's "deterministic reduce
policy."

**When to use:** After all K verifier pods for one attempt have reached a
terminal phase (mirrors D-08's "all-terminal" gating from Phase 56, but the
"terminal" unit here is a POD/Job, not a sibling Task CR — there is no Task
CR per seat).

**Precedent already in the codebase for "dominance":**
`task_controller.go:2833` `hasDeterministicFailure` already implements a
one-judge version of dominance — "a red gate-command Finding dominates even
a top-level APPROVED verdict, controller-side" (D-06, checked AFTER
`ClassifyVerdict` in `handleVerifierCompletion`). FAN-03's "dominance" reduce
rule generalizes this exact idea across K judges: any BLOCKED verdict (or
any deterministic-Finding-bearing verdict) among the K dominates the panel's
final verdict, regardless of the other K-1 votes.

**Precedent for "quorum":** `tidepool.go:250` `countQuorumApprovals` already
counts `Status.LoopStatus.LastEvaluation.Decision == APPROVED` across
sibling Task CRs and requires `approvals >= minSuccess`. FAN-03's quorum
rule is the same vote-counting logic applied to K `GateDecision.Verdict`
values directly (no Task CR indirection needed, since the K decisions are
already in hand as Go values, not something that must be read back off a
CRD's `Status`).

```go
// Source: pattern derived from internal/controller/tidepool.go's
// countQuorumApprovals (existing, task_controller.go's hasDeterministicFailure
// (existing, :2833) — NOT existing code, illustrative shape only.
func reduceGateDecisions(decisions []pkgdispatch.GateDecision, strategy string, minSuccess int) pkgdispatch.GateDecision {
	switch strategy {
	case "dominance":
		for _, d := range decisions {
			if d.Verdict == pkgdispatch.VerdictBlocked {
				return dominantDecision(d, decisions) // BLOCKED wins outright
			}
		}
		for _, d := range decisions {
			if d.Verdict == pkgdispatch.VerdictRepairable {
				return dominantDecision(d, decisions) // any REPAIRABLE beats APPROVED
			}
		}
		return mergedApproved(decisions)
	case "quorum":
		approvals := 0
		for _, d := range decisions {
			if d.Verdict == pkgdispatch.VerdictApproved {
				approvals++
			}
		}
		if approvals >= minSuccess {
			return mergedApproved(decisions)
		}
		return dominantDecision(worstOf(decisions), decisions) // fail-closed: below quorum never collapses to APPROVED
	default:
		// CRD/config enum validation should make this unreachable; fail
		// closed defensively (mirrors dispatchTidepoolReduce's default case).
		return pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: fmt.Sprintf("unknown panel reduce strategy %q", strategy)}
	}
}
```

Findings from ALL K judges should be unioned into the merged `GateDecision`
(coverage-not-conservatism — the same directive `task_verifier.tmpl` already
states applies to a single judge's finding set: "Coverage is your job, not
triage"). Losing a dissenting judge's findings when the panel converges on
APPROVED would silently discard exactly the adversarial signal this phase
exists to capture.

### Pattern 2: Per-seat diversity via ONE template + a lens variable

**What:** `task_verifier.tmpl` (`internal/subagent/common/templates/`)
renders controller-side today via `common.LoadPromptTemplate("verifier",
"task")` inside `buildVerifierEnvelopeIn`. It is NOT byte-ratcheted (only
the 5 planner/executor templates carry the STRICT ratchet convention per
CLAUDE.md — "recorded decision: verifier/reduce/shadow templates are pinned
by render tests instead"), so it is safe to extend without the ratchet
bookkeeping the planner templates require.

**When to use:** For "distinct prompts" (SC1) — inject a per-seat `Lens`
string into `VerifyContext` (`pkg/dispatch/envelope.go:614`) rather than
authoring K separate `.tmpl` files. Example lenses: "security-focused —
actively hunt for injection/secrets/permission issues", "adversarial —
assume the executor is trying to game the gate command", "spec-fidelity —
judge strictly against the locked contract text, ignore code elegance."

```
// Source: pattern extends internal/subagent/common/templates/task_verifier.tmpl
{{if .Verify.Lens}}
Your panel seat's specific focus for THIS pass (in addition to the base
verdict semantics above — this narrows your attention, it does not relax
the coverage directive):
{{.Verify.Lens}}
{{end}}
```

**Per-seat model/vendor diversity:** `resolveVerifierVendor`/
`resolveVerifierModel` (`dispatch_helpers.go:708,729`) resolve ONE
model/vendor per level today (chart tier -> `ResolveProvider` borrow). A
`PanelSeat{Vendor, Model, Lens}` struct — deliberately shaped like the
EXISTING `DispatchOverride` (`api/v1alpha3/task_types.go:250`, which already
carries `Image`/`Vendor`/`Model`) — should carry the per-seat override, with
the same chart-then-compiled-fallback precedence
`resolveVerifierVendor`/`resolveVerifierModel` already use as the base. The
`DispatchOverride` doc comment at `task_types.go:247` says FAN-03's diversity
"MUST NOT be pre-built" on `TidepoolSpec.SiblingOverrides` — this is a
signal that a NEW, verify-panel-scoped struct (not a reuse of
`TidepoolSpec.SiblingOverrides` itself) is the intended landing spot, even
though its FIELD SHAPE (Vendor/Model[+Lens]) should mirror
`DispatchOverride`'s.

### Anti-Patterns to Avoid

- **Reusing `ExpandTidepool`/`TidepoolSpec` for verify-panel siblings.**
  `ExpandTidepool` clones the WHOLE base Task (`FilesTouched`,
  `DeclaredOutputPaths`, `PromptPath`, `Verification`) into N independent
  Executor-kind dispatches — appropriate for "K attempts at the same work"
  (shadow-pair/generate-filter), wrong for "K opinions about one already-done
  artifact." Forcing this shape would require either (a) K sibling Task CRs
  that do literally nothing (a synthetic no-op executor phase) just so a
  verify seam can attach to each, or (b) teaching `ExpandTidepool` a second,
  fundamentally different materialization mode (Verifier-kind, ReadOnly,
  pointed at a shared TARGET task rather than each sibling's own work) —
  either path is a larger, riskier schema change than extending the
  EXISTING `dispatchVerifier`/`handleVerifierCompletion` pair directly.
- **Selecting a verifier envelope by "highest attempt" once K seats share
  one attempt.** `PodStatusEnvelopeReader.ReadVerifierOut`
  (`internal/dispatch/podjob/backend.go:226`) picks the pod with the
  numerically highest `owner.LabelAttempt` among `{task-uid, role=verifier}`
  pods. With K seats dispatched at the SAME attempt, this degrades to
  arbitrary (Go map/list iteration order) single-pod selection — silently
  discarding K-1 verdicts. A seat-aware selector (list ALL matching pods,
  key by a new `verify-seat` label, require all K present before reducing)
  is mandatory, not optional polish.
- **Letting the reduce collapse missing/partial findings.** Per
  `task_verifier.tmpl`'s existing coverage directive and the project's
  "verify subagents prompt for coverage, not conservatism" convention
  (CLAUDE.md), the merged `GateDecision.Findings` must be the UNION of all K
  judges' findings, not just the dominant/winning judge's — otherwise a
  panel of 3 that converges 2-APPROVED/1-BLOCKED-on-a-real-issue reports
  APPROVED with the dissenting finding silently dropped, defeating the
  point of adversarial verification.
- **Treating the ESC-04 verifier concurrency cap and the FAN-02 tidepool
  rails as already-coordinated.** They are two separate, currently-unrelated
  gates (see Common Pitfalls) — a plan that only touches one will silently
  leave the other capping K-judge dispatch at 2.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| Verdict schema | A new "panel verdict" JSON shape | The existing `pkg/dispatch.GateDecision`/`Verdict` (`pkg/dispatch/verdict.go`) | SC2 explicitly requires the existing schema unchanged; `ClassifyVerdict`'s fail-closed parsing already covers every consumer |
| Fail-closed empty/malformed verdict handling | New nil-checks scattered across the reduce | `pkgdispatch.ClassifyVerdict` (already fail-closed: empty/malformed/unrecognized -> BLOCKED) called on the REDUCED decision, exactly as today | One fail-closed chokepoint, not two (reduce-time AND classify-time) |
| Cost reservation for K parallel Jobs | A bespoke K-Job reservation ledger | Phase 56 D-13's incremental-charge pattern (`ensureTidepoolGroupReservation`, `tidepool_rails.go:330`) as the MODEL to mirror (reserve K×estimate up front, subtract what's already reserved on re-reconcile) | The exact "double-count on re-check" bug this pattern already fixed (D-13's own regression note) will reproduce if a naive per-seat `Reserve` call runs on every reconcile |
| Per-seat model/vendor resolution | A new resolver from scratch | The existing chart-then-`ResolveProvider`-borrow precedence shape from `resolveVerifierVendor`/`resolveVerifierModel` (`dispatch_helpers.go:708,729`), parameterized by seat index | Keeps ONE precedence-chain idiom project-wide (`ResolveProvider`/`resolveImage`/`ResolveLoopPolicy`/`resolveVerifierModel` all already share this shape) |

**Key insight:** Nearly everything FAN-03 needs already exists in a
single-instance form somewhere in the codebase — dominance
(`hasDeterministicFailure`), quorum (`countQuorumApprovals`), chart-tier
model/vendor override (`resolveVerifierVendor`/`Model`), fail-closed verdict
parsing (`ClassifyVerdict`), and incremental group reservation (D-13). The
work is generalizing each from "one" to "K," not inventing new primitives.

## Common Pitfalls

### Pitfall 1: The verifier concurrency cap silently strangles K>2 panels

**What goes wrong:** `defaultVerifierConcurrencyCap = 2`
(`task_controller.go:2509`) is a hardcoded, project-scoped (not per-task, not
chart-configurable) cap checked by `verifierInFlightCount`
(`dispatch_helpers.go:1112`) BEFORE every verifier Job dispatch, across
`dispatchVerifier` (Task), `dispatchPlanVerifier` (Plan), and
`dispatchLevelVerifier` (Phase/Milestone/Project) alike. It counts ALL
non-terminal `role=verifier` Jobs in the project, not scoped to one task's
panel. A K=3 panel for a single task would have its 3rd seat deferred
(`RequeueAfter: 10s`) indefinitely if ANY other verifier dispatch is also
in flight project-wide — and even with nothing else running, K=3 already
exceeds the cap of 2 before the panel's own siblings are counted against
each other.

**Why it happens:** The cap was sized (ESC-04, ~Phase 51/52) for "at most
one verifier per contract-bearing dispatch, plus maybe one more from a
different task" — it predates any notion of one task needing K
simultaneous verifier pods.

**How to avoid:** Either (a) raise/parametrize the cap via chart config and
size it to accommodate at least K, or (b) treat a panel's K seats as ONE
atomic admission unit (bypass the per-Job defer for panel-member Jobs and
gate the WHOLE panel's dispatch on `inFlight + K <= cap` in one check,
mirroring D-12's `tidepoolWaveCapCheck` HOLD-the-whole-group semantics
rather than defer-one-Job-at-a-time semantics).

**Warning signs:** A K-judge panel that dispatches seat 0 and seat 1
immediately but seat 2 (and beyond) never leaves `Pending`/`Verifying` —
`kubectl get jobs -l tideproject.k8s/role=verifier` will show fewer than K
Jobs Running long after dispatch was attempted.

### Pitfall 2: "Highest attempt wins" pod selection breaks under same-attempt K siblings

**What goes wrong:** `ReadVerifierOut` (`backend.go:226`) selects exactly
ONE verifier pod's termination message per `{task-uid, role=verifier}` pair,
by highest `owner.LabelAttempt`. K seats dispatched at the same attempt
number all share that label value — the function's `attempt > bestAttempt`
comparison degrades to "last one iterated wins" (Go's `client.List` does not
guarantee stable pod ordering), silently discarding K-1 verdicts and
non-deterministically picking which one "counts."

**Why it happens:** The function was built for the single-verifier-per-attempt
model (Phase 51) where "highest attempt" correctly disambiguates repair-loop
retries of the SAME logical verify step. It was never designed to
distinguish PARALLEL siblings at the SAME attempt.

**How to avoid:** Add a new label (e.g. `tideproject.k8s/verify-seat`) at
Job-create time and build a seat-aware reader that requires exactly K
distinct seat values present (fail-closed/park if fewer than K terminal pods
exist yet — mirrors `computeTidepoolReadiness`'s "not all terminal yet ->
ordinary requeue" discipline) before invoking the reduce.

**Warning signs:** A live K-judge run where `kubectl get pods -l
tideproject.k8s/task-uid=<uid>,tideproject.k8s/role=verifier` shows K
terminated pods but the Task's recorded verdict/findings only ever reflect
one judge's output.

### Pitfall 3: Findings loss on convergence (defeats the point of adversarial verification)

**What goes wrong:** A reduce that returns ONE of the K `GateDecision`
values verbatim (the "winning" one) — rather than merging
`Findings` across all K — silently discards every dissenting judge's
evidence the moment the panel converges on a majority/dominant verdict.

**Why it happens:** It is the simplest possible implementation of "pick the
dominant/quorum verdict" and superficially satisfies SC1/SC2 (the schema is
still `GateDecision`, the verdict is still deterministic) while quietly
defeating the phase's actual purpose.

**How to avoid:** Explicitly union `Findings` from all K decisions into the
merged result (see Pattern 1's `mergedApproved`/`dominantDecision` helpers)
— coverage-not-conservatism applies to the panel's aggregate output exactly
as it applies to a single judge's output today.

**Warning signs:** A live-proof run with an intentionally-planted
BLOCKED-worthy defect that a `quorum` (2-of-3 APPROVED) panel converges past
without the dissenting judge's finding surfacing anywhere in the Task's
recorded verdict.

### Pitfall 4: D-13's "incremental charge" bug reproduces if seat reservation isn't group-aware

**What goes wrong:** Phase 56's own D-13 fix (`tidepool_rails.go:371-387`,
"the D-14.2 billable-proof deadlock") shows the exact failure mode: charging
the FULL K×estimate total on every reconcile (rather than the incremental
delta over what's already reserved for the group) makes the reservation
grow unboundedly and can deadlock a group once the budget cap is under
roughly 2x the group total.

**Why it happens:** A naive per-seat dispatch loop that calls
`Reservations.Reserve` once per seat on every reconcile (rather than once
per group, idempotently) reproduces this exact bug in a new code path.

**How to avoid:** Reserve the WHOLE K-seat total atomically at first
dispatch (mirroring `ensureTidepoolGroupReservation`'s pattern even though
this phase's mechanism is not the tidepool CR primitive), and make
re-reconcile idempotent by tracking what's already reserved per seat UID
(or per panel-group key) before charging any delta.

**Warning signs:** `Project.Status.budget` climbing faster than K× the
per-seat estimate, or a panel that never dispatches its later seats once a
budget cap is set anywhere near K× the per-seat cost.

### Pitfall 5: Chart `values.yaml` is a FIXED contract — new panel config needs the binary-catches-up discipline

**What goes wrong:** Adding `subagent.verify.levels.task.panel` to
`values.yaml` without the matching Go-side `VerifyDefaults`/env-var wiring
(mirroring `resolveVerifierVendor`'s "TIDE_VERIFIER_VENDOR" env pattern) —
or vice versa — leaves either a silently-ignored chart key or a
manager-crashing missing env var.

**Why it happens:** This project's own CLAUDE.md flags this exact class of
bug repeatedly (chart FIXED contract, binary catches up, never reverse) —
Phase 53/54's own history shows this drift happening when a new verify-tier
knob was added.

**How to avoid:** Land the chart key and the `cmd/manager/main.go`/`env.go`
wiring in the SAME commit, and add the ci.yaml-only gates
(`make lint`, `verify-dashboard-freshness` if the dashboard renders panel
info, kind image-pin tests) to this phase's own verification per the
standing v1.0.8/v1.0.9 lesson (STATE.md Blockers/Concerns) rather than
deferring to release pre-flight.

## Code Examples

### Existing single-verifier dispatch (the extension point)

```go
// Source: internal/controller/task_controller.go:2545 (dispatchVerifier, current)
func (r *TaskReconciler) dispatchVerifier(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) (result ctrl.Result, reserved bool, err error) {
	// ... concurrency cap check (verifierInFlightCount) ...
	// ... vendor gate check ...
	// ... ONE token, ONE buildVerifierEnvelopeIn, ONE podjob.BuildJobSpec, ONE Create ...
}
```

### Existing dominance precedent (single-judge)

```go
// Source: internal/controller/task_controller.go:2833
func hasDeterministicFailure(gd *pkgdispatch.GateDecision) bool {
	if gd == nil {
		return false
	}
	for _, f := range gd.Findings {
		if f.Severity == gateCommandFindingSeverity && f.Dimension == gateCommandFindingDimension {
			return true
		}
	}
	return false
}
```

### Existing quorum precedent (across sibling Task CRs — adapt the VOTE logic, not the Task-CR indirection)

```go
// Source: internal/controller/tidepool.go:250
func countQuorumApprovals(siblings []tideprojectv1alpha3.Task) int {
	approvals := 0
	for i := range siblings {
		s := &siblings[i]
		if s.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
			continue
		}
		le := s.Status.LoopStatus.LastEvaluation
		if le == nil || le.Decision == "" || le.Decision == string(pkgdispatch.VerdictApproved) {
			approvals++
		}
	}
	return approvals
}
```

### Existing fail-closed verdict classification (unchanged consumer)

```go
// Source: pkg/dispatch/verdict.go:102
func ClassifyVerdict(raw json.RawMessage) Verdict {
	if len(raw) == 0 {
		return VerdictBlocked // empty JSON
	}
	var parsed struct {
		Verdict string `json:"verdict"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return VerdictBlocked // malformed
	}
	switch Verdict(parsed.Verdict) {
	case VerdictApproved, VerdictRepairable, VerdictBlocked:
		return Verdict(parsed.Verdict)
	default:
		return VerdictBlocked // missing/unrecognized verdict field
	}
}
```

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|---------------|--------|
| One verifier Job per contract-bearing dispatch (Task/Plan/Phase/Milestone/Project) | K sibling verifier Jobs at ONE seam, reduced deterministically | This phase (FAN-03) | Adversarial coverage — a single judge's blind spot no longer silently gates the whole loop |
| `ReadVerifierOut` selects by highest attempt | Must become seat-aware for panel dispatches | This phase | Existing selection logic is a latent single-point-of-failure for ANY future K-parallel verifier work, not just this phase |

**Deprecated/outdated:** Nothing in the existing verify seam is deprecated
by this phase — the single-verifier path (K=1, the default/unset case) must
keep working byte-identically for every level this phase does NOT touch
(Plan/Phase/Milestone/Project), and for the Task level when panel config is
absent (K=1 degenerate case, mirroring Phase 56's own "N=2 is the shadow-pair's
degenerate case" framing in REQUIREMENTS.md FAN-01).

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | The "one verify seam" ROADMAP.md targets is the Task level (not Plan/Phase/Milestone/Project) | Summary, Architecture Patterns | If the planner instead targets Plan or a level_verify.go-generic level, the extension point shifts from `task_controller.go` to `plan_controller.go`/`level_verify.go` — the reduce/seat-config logic still applies but the file/function names differ. Flagged here because ROADMAP.md says "A verify seam" singular but does not name which one; Task is the most battle-tested (Phase 51/52/53 precedent, most live-proof coverage) and the phase's own additional_context frames `task_verifier.tmpl`/`ReadVerifierOut` as the primary code touchpoints, which is Task-level code. |
| A2 | "Diversity-configured" seats live in chart config (`subagent.verify.levels.task.panel.seats[]`), not CRD spec fields | Architecture Patterns, Don't Hand-Roll | If the planner (or a future CONTEXT.md) decides seat diversity must be per-Project-authorable (CRD field, like `VerificationSpec`), the config precedence chain needs an extra CRD-tier layer above chart — mechanically similar to `ResolveVerificationSpec`'s existing Task > Plan > Project > chart chain, but adds surface area. Chart-only is recommended because K/seats/reduce-strategy read as OPERATOR posture (like `fanout.levels.task.maxShape`), not per-Task authored intent. |
| A3 | Two seats minimum is not required by CEL the way `TidepoolSpec.N` requires `Minimum=2` — a K=1 panel (degenerate, no panel) should remain valid | Architecture Patterns | If K=1 is disallowed by validation, every existing single-verifier Task-level dispatch (which doesn't opt into a panel) breaks; K should default to today's implicit "1" with panel config purely additive. |
| A4 | Reduce strategy names are exactly `quorum` and `dominance` (matching ROADMAP.md SC1's literal wording), NOT reusing Phase 56's `ReduceSpec.Strategy` enum values (`quorum`/`judge`) | Architecture Patterns, Don't Hand-Roll | Phase 56's "quorum" already means something adjacent but distinct (vote over LoopStatus.LastEvaluation.Decision across sibling Task CRs, picking a winning branch) — reusing the SAME enum string for a structurally different mechanism (vote over K in-hand GateDecisions, no winning branch) could visually alias two unrelated concepts in config/docs. A distinct config surface (not `ReduceSpec`) avoids this collision entirely, per A2. |

## Open Questions

1. **Does FAN-03 reuse the Phase 56 tidepool CR-fan-out primitive at all, or is it a fully separate mechanism?** **RESOLVED (plan-phase 58, see 58-03/58-04): fully separate Job-level mechanism (Option B) inside dispatchVerifier/handleVerifierCompletion — tidepool CR fan-out is NOT reused.**
   - What we know: `ExpandTidepool`/`TidepoolSpec` clone-and-diverge-product semantics (D-02/D-07/D-A4) do not map onto "K opinions, one product." The `DispatchOverride`/`SiblingOverrides` doc comments explicitly flag FAN-03 diversity as future work but do not commit to WHICH mechanism inherits it.
   - What's unclear: Whether the planner should spend schema budget teaching `TidepoolSpec`/`ExpandTidepool` a second "verify-panel" materialization mode (more consistency with the existing primitive, larger schema/blast-radius) versus building the K-Job fan-out directly inside `dispatchVerifier`/`handleVerifierCompletion` (smaller, more surgical, no CR materialization at all).
   - Recommendation: Build the lighter, Job-level mechanism (Option B in this document) — the codebase evidence (product-diverging vs opinion-converging semantics) argues strongly against forcing tidepool CR reuse, and the existing verifier dispatch/consume pair is already a clean, self-contained extension point. This should be surfaced explicitly at plan-check or discuss-phase as the phase's single biggest design fork, since no CONTEXT.md exists to lock it.

2. **Which verify seam is "the" seam this phase targets?** **RESOLVED (plan-phase 58, see 58-01): Task level only; the level_verify.go generic Plan/Phase/Milestone/Project path is an explicitly-deferred follow-up.**
   - What we know: ROADMAP.md SC1 says "A verify seam" (singular); the Task level is the most mature/tested (Phase 51-53 lineage) and is what the phase's own additional_context cites (`task_verifier.tmpl`, `ReadVerifierOut`).
   - What's unclear: Whether Plan/Phase/Milestone/Project (the `level_verify.go` shared generic path) is explicitly out of scope for THIS phase, or just not the first target.
   - Recommendation: Scope Phase 58 to Task-level only (matches grow-per-consumer convention and the singular "a verify seam" wording); note extending to `level_verify.go`'s shared path as a natural but explicitly deferred follow-up (mirrors how Phase 52's D-07 already unified Phase/Milestone/Project into ONE shared file — a future phase could extend THAT shared file the same way this phase extends Task's bespoke path).

3. **Does the concurrency-cap fix (Pitfall 1) belong in THIS phase or is it pre-existing tech debt this phase merely exposes?** **RESOLVED (plan-phase 58, see 58-03): in-scope — whole-panel atomic admission over max(defaultVerifierConcurrencyCap, K); a K-panel cannot dispatch K pods otherwise.**
   - What we know: `defaultVerifierConcurrencyCap = 2` predates any K-parallel-verifier concept and is hardcoded (not chart-configurable).
   - What's unclear: Whether raising/parametrizing it is in-scope work for Phase 58 or a blocking dependency that should be called out as a prerequisite gap-closure task within the phase's own plan.
   - Recommendation: In-scope — a K-judge panel that cannot actually dispatch K pods simultaneously (because seat 3+ perpetually defers) does not satisfy SC1 ("dispatches K sibling verifier Jobs"), so the cap fix is load-bearing for this phase's own success criteria, not a follow-up.

## Environment Availability

Not applicable — this phase has no new external tool/service/runtime
dependencies. It runs entirely within the existing kind + Helm + Anthropic
API dependency set already proven by Phase 51-57's live proofs (kind,
`tide-langgraph-verifier` image, credproxy, ANTHROPIC_API_KEY via K8s
Secret) — no new dependency to probe.

## Validation Architecture

### Test Framework
| Property | Value |
|----------|-------|
| Framework | Go: `go test` (envtest, Ginkgo v2.28+Gomega for kind integration); Python: `pytest` (`cmd/tide-langgraph-verifier/verifier/tests/`, though this phase needs ZERO Python changes per Architecture Patterns) |
| Config file | `Makefile` targets `make test` (envtest), `make test-int` (kind, `test/integration/kind/`) |
| Quick run command | `go test ./internal/controller/... -run TestVerifyPanel -v` (new tests, name TBD by planner) |
| Full suite command | `make test-int` (MUST read `MAKE_EXIT` + grep `^--- FAIL\|^FAIL\s`, per CLAUDE.md's standing convention — Ginkgo "SUCCESS!" alone is insufficient) |

### Phase Requirements → Test Map
| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| FAN-03 (SC1a) | K seats dispatch with distinct prompts/model overrides (not K clones) | unit (envtest) | `go test ./internal/controller/... -run TestDispatchVerifyPanel_DistinctSeats` | ❌ Wave 0 |
| FAN-03 (SC1b) | quorum reduce converges K decisions per `minSuccess` | unit | `go test ./internal/controller/... -run TestReduceGateDecisions_Quorum` | ❌ Wave 0 |
| FAN-03 (SC1b) | dominance reduce: any BLOCKED wins outright | unit | `go test ./internal/controller/... -run TestReduceGateDecisions_Dominance` | ❌ Wave 0 |
| FAN-03 (SC1) | seat-aware pod selection reads all K termination envelopes, not "highest attempt" | unit (envtest, fake pods) | `go test ./internal/dispatch/podjob/... -run TestReadVerifierPanelOut` | ❌ Wave 0 |
| FAN-03 (SC2) | reduced output still classifies via UNCHANGED `ClassifyVerdict`/`handleVerifierCompletion` switch | unit | `go test ./pkg/dispatch/... -run TestClassifyVerdict` (existing — assert byte-for-byte reuse, no new logic needed) | ✅ (existing, extend coverage only) |
| FAN-03 (concurrency) | K-seat dispatch does not starve on `defaultVerifierConcurrencyCap` | integration (kind) | `test/integration/kind/verify_panel_ceiling_test.go` | ❌ Wave 0 |
| FAN-03 (cost) | K-seat reservation is incremental (D-13 pattern), no double-charge on re-reconcile | unit (envtest) | `go test ./internal/controller/... -run TestVerifyPanelReservation_Incremental` | ❌ Wave 0 |
| FAN-03 (findings union) | merged GateDecision retains ALL K judges' findings, not just the dominant one | unit | `go test ./internal/controller/... -run TestReduceGateDecisions_FindingsUnion` | ❌ Wave 0 |

### Sampling Rate
- **Per task commit:** `go test ./internal/controller/... ./pkg/dispatch/... ./internal/dispatch/podjob/...`
- **Per wave merge:** `make test-int` (full kind suite, MAKE_EXIT + FAIL-grep discipline)
- **Phase gate:** Full suite green before `/gsd:verify-work`, PLUS the ci.yaml-only gates (`make lint`, kind image-pin tests) wired into phase verification per the standing v1.0.8/v1.0.9 lesson — do not defer to release pre-flight.

### Wave 0 Gaps
- [ ] `internal/controller/verify_panel_test.go` — covers reduce strategy unit tests (quorum/dominance/findings-union)
- [ ] `internal/controller/task_controller_verify_panel_test.go` (or extend existing `task_controller_test.go`) — covers K-seat dispatch admission + seat labeling
- [ ] `internal/dispatch/podjob/backend_test.go` extension — covers seat-aware read (`TestReadVerifierPanelOut_*`), mirroring the existing `TestPodStatusEnvelopeReader_ReadVerifierOut_*` table
- [ ] `test/integration/kind/verify_panel_ceiling_test.go` — zero-spend mechanics prong (K stub-image judges converge, no OOM, concurrency-cap-aware dispatch proven), mirrors `tidepool_ceiling_test.go`'s existing shape
- [ ] Billable prong fixture under `test/integration/kind/testdata/verify-panel-fixture/` — small real K=2 or K=3 panel against a real (cheap) fixture, per the "every new loop-closing path gets ONE live billable proof" convention (Phase 56 D-14.2 precedent)
- [ ] `charts/tide/values.yaml` schema/CEL validation test (if the planner adds CRD-level override, per A2) — else chart-only config needs `cmd/manager/env.go` wiring test

*(No pre-existing test infrastructure covers K-parallel verifier dispatch — every gap above is new.)*

## Security Domain

### Applicable ASVS Categories

| ASVS Category | Applies | Standard Control |
|---------------|---------|-----------------|
| V2 Authentication | no | Verifier pods already use the existing credproxy-signed-token model (`credproxy.Sign`); K seats reuse the SAME token-minting pattern per seat, no new auth surface |
| V3 Session Management | no | Not session-based; per-dispatch signed tokens, unchanged |
| V4 Access Control | yes | Each seat's verifier pod stays `ReadOnly: true` (existing `dispatchVerifier` sets this) — K seats must NOT relax this; a panel seat is exactly as read-only as today's single verifier |
| V5 Input Validation | yes | `ClassifyVerdict`'s fail-closed parsing (empty/malformed/unrecognized -> BLOCKED) MUST apply to each of the K raw judge outputs individually before they enter the reduce — a malformed judge output must not silently drop out of the vote count or, worse, be treated as an implicit APPROVED |
| V6 Cryptography | no | No new crypto surface — signed tokens reuse the existing HMAC (`credproxy.Sign`) per seat |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|---------------------|
| A malformed/crashed judge silently excluded from the vote, shifting quorum math in the executor's favor | Tampering (of the verdict-aggregation logic, not the wire) | `reduceGateDecisions` must treat "fewer than K decisions present" as its own fail-closed condition (mirrors `computeTidepoolReadiness`'s "not all terminal yet" park, never a silent renormalization of `minSuccess` against fewer-than-K) |
| A dissenting judge's high-severity finding lost on merge | Repudiation (of the adversarial signal) | Findings union (Pitfall 3) — never truncate to the winning verdict's own finding set |
| Resource exhaustion via unbounded K | Denial of Service | Chart-config K should route through the SAME FAN-02-style ceiling discipline (a `maxShape`-equivalent cap on panel K, benign-park on breach — D-10's "no clamping, refuse/park" posture), not an unbounded operator-set integer |
| Verifier pod escalating beyond read-only (e.g. a compromised judge prompt attempting to write) | Elevation of Privilege | Structural, not prompt-based — `ReadOnly: true` + credential omission on the verifier pod spec (existing `dispatchVerifier` behavior) must be verified to still apply per-seat, not just on seat 0 |

## Sources

### Primary (HIGH confidence — direct codebase reads, this session)
- `api/v1alpha3/task_types.go:166-412` — `TidepoolSpec`/`ReduceSpec`/`DispatchOverride` definitions and doc comments (including the explicit FAN-03 scope-fence comments)
- `internal/controller/tidepool.go` (full file, 683 lines) — Phase 56 fan-out/reduce readiness, quorum vote, winner-carry state machine
- `internal/controller/tidepool_rails.go:1-397` — FAN-02 rails (shape gate, wave-cap gate, D-13 incremental reservation)
- `internal/controller/task_controller.go:2495-3400` (`dispatchVerifier`, `buildVerifierEnvelopeIn`, `handleVerifierCompletion`, `hasDeterministicFailure`, `dispatchTidepoolJudge`, `handleTidepoolJudgeCompletion`, `buildReduceEnvelopeIn`) — the single-verifier dispatch/consume path and the existing LLM-judge reduce precedent
- `internal/controller/level_verify.go:1-100` — the shared Phase/Milestone/Project generic verify dispatch (D-07)
- `internal/controller/dispatch_helpers.go:200-830, 1090-1140` — `VerifyDefaults`, `FanoutDefaults`, `resolveVerifierVendor`/`Model`, `ResolveLoopPolicy`, `verifierInFlightCount`
- `internal/dispatch/podjob/backend.go:86-284` — `FilesystemEnvelopeReader`, `PodStatusEnvelopeReader.ReadOut`/`ReadVerifierOut` (the pod-selection logic that breaks under K same-attempt siblings)
- `internal/dispatch/podjob/names.go:37-74` — `JobName`/`VerifierJobName` deterministic naming
- `internal/reporter/materialize.go:451-510` — `ExpandTidepool` (the tidepool CR-clone mechanism, confirming the product-diverging shape mismatch)
- `pkg/dispatch/verdict.go` (full file) — `Verdict`, `GateDecision`, `Finding`, `ClassifyVerdict`
- `pkg/dispatch/envelope.go:336-450, 614-650` — `EnvelopeOut`, `VerifyContext`
- `internal/subagent/common/templates/task_verifier.tmpl` (full file) — the controller-rendered verifier prompt, coverage-not-conservatism directive
- `cmd/tide-langgraph-verifier/verifier/agent.py:1-190` — `ROLE_REGISTRY`, `ToolStrategy(GateDecision)` for role="verifier"/"reduce", `RECURSION_LIMIT`
- `charts/tide/values.yaml:302-482` — existing `subagent.levels`, `subagent.verify.levels`, `fanout.defaults`/`fanout.levels` chart surfaces
- `internal/owner/label.go:29-69` — `LabelTidepoolGroup`/`Role`/`Index`/`Winner`, `LabelAttempt`, `LabelProject`
- `.planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/56-CONTEXT.md` — Phase 56's locked decisions (D-01..D-16), explicit FAN-03 scope boundary
- `.planning/phases/56-.../deferred-items.md` — Phase 56 close-out lint fixes
- `.planning/REQUIREMENTS.md`, `.planning/ROADMAP.md` (Phase 58 section), `.planning/STATE.md` — requirement text, success criteria, milestone binding constraints, sequencing rationale

### Secondary (MEDIUM confidence)
- None used — no WebSearch/external sources were needed; this phase is entirely internal-codebase extension work with no new library/framework surface.

### Tertiary (LOW confidence)
- None.

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — no new external dependencies; every cited function/type was read directly this session
- Architecture: MEDIUM-HIGH — the K-Job-fan-out-inside-existing-verifier-functions recommendation is a reasoned synthesis grounded in directly-read code (not itself pre-existing in the codebase), so it is a design proposal, not a verified fact; the tidepool-primitive-mismatch finding IS directly verified (ExpandTidepool's clone semantics are read, not inferred)
- Pitfalls: HIGH — `defaultVerifierConcurrencyCap=2` and `ReadVerifierOut`'s highest-attempt selection are both directly read, load-bearing, and unambiguous collision points for ANY K-parallel-verifier design, not specific to this recommendation

**Research date:** 2026-08-01
**Valid until:** 30 days (stable internal codebase; no fast-moving external dependency)
