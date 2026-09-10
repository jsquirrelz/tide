# Phase 55: System Loop — Eval-Gated Promotion Machinery - Research

**Researched:** 2026-07-22
**Domain:** Kubernetes CRD/controller design for an experiment-and-promotion subsystem, riding TIDE's existing gate/budget/loop-contract machinery
**Confidence:** MEDIUM-HIGH (codebase mechanics VERIFIED by direct read; the eval-dispatch shape and "trailing baseline" semantics are ASSUMED — no prior art in this repo)

## Summary

Phase 55 has **no existing runtime precedent to extend** — `internal/eval` today is an offline, zero-network-by-default template-token/byte-ratchet regression harness invoked by `go test ./internal/eval/...` and `make eval`; it has never been wired into the K8s manager (`internal/controller` never imports it, confirmed by grep), and its own `doc.go` explicitly forbids importing `internal/controller`, `internal/budget`, `internal/metrics`, or `api/v1alpha3` (an import-cycle firewall, not a lint-enforced rule — no CI gate polices it beyond code review). Building SYS-01/03/04 therefore means building a **new runtime subsystem** — most naturally a new CRD kind (or pair of kinds) plus a small controller — that sits *beside* `internal/eval` (reusing its deterministic-check discipline) rather than growing inside it.

The good news: every load-bearing primitive this phase needs already exists and is directly reusable, not reinventable:
- **The approval gate is annotation-based and level-string-generic.** `gates.CheckApprove(obj, level)` / `ConsumeApprove` take any `level` string — `"system"` requires zero changes to the `internal/gates` package. The only extension point is `cmd/tide/approve.go`'s `approveLevel()`, which currently hardcodes discovery to Project→Milestone→Phase→Plan→Task; a `findAwaitingSystem` branch must be added there for `tide approve` to discover a parked experiment.
- **The verdict schema already exists and is exactly right.** `pkg/dispatch.GateDecision`/`Verdict` (APPROVED/REPAIRABLE/BLOCKED, fail-closed `ClassifyVerdict`) and `api/v1alpha3.EvaluationSummary` are the Phase-49 contract every evaluator in TIDE already speaks; a candidate-vs-baseline judgment should produce the same shape, not a new one.
- **Candidate identity/version fields already exist on the wire.** `pkg/dispatch.RunEvidence` carries `Model`, `PromptVersion`, `RuntimeVersion` today (Phase 50) — SYS-01's "recorded candidate identity/version" is largely "persist fields TIDE already produces," not new plumbing.
- **The budget-halt pattern is a proven, three-times-repeated idiom.** `ConditionBillingHalt` → `ConditionFailureHalt` → `ConditionVerifyHalt` is a "stamp a distinct Condition, gate a specific dispatch chokepoint on it, clear via `tide resume`" pattern (`internal/controller/dispatch_helpers.go:checkDispatchHolds`). SYS-04's eval-budget halt should be a fourth instance of this pattern — critically, gating **only** the System-loop dispatch chokepoint, never folded into `checkDispatchHolds` (which is production-dispatch-only and must stay untouched, per SC4 "never touching production dispatch").
- **`ReservationStore` is already a generic, reusable type** (`internal/budget/reservation.go`) — a second, independently-capped instance (not the Project's shared store) is the natural implementation of "a capped eval budget distinct from production `BudgetCents`."
- **The anti-gaming rule is already written down and adopted**, verbatim, in the committed `docs/templates/minimal-loop-project/evals/README.md` Integrity rules: *"Do not change a system candidate and its evaluator in the same experiment"* and *"Version evaluator changes and preserve the baseline needed to compare them."* SYS-03 is implementing this rule structurally, not inventing it.
- **The FileTouchMismatch precedent proves manifest-intersection is a known, working pattern in this codebase** (`internal/controller/plan_controller.go` + a webhook package computing `ComputeFileTouchMismatches`) — SYS-03's "enforced by manifest intersection not prompt" should follow that shape: diff the candidate's changed-file manifest (`RunEvidence.ChangedFiles`, already git `--name-status`) against a declared evaluator/baseline/fixture path set, and hard-block on non-empty intersection.

**Primary recommendation:** Build a new `SystemCandidate` + `SystemExperiment` CRD pair (the exact shape already named in `notes/five-loop-model.md`'s adopted System-loop design), reusing `gates.CheckApprove`/`ConsumeApprove` with `level="system"`, a second `budget.ReservationStore` instance gated by a new `ConditionEvalBudgetHalt` checked only at the System-loop dispatch site, and a manifest-intersection check modeled on `ComputeFileTouchMismatches`. Do not touch `internal/eval`'s import boundary — build the controller-facing pieces in a new package (`internal/systemloop` or similar) that is free to import `api/v1alpha3`/`internal/budget`/`internal/gates`.

## Governing Decisions (Oversight Reframe — locked, no CONTEXT.md exists for this phase)

Phase 55 has **not** been through `/gsd:discuss-phase` (`has_context: false`) — there is no `55-CONTEXT.md`. However, this phase's shape was substantially decided during the 2026-07-22 Oversight reframe session, recorded in two committed notes that function as locked upstream decisions. Treat these as binding constraints on the plan, not open design space:

1. **Evidence is necessary, human approval is sufficient — never autonomous promotion.** [CITED: notes/oversight-reframe-2026-07-22.md] The original Phase-56-as-was-numbered SYS-01 wording ("promoted or rejected... a pass/fail promotion decision") was explicitly REJECTED as the "evidence-gated → evidence-DECIDED" drift pattern. The fix, already applied to REQUIREMENTS.md SYS-01: the promotion decision **parks at the existing approval-gate machinery** with the eval evidence as review context. A plan that has the eval harness itself flip a candidate live, with no human annotation write, is out of spec.
2. **`LoopPolicy.Autonomy` is a dead field — do not consume it, do not reintroduce an equivalent.** [CITED: notes/oversight-reframe-2026-07-22.md] Zero consumers, scheduled for removal in Phase 62 (OVR-04). SYS-01 must not add a second "autonomy level" concept; autonomy stays derived from gate + escalation config only.
3. **`LoopPolicy.EvaluatorRef` is carried-but-never-resolved.** [CITED: notes/oversight-command-surface-design.md] Flagged for removal alongside `Autonomy` in Phase 62. If Phase 55 needs an evaluator-selector concept for `SystemExperiment`, it must be a **new, narrowly-scoped field on the new CRD**, not a resurrection of `LoopPolicy.EvaluatorRef` — that field's own removal is already scheduled.
4. **No stored decision log / no adaptive gate policy.** [CITED: notes/oversight-reframe-2026-07-22.md] The rejected Phase 55 (classifier feature schema + labeled corpus) is out of scope permanently — do not let SYS-01's "recorded artifacts" language drift into building a training corpus or a decision-history diary. The "minimal-record fallback" (~11-key JSONL decision diary) is explicitly "recorded, not adopted" and "lands ONLY with a real consumer" (D-06 grow-per-consumer rule) — Phase 55 is not that consumer.
5. **This is the mechanism every subsequent rung rides — build it generically, not MIG-specific.** [CITED: ROADMAP.md Phase 55 goal] SYS-02 (Phase 57) explicitly asserts "one promotion mechanism, not a parallel bespoke system." A `SystemCandidate`/`SystemExperiment` design that hardcodes "runtime" as the only candidate kind will fail SYS-02's later reuse — the candidate type must stay generic over {template, prompt, runtime, config} per the phase goal's own enumeration.
6. **`sounding-dynamic-orchestration-design.md`'s fan-out apparatus is a precedent, not a dependency.** [CITED: STATE.md v1.0.10 binding constraints] Phase 55 has no dependency on Phase 56 (fan-out primitive) — the candidate-vs-baseline dispatch mechanism this phase builds must work standalone, sequenced BEFORE the fan-out primitive exists. Phase 57's shadow-pair later rides Phase 56's fan-out as its N=2 case; Phase 55's own dispatch of "candidate vs baseline" should not assume N-way fan-out is available.

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| SYS-01 | Generic eval-gated promotion machinery — candidate dispatched through eval harness vs trailing baseline, produces evidence packet parked at existing approval-gate machinery, human decides, tested rollback, candidate identity/version + outcome recorded | Gate reuse via `gates.CheckApprove(obj,"system")` (Architecture Patterns §1); `RunEvidence`'s existing `Model`/`PromptVersion`/`RuntimeVersion` fields as the identity substrate (Code Examples); rollback-mechanics asymmetry by candidate kind (Common Pitfalls §3); recommended `SystemCandidate`+`SystemExperiment` CRD pair (Architecture Patterns §1) |
| SYS-03 | Anti-gaming — a candidate that also touches its own evaluator/baseline/fixtures in the same experiment is hard-blocked or elevated-approval, never silently promoted, enforced by manifest intersection not prompt | `ComputeFileTouchMismatches`/`FileTouchMismatch` precedent (Architecture Patterns §3); the already-adopted integrity rule text in `docs/templates/minimal-loop-project/evals/README.md` (Sources, Don't Hand-Roll) |
| SYS-04 | Eval/shadow spend reserves+settles against a capped eval budget distinct from production `BudgetCents`; exhausting it halts experiments without touching production dispatch | `budget.ReservationStore` as an already-generic, instantiable-twice type (Code Examples); the `ConditionBillingHalt`→`FailureHalt`→`VerifyHalt` halt-class idiom and `checkDispatchHolds`'s production-only scope (Architecture Patterns §2, Common Pitfalls §1) |
</phase_requirements>

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Candidate identity/version tracking | API / Backend (new CRD `SystemCandidate`) | — | Needs a stable, queryable, resumable identity independent of any one experiment run — the CRD `.status`-only doctrine applies (no external DB) |
| Candidate-vs-baseline dispatch + comparison | API / Backend (new controller) | Execution (subagent Job, reused dispatch seam) | Reuses `pkg/dispatch.Subagent`/Job-per-dispatch exactly as every other TIDE dispatch does — no new dispatch primitive needed |
| Evidence packet / verdict production | API / Backend | — | Reuses `pkg/dispatch.GateDecision`/`EvaluationSummary` — the Phase-49 contract, not a new schema |
| Promotion approval park | API / Backend (Status.Phase=AwaitingApproval) | CLI (`tide approve` extension) | Must reuse the existing `gates` package + `cmd/tide/approve.go` discovery chain, per the governing decision "one promotion mechanism" |
| Rollback | API / Backend (config precedence-chain write for config/vendor/model candidates) OR Git/CI (revert+redeploy for compiled-in template candidates) | — | Two distinct mechanics depending on candidate kind — see Common Pitfalls §3 |
| Anti-gaming manifest check | API / Backend (new controller, admission-adjacent) | — | Structural (diff intersection), mirrors `ComputeFileTouchMismatches` — must NOT be an LLM-prompted check |
| Eval budget accounting | API / Backend (`internal/budget`-adjacent, new `ReservationStore` instance) | — | Must be a distinct pool from `Project.Status.Budget`, never commingled (SC4) |
| Loop-native observability of promotions | Observability (OTel spans on existing `loop.*`/`evaluation.*` conventions) | — | Deferred consumption is Phase 62 (OBS-06), but SYS-01's evidence packet should already carry the fields Phase 62 will read — don't design a shape that needs a later rename |

## Project Constraints (from CLAUDE.md)

Extracted directives this phase must honor:

- **Persistence: CRD `.status` only for v1 — no external DB, no SQLite.** The new `SystemCandidate`/`SystemExperiment` status must be a tally/summary object, never an accumulating history — mirrors `LoopStatus`'s LOOP-03 discipline ("carries ONLY the current-iteration summary... etcd stays a state store, not an event DB"). `make verify-no-aggregates` enforces "no aggregate schedule fields" on `api/v1alpha*/*_types.go` — a candidate's full experiment history must NOT live in `.status`.
- **Resumability: every level boundary is a saved artifact; re-derive, never cache a schedule.** A `SystemExperiment`'s AwaitingApproval park must be re-derivable from `.status.phase` + annotations on manager restart, exactly like every other level (no in-memory-only park state).
- **Provider/vendor abstraction: never hard-code one LLM provider.** Any candidate-vs-baseline dispatch must go through `ResolveProvider`, not a hardcoded Anthropic call — `internal/eval`'s current `cmd/tide-eval` calling the Anthropic `count_tokens` API directly is an acceptable exception ONLY because it's an offline dev tool outside the dispatch spine; a runtime System-loop dispatch is not exempt.
- **Don't vendor GSD Markdown; prompt templates are compiled-in Go templates (`embed.FS`).** Confirmed via `internal/subagent/common/prompt_templates.go:LoadPromptTemplate` — there is NO runtime template-version-switching mechanism today. A prompt/template candidate cannot be "promoted" as a live in-cluster flip the way a vendor/model candidate can (see Common Pitfalls §3).
- **Don't accept a wave list as CRD input; waves are derived, not declared.** Not directly applicable to this phase's CRDs (no execution-DAG surface), but the same "never persist a derived value" discipline should apply to any experiment-comparison summary.
- **Don't hard-code human-gate policy into the controller; the controller reads gate config.** The System-loop's approval park must read a `GatePolicy`-shaped config value (or reuse `Gates.Task`/a new `Gates.System` field), not hardcode "always require approval" as an unconfigurable literal — though per the governing decisions, "auto-promote" must never be a legal configuration (evidence-gated, never evidence-decided) — the configurability is about escalation policy shape, not about whether a human is required at all.
- **Vocabulary: water/tide metaphor preferred where natural, but internal loop/CRD names (`Task`, `Plan`, `LoopPolicy`) are NOT forced into the metaphor today** — `SystemCandidate`/`SystemExperiment` following that existing non-metaphor precedent is consistent, not a violation.

## Standard Stack

### Core

No new third-party dependencies are anticipated for this phase. It is pure Go + existing pinned stack:

| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| sigs.k8s.io/controller-runtime | v0.24.x (pinned, project-wide) | New `SystemExperiment`/`SystemCandidate` controller(s) | Existing pattern for every CRD in this repo |
| kubebuilder | v4.14.0 (pinned) | CRD scaffolding/markers | Existing pattern |
| Ginkgo v2.28 + Gomega | pinned | envtest suite for the new controller(s) | Existing pattern (Layer A) |
| k8s.io/apimachinery | version-locked to controller-runtime | `metav1.Condition`, `meta.SetStatusCondition` | Existing pattern for every Condition write in this repo |

**Version verification:** `go.mod` pins `go 1.26.0`; no new module entries are required for this phase's expected scope (CRD types + controller + CLI verb extension). [VERIFIED: go.mod read directly]

### Supporting

| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| github.com/sebdah/goldie/v2 | pinned (used by `internal/eval`) | If SYS-01's evidence-packet shape needs a golden-file regression test | Only if the plan adds a new wire-format struct that benefits from golden coverage, mirroring `render_test.go` |

### Alternatives Considered

| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| A new CRD pair (`SystemCandidate`+`SystemExperiment`) | A single merged CRD | Simpler for v1's single consumer (Phase 57), but loses the ability to re-run/re-judge the same candidate identity across multiple experiments (e.g. re-eval after an eval-budget halt clears) without re-declaring the candidate. The two-CRD shape is already the adopted design in `notes/five-loop-model.md` — treat the single-CRD alternative as Claude's-Discretion only if the planner finds strong simplicity pressure. |
| Extending `cmd/tide/approve.go`'s hardcoded chain with a `findAwaitingSystem` branch | A fully generic "any CRD with `Status.Phase`" gate discovery mechanism | The generic version is more elegant but is a larger refactor of code every other level depends on (T-04-G-class threat surface); a fifth hardcoded branch matches the existing five-branch pattern exactly and is the lower-risk change for a machinery-only phase. |
| A second `budget.ReservationStore` instance for eval spend | Extending `ReservationStore` itself with a "pool" concept | `ReservationStore` has no pool/label concept today (single flat `sync.Map`); a second independent instance requires zero changes to the existing, well-tested type and trivially satisfies "distinct from production `BudgetCents`" (SC4). |

**Installation:** No new packages to install.

## Package Legitimacy Audit

**Not applicable this phase.** No new external dependencies were identified during research — the phase is implementable entirely with the existing pinned stack (controller-runtime, kubebuilder-generated types, Ginkgo/Gomega, stdlib). If the plan later discovers a need for an external package (e.g., a diffing library for the manifest-intersection check), route it back through this gate before adoption — stdlib `path/filepath` + set-intersection over `[]string` is very likely sufficient, mirroring `ComputeFileTouchMismatches`'s existing approach (verify at plan time; not read in full during this research pass).

## Architecture Patterns

### System Architecture Diagram

```
                    ┌─────────────────────────────────────────────┐
                    │  Candidate source (git commit / config diff) │
                    │  e.g. new prompt template, new vendor value, │
                    │  new runtime image tag, new LoopPolicy value  │
                    └───────────────────┬───────────────────────────┘
                                        │  operator/planner authors
                                        ▼
                    ┌─────────────────────────────────────────────┐
                    │  SystemCandidate (CRD)                        │
                    │  identity + version + kind (template|prompt|  │
                    │  runtime|config) + declared touched-paths      │
                    └───────────────────┬───────────────────────────┘
                                        │  referenced by
                                        ▼
                    ┌─────────────────────────────────────────────┐
                    │  SystemExperiment (CRD)                       │
                    │  .spec: CandidateRef, BaselineRef, EvalBudget  │
                    │  .status: Phase, EvaluationSummary, ExitReason │
                    └──────┬──────────────────────┬──────────────────┘
                           │                       │
              ┌────────────▼───────────┐ ┌─────────▼─────────────┐
              │ SYS-03 manifest check   │ │ Eval-budget reservation │
              │ (structural, pre-dispatch)│ │ (2nd ReservationStore) │
              │ candidate.ChangedFiles ∩  │ │ halts on exhaustion —  │
              │ {evaluator,baseline,      │ │ never touches prod     │
              │  fixtures} paths          │ │ BudgetCents/dispatch   │
              └────────────┬───────────┘ └─────────┬─────────────┘
                           │  clear                 │  headroom OK
                           ▼                       ▼
                    ┌─────────────────────────────────────────────┐
                    │  Dispatch: baseline run (or trailing recorded │
                    │  baseline) + candidate run — pkg/dispatch.     │
                    │  Subagent, one Job per dispatch (existing seam)│
                    └───────────────────┬───────────────────────────┘
                                        │  EnvelopeOut / GateDecision
                                        ▼
                    ┌─────────────────────────────────────────────┐
                    │  Evidence packet: EvaluationSummary + Run     │
                    │  Evidence (Model/PromptVersion/RuntimeVersion) │
                    │  written to SystemExperiment.Status            │
                    └───────────────────┬───────────────────────────┘
                                        │  Status.Phase=AwaitingApproval
                                        ▼
                    ┌─────────────────────────────────────────────┐
                    │  Existing approval-gate machinery              │
                    │  gates.CheckApprove(obj, "system")             │
                    │  tide approve <project> (findAwaitingSystem)   │
                    └──────┬──────────────────────┬──────────────────┘
                           │  approved              │  rejected
                           ▼                       ▼
              ┌────────────────────────┐ ┌─────────────────────────┐
              │ Promotion: write config │ │ SystemExperiment.Status  │
              │ at the SAME precedence  │ │ = Rejected; candidate    │
              │ tier the candidate kind │ │ config never applied     │
              │ resolves through         │ │                          │
              └────────────┬───────────┘ └──────────────────────────┘
                           │  tested via same mechanism, reversed
                           ▼
              ┌─────────────────────────┐
              │ Rollback: revert the      │
              │ same config write (or     │
              │ git-revert+redeploy for   │
              │ compiled-in candidates)   │
              └─────────────────────────┘
```

### Recommended Project Structure

```
api/v1alpha3/
├── system_candidate_types.go   # SystemCandidateSpec/Status — new
├── system_experiment_types.go  # SystemExperimentSpec/Status — new
internal/
├── systemloop/                 # NEW package — the System-loop controller(s)
│   ├── doc.go                  # import-boundary note, mirrors internal/eval/doc.go's own discipline
│   ├── candidate_controller.go
│   ├── experiment_controller.go
│   ├── manifest_intersection.go   # SYS-03 — mirrors ComputeFileTouchMismatches shape
│   └── eval_budget.go             # SYS-04 — second budget.ReservationStore instance + halt condition
internal/eval/                  # UNCHANGED — offline template/token harness stays as-is;
                                 # systemloop reuses its verdict/evidence TYPES (pkg/dispatch),
                                 # never its package (respects the existing import firewall)
cmd/tide/
├── approve.go                  # extend approveLevel() with findAwaitingSystem branch
```

### Pattern 1: Reuse the annotation-based gate verbatim (level-string-generic)

**What:** `gates.CheckApprove`/`ConsumeApprove` take a free-form `level` string — no schema or package change needed to add a `"system"` level.
**When to use:** Every point where `SystemExperiment` needs to park for human approval.
**Example:**
```go
// Source: internal/gates/annotation.go (existing, VERIFIED — read directly)
func CheckApprove(obj client.Object, level string) bool {
	if obj == nil {
		return false
	}
	v, ok := obj.GetAnnotations()[AnnotationApprovePrefix+level]
	return ok && v == "true"
}
// A SystemExperiment reconciler calls gates.CheckApprove(experiment, "system")
// exactly like MilestoneReconciler calls it with "milestone" — zero package changes.
```

The one NEW code required is a `findAwaitingSystem` branch in `cmd/tide/approve.go`'s `approveLevel()`, which today hardcodes discovery order Project→Milestone→Phase→Plan→Task (`internal/controller`-style `List` + `owner.LabelProject` filter + `Status.Phase == LevelPhaseAwaitingApproval` check). Follow the exact shape of `findAwaitingTask` (the simplest existing example, ~15 lines) for `findAwaitingSystem`.

### Pattern 2: A fourth halt-class Condition, scoped to ONE dispatch chokepoint

**What:** `ConditionBillingHalt` → `ConditionFailureHalt` → `ConditionVerifyHalt` is a proven, three-times-repeated idiom: stamp a distinct `Condition` string constant, gate exactly the dispatch chokepoints that must respect it, clear via `tide resume`.
**When to use:** SYS-04's eval-budget exhaustion.
**Example:**
```go
// Source: api/v1alpha3/shared_types.go (existing pattern, VERIFIED — read directly)
const (
	ConditionBillingHalt = "BillingHalt"
	ConditionFailureHalt = "FailureHalt"
	ConditionVerifyHalt  = "VerifyHalt"
	// NEW, this phase:
	// ConditionEvalBudgetHalt = "EvalBudgetHalt"
)
```
**Critical divergence from the existing three:** `checkDispatchHolds` (the shared gate-chain helper in `internal/controller/dispatch_helpers.go`) is the SOLE chokepoint for Billing/Failure/Verify/Budget holds, and it is called from every planner-tier reconciler plus `TaskReconciler`. **`ConditionEvalBudgetHalt` must NOT be added to `checkDispatchHolds`** — SC4 requires it to halt System-loop experiment dispatch ONLY, "without touching production dispatch." It needs its own, separate check called exclusively from the new `SystemExperiment` controller's dispatch path.

### Pattern 3: Manifest intersection, not prompt-based judgment (SYS-03)

**What:** `ComputeFileTouchMismatches` (webhook package, consumed by `plan_controller.go`) already proves the "diff two path sets, park/block on overlap" shape works in this codebase for a structurally analogous problem (Plan admission's file-touch declarations vs. actual Task-declared paths).
**When to use:** SYS-03's "a candidate that also touches its own evaluator/baseline/fixtures... hard-blocked... enforced by manifest intersection not prompt."
**Example (shape to follow, not verbatim):**
```go
// Precedent: internal/controller/plan_controller.go calls
// webhookv1alpha3.ComputeFileTouchMismatches(taskList.Items) and parks the
// Plan (ValidationState=FileTouchMismatch) on non-empty overlap — BEFORE
// wave derivation, BEFORE any dispatch. SYS-03 should mirror this exactly:
// compute the candidate's changed-file manifest (pkg/dispatch.RunEvidence.ChangedFiles
// is already git --name-status; reuse the type) intersected against a
// declared "protected" path set (evaluator harness code, baseline snapshot,
// fixture/golden files) — non-empty intersection blocks BEFORE any eval
// dispatch, not after.
```
The protected-path set itself should be declared narrowly per candidate kind (e.g., for a prompt-template candidate: `internal/eval/`, `internal/eval/testdata/{goldie,ratchets}/`, `docs/templates/minimal-loop-project/evals/`) rather than invented as a single global list — this is Claude's-Discretion detail for the plan, but the mechanism (set intersection, computed structurally from `git diff --name-only` or the existing `RunEvidence.ChangedFiles`) is the prescribed one.

### Pattern 4: Precedence-chain config write as the promotion/rollback mechanism (for config/vendor/model-class candidates)

**What:** `ResolveProvider`/`resolveVendor`/`ResolveLoopPolicy` all share the same three-tier precedence shape: `Levels.<level>.<field>` → `Project.Spec.Subagent.<field>` → chart/Helm default. Phase 54 (MIG-03, already shipped) proved this chain is live-toggleable at the `Project.Spec.Subagent.Levels.<level>.Vendor` tier.
**When to use:** Promoting/rolling-back any candidate whose "change" is a config value TIDE already resolves through this chain (vendor, model, LoopPolicy fields).
**Example:**
```go
// Source: internal/controller/dispatch_helpers.go:407 (existing, VERIFIED — read directly)
func ResolveProvider(project *tideprojectv1alpha3.Project, level string, helmDefaults ProviderDefaults) pkgdispatch.ProviderSpec {
	// levelCfg := project.Spec.Subagent.Levels.<level>  (highest precedence)
	// -> project.Spec.Subagent.<field>                  (project default)
	// -> helmDefaults.<field>                            (chart default)
	...
}
```
A promoted candidate of this kind = patch the appropriate tier field (most naturally `Levels.<level>`, the highest-precedence, most surgical tier). A "tested one-step rollback" (SC2) = patch it back to the prior recorded value — the SystemExperiment's `.status` should record the PRE-promotion value specifically so rollback is a lookup, not a re-derivation.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| Approval parking / human-decision annotation handshake | A new approve/reject annotation scheme for System-loop | `internal/gates` package (`CheckApprove`/`ConsumeApprove`/`AnnotationApprovePrefix`) with `level="system"` | Level string is already generic; a parallel scheme would violate SYS-02's "one promotion mechanism" one phase early |
| Verdict/finding schema for candidate-vs-baseline judgment | A new JSON verdict shape | `pkg/dispatch.GateDecision` / `Verdict` (APPROVED/REPAIRABLE/BLOCKED) + `api/v1alpha3.EvaluationSummary` | Already the Phase-49 contract every evaluator round-trips through; a second schema fragments the wire format the dashboard/Phoenix/downstream Phase-62 provenance work will need to read uniformly |
| Cost/spend tracking for experiment dispatches | A bespoke counter or a second field bolted onto `Project.Status.Budget` | A second `budget.ReservationStore` instance, capped independently | `ReservationStore` is already generic (`Reserve`/`Settle`/`Release`/`TotalReserved`/`HasHeadroom`), goroutine-safe, and rederivable from Job labels on restart — reimplementing loses the restart-rederivation property for free |
| Anti-gaming "did the candidate touch its own evaluator" check | An LLM-prompted self-check ("please confirm you did not modify your own evaluator") | Structural manifest intersection (git changed-file set ∩ protected-path set) | SYS-03 explicitly mandates "enforced by manifest intersection not prompt" — an LLM self-attestation is exactly the failure mode this requirement exists to prevent |
| Candidate identity/version tracking | A new ad-hoc string field smuggled into an existing CRD's annotations | `RunEvidence.Model`/`PromptVersion`/`RuntimeVersion` (already exist) surfaced on a proper `SystemCandidate.Spec` | These fields are already produced by every dispatch (Phase 50); the work is persisting/referencing them on a first-class object, not inventing new ones |

**Key insight:** Every SYS-01/03/04 primitive has a structural analog already built and load-bearing elsewhere in TIDE (gates, halt-conditions, reservation store, file-touch mismatch, run evidence). The phase's real work is composition and a new CRD pair — not new mechanism classes. Resist inventing a parallel gate/budget/verdict system; every such temptation has a named precedent above.

## Common Pitfalls

### Pitfall 1: Folding `ConditionEvalBudgetHalt` into `checkDispatchHolds`

**What goes wrong:** `checkDispatchHolds` is the shared chokepoint every planner-tier reconciler AND `TaskReconciler` calls. Adding the new eval-budget condition there would halt production dispatch when the (unrelated) eval budget is exhausted — the exact violation SC4 forbids ("exhausting it halts experiments without touching production dispatch").
**Why it happens:** `checkDispatchHolds`'s doc comment literally advertises itself as "the enforcement point" for spend-related holds, making it an attractive-looking (but wrong) place to add a fourth condition.
**How to avoid:** Gate the new condition exclusively at the System-loop's own dispatch call site (inside the new `internal/systemloop` controller), never inside `checkDispatchHolds`.
**Warning signs:** A code review finds `ConditionEvalBudgetHalt` referenced inside `internal/controller/dispatch_helpers.go` — that file should have zero references to it.

### Pitfall 2: Assuming `internal/eval` can just grow a controller

**What goes wrong:** `internal/eval/doc.go` explicitly documents an import-boundary firewall against `internal/controller`, `internal/budget`, `internal/metrics`, and `api/v1alpha3` — exactly the four packages a CRD controller needs. Adding controller code inside `internal/eval` either breaks that documented boundary (creating the import cycle the doc warns about: `controller → subagent → eval`, so `eval → controller` would cycle) or requires deleting the boundary doc without addressing the cycle it was written to prevent.
**Why it happens:** The phase brief says "extends `internal/eval`," which reads as "add code to that package."
**How to avoid:** Build the new CRD/controller code in a new package (e.g. `internal/systemloop`) that imports `api/v1alpha3`/`internal/budget`/`internal/gates` freely, and have it reuse `internal/eval`'s TYPES/TEST-DISCIPLINE conceptually (verdict schema, ratchet-style frozen-baseline idea) without importing the package itself. "Extends `internal/eval`'s reach/purpose" ≠ "extends `internal/eval`'s package."
**Warning signs:** A new `import "github.com/jsquirrelz/tide/internal/eval"` line inside `internal/controller/*.go`, or a new `import "github.com/jsquirrelz/tide/api/v1alpha3"` inside `internal/eval/*.go` — either direction is the violation.

### Pitfall 3: Treating "tested one-step rollback" (SC2) as one mechanism for every candidate kind

**What goes wrong:** The phase goal enumerates candidate kinds as "template/prompt/runtime/config change." Config/vendor/model-kind candidates ARE live-toggleable in one step (patch `Levels.<level>.<field>` back) — Phase 54 already proved this. Prompt-template-kind candidates are NOT: `LoadPromptTemplate` loads from a compiled-in `embed.FS` with exactly one active version per (role,level); there is no runtime template-swap mechanism today (VERIFIED — read `prompt_templates.go` directly). Designing SYS-01 as if "rollback" is uniformly "flip a CRD field" will silently fail to cover the template-candidate case the phase goal explicitly names.
**Why it happens:** The config/vendor precedent (Pattern 4 above) is the freshest, most recently-shipped analog (Phase 54, 2026-07-22) and generalizes seductively.
**How to avoid:** Scope SYS-01's v1 rollback guarantee explicitly to the candidate kinds that have a live precedence-chain tier to write (config/vendor/model) OR define template-candidate rollback as "git revert the promoting commit + redeploy, tested by the existing golden/ratchet regression suite" (a real, testable, one-step-in-CI mechanism — just not a live in-cluster toggle). Do not let the plan implicitly promise live-toggle rollback for a candidate kind the compiled-in-template architecture cannot deliver without inventing new template-versioning machinery (which is explicitly out of this phase's scope per the "extends independently, no new dependency" framing).
**Warning signs:** A plan task titled something like "implement template rollback via config flag" with no corresponding change to `LoadPromptTemplate`'s single-active-version design — that gap will surface at verification time as an untestable success criterion.

### Pitfall 4: "Trailing baseline" ambiguity

**What goes wrong:** Neither REQUIREMENTS.md nor the ROADMAP phase brief defines what "trailing baseline" means precisely — a fixed, git-committed snapshot (mirroring the existing byte-ratchet precedent in `internal/eval/testdata/ratchets/`) vs. a rolling window of the last N real production dispatches at that (role,level). These have very different cost/complexity profiles: the former is cheap and deterministic (no live baseline dispatch needed per experiment); the latter requires querying recent `RunEvidence`/`Usage` records, which today are NOT persisted anywhere queryable (Phase-50's own doc: "iteration history lives in traces/artifacts, never CRD status" — so a rolling baseline would need a trace/artifact query, not a CRD read).
**Why it happens:** "Trailing baseline" is a natural-language phrase carried over from ML/statistics usage without a TIDE-specific operational definition being locked anywhere in the committed notes.
**How to avoid:** Flag this explicitly in the plan's own scoping (see Open Questions below) rather than silently picking one. Given the "no external DB, no SQLite, CRD `.status` only" constraint and the ratchet precedent's proven cheapness, a **git-committed, versioned baseline snapshot per candidate class** (recommended, ASSUMED) is the lower-risk v1 choice — but this is genuinely underdetermined by the upstream artifacts and should be confirmed at plan-check or discuss-phase time if the planner has latitude to do so.
**Warning signs:** A plan task that assumes a "recent N production runs" query exists today — it doesn't; that data currently lives only in OTel traces/Phoenix, not in any Go-queryable store.

### Pitfall 5: Two-CRD vs one-CRD indecision leaking into the plan as scope creep

**What goes wrong:** `notes/five-loop-model.md`'s adopted design names both `SystemCandidate` (identity: prompt-bundle version, model-routing policy, harness config, evaluator versions, benchmark dataset version) and `SystemExperiment` (baseline, challenger, eval suite, budget, promotion policy) as separate concepts. Building both in full generality (all five `SystemCandidate` dimensions, a full `SystemExperiment` benchmark-dataset-versioning apparatus) for a phase whose only near-term consumer (Phase 57's MIG-04 shadow-pair) needs a narrow subset risks violating this project's own repeatedly-invoked D-06 "grow-per-consumer" rule.
**Why it happens:** The five-loop-model note is comprehensive/aspirational by design (a durable multi-milestone reference); Phase 55 is one slice of it.
**How to avoid:** Ship the MINIMAL field set both CRDs need for SYS-01/03/04 + Phase 57's one real consumer, explicitly noting (in code comments, per this project's own established convention — see `LoopPolicy`'s own doc comment) that the type grows per future consumer, not ahead of one.
**Warning signs:** A `SystemCandidate.Spec` with fields no Phase-55-or-57 success criterion reads or writes.

## Code Examples

Verified patterns from the actual codebase (all read directly this session, not from training knowledge):

### Level-generic gate check (zero package changes needed)
```go
// Source: internal/gates/annotation.go — VERIFIED (read directly)
func CheckApprove(obj client.Object, level string) bool {
	if obj == nil {
		return false
	}
	v, ok := obj.GetAnnotations()[AnnotationApprovePrefix+level]
	return ok && v == "true"
}
```

### Fail-closed verdict classification (reuse verbatim, do not reimplement)
```go
// Source: pkg/dispatch/verdict.go — VERIFIED (read directly)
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

### Generic, restart-safe reservation store (instantiate a second one for eval spend)
```go
// Source: internal/budget/reservation.go — VERIFIED (read directly)
type ReservationStore struct {
	m sync.Map // taskUID (string) -> int64 estimated cents
}

func (s *ReservationStore) Reserve(taskUID string, estimatedCents int64) { /* ... */ }
func (s *ReservationStore) Settle(taskUID string)                       { /* ... */ }
func (s *ReservationStore) TotalReserved() int64                        { /* ... */ }
// HasHeadroom(project, estimatedCents) checks committed+estimate < cap —
// SYS-04's eval store needs an analogous headroom check against its OWN
// cap, not project.Spec.Budget.
```

### Already-adopted anti-gaming integrity rules (SYS-03's source text)
```
# Source: docs/templates/minimal-loop-project/evals/README.md — VERIFIED (read directly, already committed)
## Integrity rules

- Do not change a system candidate and its evaluator in the same experiment.
- Deterministic security, compile, and test failures override probabilistic judge approval.
- Do not silently lower a threshold after seeing candidate results.
- Version evaluator changes and preserve the baseline needed to compare them.
- Keep detailed run evidence in CI artifacts, traces, or a run store rather than duplicating it here.
```

### Minimal CRD spec/status shape to model `SystemCandidate`/`SystemExperiment` on
```go
// Source: api/v1alpha3/wave_types.go — VERIFIED (read directly) — the
// simplest existing CRD in this repo; a good structural template for a
// new minimal CRD (small Spec, Status carries Phase + Conditions + a
// bounded observation, never a derived/aggregate schedule).
type WaveSpec struct {
	ProjectRef string `json:"projectRef"`
	WaveIndex  int    `json:"waveIndex"`
}
type WaveStatus struct {
	Phase      string             `json:"phase,omitempty"`
	Conditions []metav1.Condition `json:"conditions,omitempty"`
	TaskRefs   []string           `json:"taskRefs,omitempty"` // observation only
}
```

## State of the Art

| Old Approach | Current/Proposed Approach | When Changed | Impact |
|--------------|------------------------|---------------|--------|
| `internal/eval` = offline template-byte-ratchet + `count_tokens` API measurement, invoked by `go test`/`make eval`, never wired into the K8s manager | A new runtime CRD subsystem (`SystemCandidate`/`SystemExperiment`) that dispatches real candidate-vs-baseline Jobs through the existing `pkg/dispatch.Subagent` seam and parks results at the approval gate | This phase (55) | `internal/eval` remains the deterministic CI regression layer (unchanged); a genuinely new "does this candidate improve on production" runtime layer is added beside it, not instead of it |
| Gate machinery hardcoded to exactly 5 kinds (Project/Milestone/Phase/Plan/Task) in `cmd/tide/approve.go` | A 6th `findAwaitingSystem` branch, same shape | This phase (proposed) | First precedent for the gate discovery chain extending beyond the five-level hierarchy — worth flagging to future phases (Phase 62's Oversight verbs will likely need the same extension pattern for `cull`/`rescope`/`budget`) |
| Halt-condition idiom used 3x (Billing/Failure/Verify), always scoped to production dispatch | A 4th instance (`EvalBudgetHalt`), deliberately scoped OFF the shared `checkDispatchHolds` chokepoint | This phase (proposed) | First halt condition in the codebase that is intentionally NOT part of the shared chain — document this divergence clearly in code comments so a future refactor doesn't "fix" it into `checkDispatchHolds` by well-intentioned mistake |

**Deprecated/outdated:** Nothing in this phase's domain is being deprecated — this is additive, greenfield machinery riding existing seams.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | Recommend a `SystemCandidate` + `SystemExperiment` two-CRD pair (per `notes/five-loop-model.md`'s already-adopted design) rather than a single merged CRD | Architecture Patterns, Standard Stack | If the planner/discuss-phase prefers a single CRD for v1 simplicity, the plan's task breakdown and CRD scaffolding changes shape, but the core mechanisms (gate reuse, halt condition, manifest intersection) are unaffected either way — LOW risk |
| A2 | "Trailing baseline" = a git-committed, versioned snapshot (ratchet-style) rather than a rolling window of recent live production runs | Common Pitfalls §4 | If the true intent is a rolling-window live baseline, the plan needs a trace/artifact query mechanism this research did not find any existing precedent for — MEDIUM risk; should be confirmed before planning locks the mechanism |
| A3 | The System-loop's "eval harness" dispatch for candidate-vs-baseline should reuse `pkg/dispatch.Subagent`/one-Job-per-dispatch directly (sequential baseline-then-candidate), NOT wait for or depend on Phase 56's fan-out primitive | Governing Decisions §6, Architecture Diagram | If a future re-read of ROADMAP/STATE reveals an implicit Phase-56 dependency this research missed, the dispatch mechanism would need re-design as an N=2 fan-out consumer instead — LOW risk given STATE.md explicitly states "Phase 55... has no hard technical dependency" on Phase 56 |
| A4 | Rollback for template/prompt-kind candidates is "git revert + redeploy, tested by the existing golden/ratchet suite," not a live in-cluster toggle | Common Pitfalls §3 | If SC2 is intended to require a live rollback for EVERY candidate kind including templates, this phase would need to build new template-versioning runtime machinery (a much larger scope than "extends `internal/eval` independently" implies) — MEDIUM risk, worth confirming |
| A5 | The protected-path set for SYS-03's manifest intersection should be declared per candidate kind rather than as one global list | Architecture Patterns §3 | LOW risk — either shape satisfies the requirement; this is implementation detail, not a correctness question |

**If this table is empty:** N/A — table is populated; five assumptions require awareness before/during planning, none are HIGH risk.

## Open Questions (RESOLVED)

1. **What exactly is a "trailing baseline"?**
   - What we know: The requirement text says a candidate is "compared against a trailing baseline." The only existing precedent for a "frozen prior value to diff against" in this codebase is the byte-ratchet mechanism (`internal/eval/testdata/ratchets/*.txt`) — a git-committed integer, manually re-baselined per deliberate commit.
   - What's unclear: Whether "trailing" implies a rolling/recent-N-runs statistical baseline (which would require new telemetry-query machinery this research found no precedent for) or a versioned snapshot (cheap, precedented).
   - Recommendation: Default to the versioned-snapshot interpretation (A2) unless discuss-phase or the planner has additional context; flag explicitly in the plan's own CONTEXT if adopted so it's a recorded decision, not a silent assumption carried forward.
   - **RESOLVED:** trailing baseline = a git-committed versioned snapshot declared on SystemExperimentSpec.Baseline (BaselineSnapshot{Ref, Summary}) — adopted as plan 55-01 decisions D-A/D-B.

2. **Does `SystemExperiment` need its own `Gates.System` field on `Project.Spec.Gates`, or is `"system"` always `PolicyApprove` (never configurable to `auto`)?**
   - What we know: The governing decision is unambiguous that promotion must NEVER be autonomous — "evidence is necessary, human approval is sufficient... never an autonomous promotion" is requirement text, not a policy default.
   - What's unclear: Whether that means `"system"` should not even appear in `Gates`'s configurable vocabulary (hardcoded always-approve, no `auto` option ever, unlike milestone/phase/plan/task which all support `auto`), or whether it should be configurable but default to `approve`.
   - Recommendation: Given the wording, treat `"system"` as **hardcoded always-requires-approval** (never wired into `Gates`'s `GatePolicy` enum at all) rather than a fourth configurable `Gates` field — this is the more conservative, requirement-literal reading, and avoids a foot-gun where an operator could misconfigure `Gates.System=auto` and silently violate the phase's core invariant.
   - **RESOLVED:** the `"system"` gate is hardcoded always-requires-human-approval; no `Gates.System` config field exists — plan 55-06 consumes approval via the annotation gate only, and 55-07's guard grep asserts "system" never enters GatePolicy.

3. **Should `SystemCandidate`/`SystemExperiment` be Project-scoped (owned by/under a Project, namespaced like Milestone/Phase/Plan/Task) or cluster-scoped/independent of any single Project?**
   - What we know: Every existing CRD in this repo is Project-scoped via `owner.LabelProject` + namespace. The System loop conceptually operates on TIDE's own prompt templates/runtime/config — which are shared across ALL Projects in a cluster, not owned by one.
   - What's unclear: Whether v1 ties experiments to the Project that happens to trigger them (simplest, matches every existing pattern) or treats them as cluster-wide singleton resources (more conceptually correct for "promoting TIDE's own runtime," more architectural change).
   - Recommendation: Project-scoped for v1 (matches every existing precedent, lowest risk, and the phase's first real consumer — Phase 57's shadow-pair — is itself Project-scoped dispatch). Flag the cluster-wide framing as a possible future refinement, not a v1 requirement.
   - **RESOLVED:** Project-scoped/namespaced CRDs, matching every existing kind — plan 55-01 decision D-C.

## Environment Availability

| Dependency | Required By | Available | Version | Fallback |
|------------|------------|-----------|---------|----------|
| Go toolchain | Building the new CRD/controller code | ✓ | go1.26.3 (matches `go.mod`'s `go 1.26.0`) | — |
| kind | Layer B integration testing of the new controller | ✓ | v0.31.0 | — |
| kubectl | Manual verification against a kind cluster | ✓ | v1.34.1 client | — |
| Docker | kind cluster backend | ✓ (client reachable) | 29.5.2 client | — |
| controller-gen / setup-envtest | CRD manifest generation + Layer A envtest | Not directly probed (Makefile-installed to `bin/`, standard project workflow) | — | `make manifests generate` installs on demand, per every prior phase's proven workflow |

**Missing dependencies with no fallback:** None identified.
**Missing dependencies with fallback:** None identified — this is a pure Go/K8s-manifest phase using only tooling every prior TIDE phase has already exercised successfully.

## Validation Architecture

### Test Framework

| Property | Value |
|----------|-------|
| Framework | Ginkgo v2.28 + Gomega (Layer A envtest) for controller reconcile logic; plain `go test` for pure functions (manifest-intersection, reservation-store-instance logic) |
| Config file | No new config — reuses `test/integration/kind` (Layer B) and the standard envtest bootstrap already wired for every controller in `internal/controller` |
| Quick run command | `go test ./internal/systemloop/... ./api/v1alpha3/...` (unit-tier, pure-function coverage) |
| Full suite command | `make test` (Layer A, `-short` envtest) then `make test-int` (Layer A full + Layer B kind) — mirrors every prior phase's verification recipe |

### Phase Requirements → Test Map

| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| SYS-01 | Candidate-vs-baseline evidence packet parks at `Status.Phase=AwaitingApproval`; `tide approve` discovers it via a new `findAwaitingSystem` | unit + envtest | `go test ./internal/systemloop/... ./cmd/tide/...` | ❌ Wave 0 — new package |
| SYS-01 | Reverting a promoted candidate is a tested one-step rollback (config/vendor/model kind) | unit | `go test ./internal/systemloop/... -run TestRollback` | ❌ Wave 0 |
| SYS-03 | A candidate touching evaluator/baseline/fixture paths is hard-blocked pre-dispatch | unit | `go test ./internal/systemloop/... -run TestManifestIntersection` | ❌ Wave 0 |
| SYS-04 | Eval-budget exhaustion halts only System-loop dispatch, never `checkDispatchHolds`/production dispatch | unit + envtest | `go test ./internal/systemloop/... ./internal/controller/... -run TestEvalBudgetHalt` | ❌ Wave 0 |
| SYS-04 (live proof) | A real cluster run demonstrates eval-budget exhaustion parking an experiment while production dispatch continues unaffected | manual/live (per this milestone's "every new loop-closing path requires a live billable proof" binding constraint, STATE.md) | N/A — kind cluster + Phoenix/operator sign-off, mirrors Phase 54's SC3 live proof pattern | N/A |

### Sampling Rate
- **Per task commit:** `go test ./internal/systemloop/... ./api/v1alpha3/...`
- **Per wave merge:** `make test` (Layer A)
- **Phase gate:** `make test-int` full suite green (Layer A + Layer B) before `/gsd:verify-work`, PLUS the live billable proof this milestone's binding constraint requires for every new loop-closing path (STATE.md: "'Wired but never ran the shipped path' is this project's own recurring defect class... requires a live billable proof run attached to its verification record, not deferred to milestone close")

### Wave 0 Gaps
- [ ] `api/v1alpha3/system_candidate_types.go` + `system_experiment_types.go` — new CRD types, zero existing coverage
- [ ] `internal/systemloop/` package — entirely new, no existing test scaffolding
- [ ] `cmd/tide/approve_test.go` — extend with `findAwaitingSystem` coverage (existing file, new test cases)
- [ ] CRD manifest generation (`make manifests generate`) — must run before any envtest referencing the new kinds will pass

## Security Domain

### Applicable ASVS Categories

| ASVS Category | Applies | Standard Control |
|---------------|---------|-----------------|
| V2 Authentication | No | No new auth surface — reuses existing K8s RBAC + credproxy HMAC/signed-token flow unchanged |
| V3 Session Management | No | Not applicable — no session concept in this phase |
| V4 Access Control | Yes | The approval gate IS the access-control boundary — `gates.CheckApprove` is the sole authorization check for promotion; a candidate must never self-promote (SYS-03's manifest check + the annotation-based human-only write path are the enforcement) |
| V5 Input Validation | Yes | Manifest-intersection check (SYS-03) is itself an input-validation control over the candidate's declared/actual changed-file set — mirrors `ComputeFileTouchMismatches`'s existing validation discipline |
| V6 Cryptography | No | No new cryptographic surface |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|---------------------|
| Candidate silently promotes itself (evidence-decided drift) | Elevation of Privilege | Hardcode "system" gate as always-requires-human-annotation (never a configurable `auto` policy) — see Open Question 2 |
| Candidate modifies its own evaluator/baseline/fixtures to guarantee a favorable verdict ("evaluator gaming") | Tampering | SYS-03's structural manifest-intersection check, computed BEFORE dispatch, hard-blocking (not prompt-based) — precedent: `ComputeFileTouchMismatches` |
| Eval-budget exhaustion silently starves or blocks production dispatch (a scoping bug) | Denial of Service (self-inflicted) | Keep `ConditionEvalBudgetHalt` structurally isolated from `checkDispatchHolds` — see Common Pitfalls §1; this is the primary security-relevant correctness risk in this phase, not a classic external-attacker threat |
| A promoted-then-rolled-back candidate leaves stale config on a different precedence tier than the one rollback wrote to (partial rollback) | Tampering / Repudiation | Rollback writes to the EXACT SAME tier promotion wrote to (Pattern 4) — record the pre-promotion value on `SystemExperiment.Status` at promotion time, not re-derived at rollback time |
| Approval annotation replay (approving an already-processed experiment a second time) | Repudiation | Reuse `ConsumeApprove`'s existing one-shot consume-and-patch semantics — already mitigates this class of threat (T-04-G2 in the existing threat model) with zero new code |

## Sources

### Primary (HIGH confidence — direct codebase reads this session)
- `internal/eval/doc.go`, `render_test.go`, `cost_replay_test.go` — the existing eval harness's actual shape and import-boundary discipline
- `internal/gates/annotation.go`, `policy.go`, `boundary.go`, `doc.go` — the complete existing gate mechanism
- `internal/budget/reservation.go` — the `ReservationStore` type and its restart-rederivation contract
- `internal/controller/dispatch_helpers.go` (`checkDispatchHolds`, `ResolveProvider`, `ResolveLoopPolicy`, `resolveVendor`) — the precedence-chain and halt-chokepoint patterns
- `api/v1alpha3/loop_types.go`, `shared_types.go`, `project_types.go`, `wave_types.go` — CRD conventions, existing halt-condition vocabulary, budget/gate schema shapes
- `pkg/dispatch/verdict.go`, `run_evidence.go` — the wire-format verdict and evidence-packet schema
- `cmd/tide/approve.go` — the CLI's hardcoded five-branch gate-discovery chain
- `docs/templates/minimal-loop-project/evals/README.md` — the already-adopted, already-committed anti-gaming integrity rules
- `.planning/notes/oversight-reframe-2026-07-22.md`, `.planning/notes/oversight-command-surface-design.md`, `.planning/notes/five-loop-model.md` — the governing design decisions for this phase (LOAD-BEARING, per task instructions)
- `.planning/REQUIREMENTS.md`, `.planning/STATE.md`, `.planning/ROADMAP.md` — current requirement text, binding constraints, phase sequencing
- `./CLAUDE.md`, `go.mod` — project constraints and pinned toolchain

### Secondary (MEDIUM confidence)
- None — this research relied entirely on direct codebase reads and committed project notes; no external web sources were needed or consulted, since the entire domain is internal architecture with no external library/framework surface to verify against Context7 or official docs.

### Tertiary (LOW confidence)
- None.

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — no new dependencies; every reused type/function verified by direct file read
- Architecture: MEDIUM-HIGH — the reuse patterns (gates, halt-condition, reservation store, manifest intersection, precedence chain) are HIGH confidence (verified code); the overall CRD-pair shape and "trailing baseline" dispatch mechanism are MEDIUM (no direct precedent in this codebase, reasoned from adjacent patterns and the already-adopted five-loop-model design)
- Pitfalls: HIGH — all five pitfalls are grounded in specific, named code locations and documented constraints, not speculation

**Research date:** 2026-07-22
**Valid until:** Effectively indefinite for the codebase-mechanics findings (internal architecture, not a fast-moving external dependency) — but re-verify against the live `REQUIREMENTS.md`/`STATE.md` if planning is deferred more than a few phases, since this milestone's roadmap has already been surgically rewritten once (2026-07-22 Oversight reframe) and could shift again before Phase 55 is actually planned.
