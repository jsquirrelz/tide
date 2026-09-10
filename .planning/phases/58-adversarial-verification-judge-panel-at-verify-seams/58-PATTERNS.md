# Phase 58: Adversarial Verification (Judge Panel) at Verify Seams - Pattern Map

**Mapped:** 2026-08-01
**Files analyzed:** 13 (7 modified, 6 new)
**Analogs found:** 13 / 13 (all files have at least a role-match analog; several have an exact analog in the SAME file)

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|--------------------|------|-----------|-----------------|----------------|
| `internal/controller/task_controller.go` (`dispatchVerifier`, `handleVerifierCompletion` extended) | controller | event-driven (K8s reconcile dispatch/consume) | itself — `dispatchVerifier` (:2545) / `handleVerifierCompletion` (:3891) in the SAME file; fan-out precedent `tidepool.go` | exact (self-extension) |
| `internal/controller/verify_panel.go` (NEW) | service / controller-utility | transform (K decisions → 1 decision) | `internal/controller/tidepool.go` (`countQuorumApprovals`, `computeTidepoolReadiness`) + `task_controller.go:2833` `hasDeterministicFailure` | role-match (vote/dominance logic, different indirection) |
| `internal/controller/dispatch_helpers.go` (`resolveVerifyPanelSeats` NEW func) | utility (config resolver) | transform (chart precedence chain) | `resolveVerifierVendor`/`resolveVerifierModel` (:708-734, same file) | exact |
| `internal/dispatch/podjob/backend.go` (`ReadVerifierPanelOut` NEW method) | service (envelope reader) | file-I/O / event-driven (pod termination messages) | `PodStatusEnvelopeReader.ReadVerifierOut` (:226-284, same file) | exact |
| `internal/subagent/common/templates/task_verifier.tmpl` (add `{{if .Verify.Lens}}` block) | config (prompt template) | transform | itself (existing template, not ratcheted) | exact |
| `charts/tide/values.yaml` (add `subagent.verify.levels.task.panel`) | config | config | `subagent.verify.levels` block (:351-371) + `fanout.levels` (:475-482) | exact (same file, sibling block) |
| `cmd/manager/main.go` (wire panel K/seats/reduce env or JSON flag) | config / wiring | config | `verifierModel`/`verifierVendor`/`ParseVerifyLevelDefaults` wiring (:229-330) | exact |
| `internal/controller/verify_panel_test.go` (NEW) | test | unit | `internal/controller/tidepool_test.go` (`TestComputeTidepoolReadiness_*`, `TestCountQuorumApprovals_*`, :64-160) | exact (test shape) |
| `internal/controller/task_controller_verify_panel_test.go` (NEW) or extend `task_verify_dispatch_test.go` | test | unit (fake client + envtest/Ginkgo) | `internal/controller/task_verify_dispatch_test.go` (`TestVerifierInFlightCount`, `makeVerifierJob`) | exact |
| `internal/dispatch/podjob/backend_test.go` (extend) | test | unit | `TestPodStatusEnvelopeReader_ReadVerifierOut_*` (:300-395, same file) | exact |
| `test/integration/kind/verify_panel_ceiling_test.go` (NEW) | test | integration (kind, zero-spend) | `test/integration/kind/tidepool_ceiling_test.go` (whole file) | exact |
| `test/integration/kind/testdata/verify-panel-fixture/` (NEW, billable prong) | fixture (K8s manifests) | file-I/O | `test/integration/kind/testdata/billable-judge-fixture/` (whole dir) | exact |
| `api/v1alpha3/task_types.go` (CONDITIONAL — only if CRD-level panel override needed, Open Question A2) | model (CRD type) | CRUD (K8s object schema) | `TidepoolSpec`/`ReduceSpec`/`DispatchOverride` (:166-293, same file) | role-match (only if planner locks CRD-tier config) |

## Pattern Assignments

### `internal/controller/task_controller.go` — `dispatchVerifier` / `handleVerifierCompletion` (controller, event-driven)

**Analog:** itself (same file) — this is a direct extension of the existing single-verifier dispatch/consume pair, not a new file copying a foreign pattern.

**Dispatch pattern to loop K times** (`dispatchVerifier`, lines 2545-2706):
```go
// internal/controller/task_controller.go:2545
func (r *TaskReconciler) dispatchVerifier(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) (result ctrl.Result, reserved bool, err error) {
	logger := logf.FromContext(ctx)
	attempt := task.Status.Attempt
	verifierJobName := podjob.VerifierJobName("task", string(task.UID), attempt)

	if r.Deps.VerifierImage == "" { /* LO-01 benign park */ }

	// ESC-04/D-10: cap-before-acquire.
	inFlight, cErr := verifierInFlightCount(ctx, r.Client, task.Namespace, project.Name, verifierJobName)
	if inFlight >= defaultVerifierConcurrencyCap {
		return ctrl.Result{RequeueAfter: 10 * time.Second}, false, nil
	}

	vendor := resolveVerifierVendor(project, "task", r.Deps.VerifyDefaults, r.Deps.HelmProviderDefaults)
	if parked, gateRes, gErr := vendorGateCheck(...); gErr != nil { return ... } else if parked { return gateRes, false, nil }

	if r.Deps.ReserveEstimateCents > 0 {
		r.Deps.Reservations.Reserve(string(task.UID), r.Deps.ReserveEstimateCents)
		reserved = true
	}
	// ...token mint, buildVerifierEnvelopeIn, podjob.BuildJobSpec, owner.EnsureOwnerRef, r.Create(ctx, job)...
	// AlreadyExists on Create is idempotent success (SUB-03).
}
```
Extend this into a `for seat := range K` loop: (1) admit the WHOLE panel atomically — `inFlight + K <= cap` in ONE check (Pitfall 1, mirrors `tidepoolWaveCapCheck`'s hold-the-whole-group semantics), not a per-seat defer; (2) resolve `PanelSeat` via the new `resolveVerifyPanelSeats` helper (mirrors `resolveVerifierVendor`); (3) build each seat's envelope via `buildVerifierEnvelopeIn(task, project, attempt, token, seat)` with `Verify.Lens = seat.Lens` and `Provider.Vendor/Model = seat.Vendor/Model` when set; (4) `podjob.VerifierJobName(...) + "-seat" + i` for the deterministic per-seat Job name (idempotency dedup key, SUB-03 precedent); (5) stamp a NEW `verify-seat` label at the SAME create site pattern used for `owner.LabelProject` (lines 2679-2686 — `BuildJobSpec` doesn't stamp it, so stamp it directly after `BuildJobSpec` returns, exactly as the existing code does for the project label).

**Consumption pattern to read K + reduce before ClassifyVerdict** (`handleVerifierCompletion`, lines 3891-3937):
```go
// internal/controller/task_controller.go:3891
func (r *TaskReconciler) handleVerifierCompletion(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, verifierJob *batchv1.Job) (ctrl.Result, error) {
	out, err := readVerifierEnvelope(ctx, r.Deps.EnvReader, string(project.UID), string(task.UID))
	if err != nil {
		synthOut := synthesizeNoEnvelopeOut(task, verifierJob)
		return r.haltVerify(ctx, task, project, synthOut, err.Error(), "VerifierEnvelopeUnreadable", tideprojectv1alpha3.ExitEscalated)
	}
	if out.Verdict == nil {
		return r.haltVerify(ctx, task, project, out, "verifier envelope carried no verdict (fail-closed BLOCKED)", "VerifierVerdictMissing", tideprojectv1alpha3.ExitEscalated)
	}
	raw, mErr := json.Marshal(out.Verdict)
	switch pkgdispatch.ClassifyVerdict(raw) {
	case pkgdispatch.VerdictApproved:
		if hasDeterministicFailure(out.Verdict) { return r.repairOrHalt(ctx, task, project, out) }
		return r.markVerifiedSucceeded(ctx, task, project, out)
	case pkgdispatch.VerdictRepairable:
		return r.repairOrHalt(ctx, task, project, out)
	default:
		return r.haltVerify(ctx, task, project, out, out.Verdict.Summary, "VerifyBlocked", tideprojectv1alpha3.ExitEscalated)
	}
}
```
Insert the panel read+reduce BEFORE this switch, never inside it: call the new `podjob.ReadVerifierPanelOut` (seat-aware, requires all K present — fail-closed park if fewer, mirrors `computeTidepoolReadiness`'s "not all terminal yet" discipline) to get `[]pkgdispatch.GateDecision`, then `reduceGateDecisions(decisions, strategy, minSuccess)` (new `verify_panel.go`) to collapse to ONE `*pkgdispatch.GateDecision`, assign it to `out.Verdict`, and fall through to the EXACT `json.Marshal` + `ClassifyVerdict` switch above unchanged (SC2). When K==1 (no panel config), skip straight to today's single-read path — byte-identical behavior (Assumption A3).

**Existing dominance precedent to generalize** (`hasDeterministicFailure`, lines 2833-2843):
```go
// internal/controller/task_controller.go:2833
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
This is the ONE-judge version of "dominance" already in the codebase — `reduceGateDecisions`'s `dominance` strategy is this same idea applied across K judges' `Verdict` values (any BLOCKED wins; any REPAIRABLE beats APPROVED), not a new concept.

**Seat-aware envelope reader (extend, don't replace)** — `verifierEnvelopeReader` interface (lines 3869-3880):
```go
// internal/controller/task_controller.go:3869
type verifierEnvelopeReader interface {
	ReadVerifierOut(ctx context.Context, projectUID, taskUID string) (pkgdispatch.EnvelopeOut, error)
}

func readVerifierEnvelope(ctx context.Context, reader podjob.EnvelopeReader, projectUID, taskUID string) (pkgdispatch.EnvelopeOut, error) {
	if vr, ok := reader.(verifierEnvelopeReader); ok {
		return vr.ReadVerifierOut(ctx, projectUID, taskUID)
	}
	return reader.ReadOut(ctx, projectUID, taskUID)
}
```
Add a sibling interface-assertion helper `readVerifierPanelEnvelopes` following this EXACT type-assertion-with-fallback idiom, calling a new `ReadVerifierPanelOut` when the concrete reader implements it (K>1 panel config present) and falling back to the single `readVerifierEnvelope` when it does not (K==1 / no panel).

---

### `internal/controller/verify_panel.go` (NEW) (service/controller-utility, transform)

**Analog:** `internal/controller/tidepool.go` (whole file, 683 lines) — same file-header-as-design-doc convention the RESEARCH explicitly calls out; also `task_controller.go:2833` `hasDeterministicFailure` (dominance) and `tidepool.go:250` `countQuorumApprovals` (quorum vote).

**File-header-as-design-doc convention to copy** (`tidepool.go:17-46`):
```go
// tidepool.go — the Phase 56 FAN-01 tidepool convergence semantics:
//
//  1. computeTidepoolReadiness — the D-08 all-terminal + minSuccess readiness
//     check, a resolver STRUCTURALLY SEPARATE from computeGlobalIndegree
//     ...
package controller
```
`verify_panel.go` should open with the same numbered-responsibilities header (reduceGateDecisions / PanelSeat resolution / seat-label helpers), stating explicitly WHY this is structurally separate from `tidepool.go` (product-diverging vs. opinion-converging, per RESEARCH's Anti-Patterns section) — the same discipline that keeps `computeTidepoolReadiness` un-folded into `computeGlobalIndegree`.

**Quorum vote precedent** (`tidepool.go:244-263`):
```go
// internal/controller/tidepool.go:250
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
`reduceGateDecisions`'s `quorum` strategy is this SAME vote-counting logic with the Task-CR indirection removed — count `d.Verdict == pkgdispatch.VerdictApproved` directly over the in-hand `[]pkgdispatch.GateDecision` slice (no CRD `Status` read-back needed, since all K decisions are already Go values by the time this function runs).

**Readiness-gate precedent (all-terminal-first) to mirror at the pod-collection level** (`tidepool.go:104-139`):
```go
// internal/controller/tidepool.go:120
func (r *TaskReconciler) computeTidepoolReadiness(siblings []tideprojectv1alpha3.Task, minSuccess int) (ready, groupFailed bool) {
	if len(siblings) == 0 {
		return false, false
	}
	terminal, succeeded := 0, 0
	for i := range siblings {
		switch siblings[i].Status.Phase {
		case tideprojectv1alpha3.LevelPhaseSucceeded:
			terminal++
			succeeded++
		case tideprojectv1alpha3.LevelPhaseFailed:
			terminal++
		}
	}
	if terminal < len(siblings) {
		return false, false // not all terminal yet — ordinary requeue
	}
	return succeeded >= minSuccess, succeeded < minSuccess
}
```
`ReadVerifierPanelOut`'s "require all K seats present before reducing" check is this SAME "not all terminal yet -> keep parking" discipline, applied to K pods instead of K sibling Task CRs — the childless-contract rule (`len(siblings)==0` -> never a false-ready) maps onto "zero seat pods found yet" -> never a false-ready reduce either.

**Reduce function shape** (RESEARCH's own illustrative draft, `.planning/.../58-RESEARCH.md` lines 210-245 — NOT existing code, but the concrete shape to implement):
```go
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
		return pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked, Summary: fmt.Sprintf("unknown panel reduce strategy %q", strategy)}
	}
}
```
CRITICAL (Pitfall 3): `dominantDecision`/`mergedApproved` MUST union `Findings` from ALL K decisions, never truncate to the winning verdict's own finding set — this is the entire point of adversarial verification (coverage-not-conservatism, per `task_verifier.tmpl`'s own directive below).

---

### `internal/controller/dispatch_helpers.go` — `resolveVerifyPanelSeats` (NEW func) (utility, transform)

**Analog:** `resolveVerifierVendor` / `resolveVerifierModel` (same file, lines 708-734) — the exact chart-then-`ResolveProvider`-borrow precedence idiom every resolver in this file already shares.

```go
// internal/controller/dispatch_helpers.go:708
func resolveVerifierModel(project *tideprojectv1alpha3.Project, level string, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) string {
	if chartDefaults.Model != "" {
		return chartDefaults.Model
	}
	return ResolveProvider(project, level, helmDefaults).Model
}

// internal/controller/dispatch_helpers.go:729
func resolveVerifierVendor(project *tideprojectv1alpha3.Project, level string, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) string {
	if chartDefaults.Vendor != "" {
		return chartDefaults.Vendor
	}
	return ResolveProvider(project, level, helmDefaults).Vendor
}
```
`resolveVerifyPanelSeats(project, level, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) []PanelSeat` should parameterize this SAME two-tier chain by seat index: an empty `seat.Vendor`/`seat.Model` in the chart's `panel.seats[i]` entry falls through to `resolveVerifierVendor`/`resolveVerifierModel`'s existing single-verifier resolution (the K==1 degenerate case is then just "one seat, no overrides" — byte-identical to today). `PanelSeat{Vendor, Model, Lens}` should mirror `DispatchOverride`'s field shape (`api/v1alpha3/task_types.go:250-270`, `Image`/`Vendor`/`Model`) per RESEARCH's explicit signal — but land as a NEW type (not a reuse of `TidepoolSpec.SiblingOverrides`), since `DispatchOverride`'s own doc comment (`task_types.go:247`) explicitly scope-fences FAN-03 diversity out of that struct.

**In-flight-count precedent to generalize for whole-panel admission** (`verifierInFlightCount`, lines 1095-1136):
```go
// internal/controller/dispatch_helpers.go:1112
func verifierInFlightCount(ctx context.Context, c client.Client, ns, projectName, excludeJobName string) (int, error) {
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs,
		client.InNamespace(ns),
		client.MatchingLabels{
			"tideproject.k8s/role": "verifier",
			owner.LabelProject:     projectName,
		},
	); err != nil {
		return 0, err
	}
	n := 0
	for i := range jobs.Items {
		if jobs.Items[i].Name == excludeJobName { continue }
		if jobs.Items[i].DeletionTimestamp != nil { continue }
		if !isJobTerminal(&jobs.Items[i]) { n++ }
	}
	return n, nil
}
```
Pitfall 1's fix (whole-panel atomic admission, `inFlight + K <= cap`) is a straight application of this EXISTING helper's return value — no new List call needed, just a different comparison at the `dispatchVerifier` call site plus (per Common Pitfalls) either raising `defaultVerifierConcurrencyCap` via chart config or gating on the sum.

---

### `internal/dispatch/podjob/backend.go` — `ReadVerifierPanelOut` (NEW method) (service, file-I/O/event-driven)

**Analog:** `PodStatusEnvelopeReader.ReadVerifierOut` (same file, lines 226-284) — the exact method being generalized.

```go
// internal/dispatch/podjob/backend.go:226
func (r *PodStatusEnvelopeReader) ReadVerifierOut(ctx context.Context, projectUID, taskUID string) (pkgdispatch.EnvelopeOut, error) {
	if r.Client == nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("no client configured to read verifier termination envelope for task %s", taskUID)
	}
	var pods corev1.PodList
	if err := r.Client.List(ctx, &pods, client.MatchingLabels{
		"tideproject.k8s/task-uid": taskUID,
		"tideproject.k8s/role":     string(JobKindVerifier),
	}); err != nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("list verifier pods for task %s: %w", taskUID, err)
	}

	bestAttempt := -1
	var bestMsg, bestPod string
	for _, pod := range pods.Items {
		for _, status := range pod.Status.ContainerStatuses {
			if status.Name != ContainerNameSubagent || status.State.Terminated == nil {
				continue
			}
			msg := strings.TrimSpace(status.State.Terminated.Message)
			if msg == "" { continue }
			attempt := 0
			if a, err := strconv.Atoi(pod.Labels[owner.LabelAttempt]); err == nil { attempt = a }
			if attempt > bestAttempt {
				bestAttempt = attempt
				bestMsg = msg
				bestPod = pod.Namespace + "/" + pod.Name
			}
		}
	}
	if bestAttempt < 0 {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("no verifier termination envelope found for task %s", taskUID)
	}
	var out pkgdispatch.EnvelopeOut
	if err := json.Unmarshal([]byte(bestMsg), &out); err != nil { ... }
	if out.Verdict == nil {
		var stub pkgdispatch.TerminationStub
		if err := json.Unmarshal([]byte(bestMsg), &stub); err == nil && stub.GateDecision != "" {
			out.Verdict = &pkgdispatch.GateDecision{
				Verdict: pkgdispatch.Verdict(stub.GateDecision),
				Summary: fmt.Sprintf("verdict relayed via termination stub (%d findings, %d high-severity; full GateDecision on the namespace-local PVC)",
					stub.FindingsCount, stub.HighSeverityCount),
			}
		}
	}
	return out, nil
}
```
`ReadVerifierPanelOut(ctx, projectUID, taskUID string) ([]pkgdispatch.GateDecision, error)` copies this EXACT List + per-pod TerminationStub-graft loop, but (Pitfall 2, mandatory not optional): (1) do NOT pick "highest attempt" — instead key by the NEW `tideproject.k8s/verify-seat` label, require exactly K distinct seat values present among terminated pods (fail with a distinguishable "not all seats terminal yet" signal the caller treats as an ordinary requeue, not a hard error — mirrors `computeTidepoolReadiness`'s "not all terminal yet" park); (2) return the full `[]pkgdispatch.GateDecision` (one per seat, stub-graft applied identically per seat) rather than collapsing to one `EnvelopeOut`. The stub-graft logic (`out.Verdict == nil` -> unmarshal `TerminationStub` -> build a `GateDecision` from `stub.GateDecision`) is copied VERBATIM per seat — it is role/attempt-agnostic already.

---

### `internal/subagent/common/templates/task_verifier.tmpl` (config, transform)

**Analog:** itself — this is a direct, small extension (NOT byte-ratcheted; only the 5 planner/executor templates carry the STRICT ratchet).

**Existing coverage-not-conservatism directive to preserve unchanged** (lines 58-69):
```
{{/* WHY (EVAL-04, coverage-not-conservatism): the finding set is the load-
     bearing artifact this template exists to produce. Filtering findings by
     severity here would silently delete the record gate policy needs; the
     directive below states the positive scope explicitly rather than
     leaving "how much to report" to inference. */ -}}
Report a finding for EVERY deviation you observe, however small, tagged with
an explicit severity (e.g. blocker, major, advisory) and an explicit
confidence (e.g. high, medium, low) on each one. Coverage is your job, not
triage — record the full finding set and let severity/confidence speak for
each entry.
```
This is exactly what the RESEARCH's Pitfall 3 (findings loss on convergence) and the panel-level union rule depend on — do NOT weaken this text when adding the lens block.

**New optional lens block** (RESEARCH's exact proposed insertion, before the "Gate command:" section around line 71):
```
{{if .Verify.Lens}}
Your panel seat's specific focus for THIS pass (in addition to the base
verdict semantics above — this narrows your attention, it does not relax
the coverage directive):
{{.Verify.Lens}}
{{end}}
```
This is ONE template, K renders (per-seat `Lens` string in `VerifyContext`, `pkg/dispatch/envelope.go:614`) — never K separate `.tmpl` files.

---

### `charts/tide/values.yaml` (config, config)

**Analog:** the existing `subagent.verify.levels` block (same file, lines 351-371) and `fanout.levels` block (lines 475-482) — sibling chart surfaces in the SAME file.

```yaml
# charts/tide/values.yaml:351
verify:
  model: ""
  vendor: ""
  posture: auto
  levels:
    task:
      enabled: true
      maxIterations: 3
      onExhaustion: requireApproval
    plan:
      enabled: false
      ...
```
```yaml
# charts/tide/values.yaml:475
fanout:
  defaults:
    maxShape: 5
    aggregateCap: 10
  levels:
    task:
      maxShape: 5
```
New `subagent.verify.levels.task.panel` block should nest under the EXISTING `verify.levels.task` entry, following the identical doc-comment convention above it (resolution-chain table, D-xx decision references, explicit precedence order) — e.g.:
```yaml
    task:
      enabled: true
      maxIterations: 3
      onExhaustion: requireApproval
      panel:
        k: 1              # 1 = today's single-verifier behavior (degenerate case, Assumption A3)
        seats: []          # [{vendor, model, lens}], index-aligned, length k when non-degenerate
        reduce:
          strategy: dominance   # dominance | quorum — NOT tidepool's "quorum"/"judge" enum (Assumption A4)
          minSuccess: 1
```
Every new chart key here MUST land in the SAME commit as its `cmd/manager/main.go` env/flag-parse wiring (Pitfall 5 — chart is a FIXED contract, binary catches up, never reverse).

---

### `cmd/manager/main.go` (config/wiring, config)

**Analog:** the `verifierModel`/`verifierVendor`/`verifyLevelDefaults` wiring block (same file, lines 229-330) — the exact "chart env var -> validated Go struct field -> assigned once, shared across both Deps literals" idiom this project uses for every verify-tier chart knob.

```go
// cmd/manager/main.go:231-241
verifierModel := envOrDefault("TIDE_VERIFIER_MODEL", "")
verifierVendor := envOrDefault("TIDE_VERIFIER_VENDOR", "")
```
```go
// cmd/manager/main.go:296-300
verifyLevelDefaults, err := pkgdispatch.ParseVerifyLevelDefaults(verifyLevelsJSON)
if err != nil {
	fmt.Fprintf(os.Stderr, "invalid --verify-levels-json: %v\n", err)
	os.Exit(1)
}
```
```go
// cmd/manager/main.go:312-317
if verifierVendor != "" {
	if err := pkgdispatch.ValidateVendor(verifierVendor); err != nil {
		fmt.Fprintf(os.Stderr, "invalid TIDE_VERIFIER_VENDOR: %v\n", err)
		os.Exit(1)
	}
}
```
```go
// cmd/manager/main.go:318-330
verifyDefaults := controller.VerifyDefaults{
	Image:  verifierImage,
	Model:  verifierModel,
	...
}
```
Panel config (K/seats/reduce strategy/minSuccess) should either extend `--verify-levels-json`'s existing parsed struct (`pkgdispatch.LevelVerifyDefault`, resolved via `VerifyDefaults.Levels` map, same `dispatch_helpers.go:225-251` carrier) OR add a parallel `--verify-panel-json` flag following the SAME fail-fast-parse-before-any-component-construction pattern as `ParseVerifyLevelDefaults`. Whichever shape is chosen, validate it BEFORE component construction (mirrors the `os.Exit(1)` fail-fast block above) and assign it into `VerifyDefaults` ONCE, shared across `TaskReconcilerDeps` (line ~566) exactly as `verifyDefaults` already is — never a second, independently-resolved copy (the "forgotten Dispatcher field" cascade-8 anti-pattern this project's CLAUDE.md explicitly warns about).

---

### `internal/controller/verify_panel_test.go` (NEW) (test, unit)

**Analog:** `internal/controller/tidepool_test.go` (`TestComputeTidepoolReadiness_*`, `TestCountQuorumApprovals_*`, lines 64-160).

```go
// internal/controller/tidepool_test.go:70
func TestComputeTidepoolReadiness_NotAllTerminal_OrdinaryRequeue(t *testing.T) {
	...
	ready, groupFailed := r.computeTidepoolReadiness(siblings, 2)
	...
}
```
```go
// internal/controller/tidepool_test.go:131
func TestCountQuorumApprovals_NoRecordedVerdict_CountsAsApproval(t *testing.T) {
	...
	if got := countQuorumApprovals(siblings); got != 1 {
		t.Errorf("countQuorumApprovals = %d, want 1 ...", got)
	}
}
```
Copy this exact table-of-named-scenario-functions shape for `reduceGateDecisions`: one test per named scenario (`TestReduceGateDecisions_Quorum_MeetsThreshold`, `TestReduceGateDecisions_Dominance_AnyBlockedWins`, `TestReduceGateDecisions_FindingsUnion_AllKPreserved`, `TestReduceGateDecisions_UnknownStrategy_FailsClosedBlocked`) — plain-Go `*testing.T`, no Ginkgo needed (mirrors `tidepool_test.go`'s own `func TestXxx(t *testing.T)` style for pure-function logic, reserving Ginkgo for reconciler-loop specs).

---

### `internal/controller/task_controller_verify_panel_test.go` (NEW) or extend `task_verify_dispatch_test.go` (test, unit)

**Analog:** `internal/controller/task_verify_dispatch_test.go` (`TestVerifierInFlightCount`, `makeVerifierJob` helper, lines 55-96).

```go
// internal/controller/task_verify_dispatch_test.go:65
func makeVerifierJob(name, ns, projectName string, terminal bool) *batchv1.Job {
	j := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ns,
			Labels: map[string]string{
				"tideproject.k8s/role":    "verifier",
				"tideproject.k8s/project": projectName,
			},
		},
		Spec: batchv1.JobSpec{ /* minimal valid PodSpec */ },
	}
	if terminal {
		j.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	}
	return j
}
```
Reuse `makeVerifierJob` as-is, adding a `seat int` param (stamping the new `verify-seat` label) for the K-seat dispatch tests: `TestDispatchVerifyPanel_DistinctSeats` (fake-client, asserts K Jobs created with distinct seat labels + distinct rendered prompts per `Lens`), `TestDispatchVerifyPanel_ConcurrencyCap_AdmitsWholePanelAtomically` (Pitfall 1 regression — K seats never partially dispatch). File header should follow `task_verify_dispatch_test.go`'s own convention (plan/task provenance comment + explicit note on which entry point makes `-run` non-vacuous, since this package shares a Ginkgo suite entry point).

---

### `internal/dispatch/podjob/backend_test.go` (extend) (test, unit)

**Analog:** `TestPodStatusEnvelopeReader_ReadVerifierOut_*` (same file, lines 300-395).

```go
// internal/dispatch/podjob/backend_test.go:351
func TestPodStatusEnvelopeReader_ReadVerifierOut_PicksHighestAttempt(t *testing.T) {
	taskUID := "task-uid-attempts"
	stub1, _ := json.Marshal(pkgdispatch.TerminationStub{GateDecision: "REPAIRABLE"})
	stub2, _ := json.Marshal(pkgdispatch.TerminationStub{GateDecision: "APPROVED"})

	reader := &PodStatusEnvelopeReader{
		Client: fake.NewClientBuilder().
			WithScheme(testScheme(t)).
			WithObjects(
				terminatedPod("verifier-attempt-2", taskUID, string(stub2),
					map[string]string{"tideproject.k8s/role": "verifier", owner.LabelAttempt: "2"}),
				terminatedPod("verifier-attempt-1", taskUID, string(stub1),
					map[string]string{"tideproject.k8s/role": "verifier", owner.LabelAttempt: "1"}),
			).
			Build(),
	}
	got, err := reader.ReadVerifierOut(context.Background(), "project-uid", taskUID)
	...
}
```
Add `TestPodStatusEnvelopeReader_ReadVerifierPanelOut_*` using the SAME `terminatedPod(...)` helper, extended with a `verify-seat` label, e.g. `terminatedPod("verifier-seat-0", taskUID, string(stub0), map[string]string{"tideproject.k8s/role": "verifier", "tideproject.k8s/verify-seat": "0"})`. Required scenarios (mirror the existing table): `_AllKSeatsPresent_ReturnsKDecisions`, `_FewerThanKSeatsTerminal_NotReadyError` (Pitfall 2 regression — the exact bug this method exists to prevent), `_DuplicateSeatLabel_FailsClosed`.

---

### `test/integration/kind/verify_panel_ceiling_test.go` (NEW) (test, integration/kind)

**Analog:** `test/integration/kind/tidepool_ceiling_test.go` (whole file — the D-14.1 ceiling-load Ginkgo spec).

```go
// test/integration/kind/tidepool_ceiling_test.go:111
var _ = Describe("Tidepool ceiling load — wave-cap hold + quorum reduce (FAN-02 D-14.1)", Label("kind"), func() {
	...
	It("D-14.1: group-a dispatches under the cap; group-b holds; the hold clears once group-a is terminal; both quorum reduces converge with zero reduce Jobs", func() {
		...
	})
})
```
Copy this file's overall shape: (1) `Describe(..., Label("kind"), func() { ... })` + one `It(...)` proving the mechanical path end-to-end; (2) the "wait-for-signal" stub-subagent test mode (`cmd/stub-subagent/main.go:dispatchWaitForSignal`) for deterministic non-terminal occupancy at the concurrency-cap boundary — needed here for a K=3 (or higher) panel proving Pitfall 1's whole-panel-atomic-admission fix under load, zero API spend; (3) the header-comment convention documenting exactly which SC/D-number the spec proves and what deviates from the plan's illustrative fixture text.

---

### `test/integration/kind/testdata/verify-panel-fixture/` (NEW, billable prong) (fixture, file-I/O)

**Analog:** `test/integration/kind/testdata/billable-judge-fixture/` (whole directory — Phase 56 D-14.2's live billable judge proof fixture, the most recent "K-parallel real-API dispatch fixture" precedent in the repo).

```
test/integration/kind/testdata/billable-judge-fixture/
├── namespace.yaml
├── per-namespace-resources.yaml
├── hierarchy.yaml
├── tidepool-task.yaml
├── demo-remote-pvc.yaml
├── demo-remote-init-job.yaml
├── git-http-server-deployment.yaml
└── seed-prompt-job.yaml
```
Mirror this exact manifest set: `namespace.yaml` + `per-namespace-resources.yaml` (secrets/RBAC scoping), `hierarchy.yaml` (the Project/Milestone/.../Task chain with a LOCKED `Verification.GateCommand`, small and cheap), a real in-cluster git remote (`demo-remote-pvc.yaml` + `demo-remote-init-job.yaml` + `git-http-server-deployment.yaml`, anonymous smart-HTTP — needed since a real verifier dispatch still needs the executor's git worktree to exist), and `seed-prompt-job.yaml` (materializes the PromptPath artifact the verifier reads). The one addition this fixture needs beyond the tidepool precedent: a small (K=2 or K=3) `subagent.verify.levels.task.panel` override on the fixture's Project (or a `--set` override at helm-install time) so the live proof actually dispatches a real panel, not a single verifier.

---

### `api/v1alpha3/task_types.go` (CONDITIONAL — only if the planner locks a CRD-tier override, Open Question A2)

**Analog:** `TidepoolSpec` / `ReduceSpec` / `DispatchOverride` (same file, lines 166-293) — the doc-comment and CEL-validation conventions to follow IF a CRD field is added.

```go
// api/v1alpha3/task_types.go:279
type ReduceSpec struct {
	// +kubebuilder:validation:Enum=quorum;judge
	Strategy string `json:"strategy"`

	// +kubebuilder:validation:Minimum=1
	MinSuccess int32 `json:"minSuccess"`
}
```
```go
// api/v1alpha3/task_types.go:250
type DispatchOverride struct {
	Image string `json:"image,omitempty"`
	// +kubebuilder:validation:Enum=anthropic;openai;amazon;google;xai
	Vendor string `json:"vendor,omitempty"`
	Model  string `json:"model,omitempty"`
}
```
Per RESEARCH's Assumption A2, this phase is recommended to be CHART-ONLY (operator posture, not per-Project authored intent) — this analog entry exists only as the fallback pattern if discuss-phase/plan-check locks the opposite decision. If added, it MUST NOT be `TidepoolSpec.SiblingOverrides` reuse (explicitly scope-fenced against by that field's own doc comment at line 236) — a NEW `PanelSpec`/`PanelSeat` type mirroring `ReduceSpec`'s enum-validation style and `DispatchOverride`'s field shape.

## Shared Patterns

### Fail-closed verdict classification (unchanged consumer, SC2)
**Source:** `pkg/dispatch/verdict.go:102` `ClassifyVerdict`
**Apply to:** the REDUCED `GateDecision` only — never call this per-seat inside the reduce itself; `handleVerifierCompletion`'s existing single call site (task_controller.go:3924) stays the ONE chokepoint.
```go
func ClassifyVerdict(raw json.RawMessage) Verdict {
	if len(raw) == 0 {
		return VerdictBlocked // empty JSON
	}
	var parsed struct{ Verdict string `json:"verdict"` }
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

### Chart-tier config resolution precedence (two-tier: chart -> compiled/borrowed fallback)
**Source:** `internal/controller/dispatch_helpers.go:708-734` (`resolveVerifierModel`/`resolveVerifierVendor`)
**Apply to:** `resolveVerifyPanelSeats`, and any new `VerifyDefaults.Levels[level].Panel` chart-tier read.
```go
func resolveVerifierVendor(project *tideprojectv1alpha3.Project, level string, chartDefaults VerifyDefaults, helmDefaults ProviderDefaults) string {
	if chartDefaults.Vendor != "" {
		return chartDefaults.Vendor
	}
	return ResolveProvider(project, level, helmDefaults).Vendor
}
```

### Deterministic idempotent Job naming (dedup key = the name itself, SUB-03)
**Source:** `internal/dispatch/podjob/names.go:72` `VerifierJobName`
**Apply to:** the new per-seat Job name (`VerifierJobName(...) + "-seat" + strconv.Itoa(i)`), and `dispatchVerifier`'s existing `apierrors.IsAlreadyExists(createErr)` treat-as-success branch (task_controller.go:2692-2701) — copy verbatim per seat.
```go
func VerifierJobName(level, parentUID string, attempt int) string {
	return fmt.Sprintf("tide-verifier-%s-%s-%d", level, parentUID, attempt)
}
```

### Incremental group-reservation (never re-charge the full total on re-reconcile, D-13)
**Source:** `internal/controller/tidepool_rails.go:330-397` `ensureTidepoolGroupReservation`
**Apply to:** whatever function reserves the K-seat panel's total cost at first dispatch.
```go
// tidepool_rails.go:383-397
var groupAlreadyReserved int64
for uid := range estimates {
	groupAlreadyReserved += reservations.ReservedFor(uid)
}
incremental := max(total-groupAlreadyReserved, 0)

if incremental > 0 && !reservations.HasHeadroom(project, incremental) {
	if pErr := setTidepoolGroupBudgetBlocked(ctx, c, project, total, reservations.TotalReserved()); pErr != nil {
		return true, fmt.Errorf("ensureTidepoolGroupReservation: %w", pErr)
	}
	return true, nil
}
reservations.ReserveGroup(estimates)
return false, nil
```
This is the EXACT bug class (Pitfall 4) that will reproduce if a naive per-seat `Reservations.Reserve` call runs on every reconcile instead of once per panel-group, idempotently.

### Read-only pod spec on every judge seat (V4 Access Control)
**Source:** `internal/controller/task_controller.go:2639-2656` (`dispatchVerifier`'s `podjob.BuildJobSpec` call, `ReadOnly: true`)
**Apply to:** every per-seat `BuildJobSpec` call in the K-loop — must stay `ReadOnly: true` on ALL K seats, not just seat 0.
```go
job := podjob.BuildJobSpec(podjob.BuildOptions{
	Kind:        podjob.JobKindVerifier,
	...
	ReadOnly:    true,
	GateCommand: task.Spec.Verification.GateCommand,
	...
})
```

## No Analog Found

None — every file in the phase's file list has at least a role-match analog in the existing codebase (verify-tier dispatch/consume, tidepool fan-out/reduce, and chart-config wiring together cover the full shape this phase needs). The ONE genuinely new mechanism — `reduceGateDecisions`'s vote/dominance logic over in-hand `GateDecision` values rather than over sibling CRDs — has no direct precedent file, but is explicitly a generalization of two EXISTING single-instance functions (`hasDeterministicFailure` + `countQuorumApprovals`) per RESEARCH's own "Key insight," not a pattern with zero codebase grounding.

## Metadata

**Analog search scope:** `internal/controller/` (task_controller.go, tidepool.go, tidepool_rails.go, dispatch_helpers.go + their `_test.go` siblings), `internal/dispatch/podjob/` (backend.go, names.go + backend_test.go), `internal/subagent/common/templates/`, `charts/tide/values.yaml`, `cmd/manager/main.go`, `api/v1alpha3/task_types.go`, `pkg/dispatch/verdict.go`, `internal/owner/label.go`, `test/integration/kind/` (tidepool_ceiling_test.go + testdata/billable-judge-fixture/)
**Files scanned:** ~20 source files + 4 test files read directly this session (line-ranged, no full-file loads over ~700 lines except tidepool.go's first 330 of 683)
**Pattern extraction date:** 2026-08-01
