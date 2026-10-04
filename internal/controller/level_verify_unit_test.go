/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// level_verify_unit_test.go — Phase 52 Plan 08 Task 2: pure-function unit
// tests for level_verify.go's dispatch-decision guard and envelope-shape
// construction. Plain testing.T functions, mirroring span_emission_unit_test.go's
// precedent (51-03's own decision log): internal/controller's sole Ginkgo
// entry point is TestControllers, so a Ginkgo Describe/It here would
// vacuously pass 0 specs under `go test -run TestLevelVerify`. These tests
// have no client.Client/context dependency, so the plain testing.T shape
// genuinely executes.
package controller

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// lockedVerificationSpec is a minimal active-and-Locked fixture spec shared
// by the decision-table subtests below.
func lockedVerificationSpec() tideprojectv1alpha3.VerificationSpec {
	return tideprojectv1alpha3.VerificationSpec{
		Phase:       verificationPhaseLocked,
		GateCommand: "make test-phase-gate",
		Commands:    []string{"make lint"},
	}
}

// chartEnabledPhase is the shared "chart-enabled at phase level" fixture the
// decision-table subtests below pass so the D-04 enablement AND-gate does
// not itself gate the pre-existing inactive/converged/engaging assertions —
// TestLevelVerifyDecision_Enablement below is what actually exercises the
// enablement axis.
func chartEnabledPhase() VerifyDefaults {
	return VerifyDefaults{Levels: map[string]pkgdispatch.LevelVerifyDefault{
		"phase": {Enabled: true},
	}}
}

// TestLevelVerifyDecision covers the four mutually-exclusive branches
// levelVerifyDecision's pure guard evaluates (inactive / converged /
// engaging-needs-dispatch / engaging-already-verifying), matching the
// plan's required "inactive / converged / engaging" coverage.
func TestLevelVerifyDecision(t *testing.T) {
	t.Run("inactive_no_gate_command", func(t *testing.T) {
		spec := tideprojectv1alpha3.VerificationSpec{Phase: verificationPhaseLocked}
		got := levelVerifyDecision(spec, nil, nil, "", nil, "phase", chartEnabledPhase())
		if got != levelVerifyInactive {
			t.Fatalf("levelVerifyDecision() = %v, want levelVerifyInactive", got)
		}
	})

	t.Run("inactive_not_locked", func(t *testing.T) {
		spec := tideprojectv1alpha3.VerificationSpec{Phase: "Draft", GateCommand: "make test"}
		got := levelVerifyDecision(spec, nil, nil, "", nil, "phase", chartEnabledPhase())
		if got != levelVerifyInactive {
			t.Fatalf("levelVerifyDecision() = %v, want levelVerifyInactive (Draft contract must never activate)", got)
		}
	})

	t.Run("converged", func(t *testing.T) {
		spec := lockedVerificationSpec()
		ls := &tideprojectv1alpha3.LoopStatus{ExitReason: tideprojectv1alpha3.ExitApproved}
		got := levelVerifyDecision(spec, ls, nil, tideprojectv1alpha3.LevelPhaseVerifying, nil, "phase", chartEnabledPhase())
		if got != levelVerifyConverged {
			t.Fatalf("levelVerifyDecision() = %v, want levelVerifyConverged (post-approval convergence guard, T-52-25)", got)
		}
	})

	// An escalated loop still never re-dispatches (the original guarantee of
	// this case) but it must NOT be treated as converged: converged tells the
	// caller to proceed to patch{Level}Succeeded, which laundered a BLOCKED
	// verdict into Succeeded/Complete — and at Project level published it to
	// the remote via the post-Complete boundary push (260913-vhl).
	t.Run("escalated_is_held_never_converged_or_redispatched", func(t *testing.T) {
		spec := lockedVerificationSpec()
		ls := &tideprojectv1alpha3.LoopStatus{ExitReason: tideprojectv1alpha3.ExitEscalated}
		got := levelVerifyDecision(spec, ls, nil, tideprojectv1alpha3.LevelPhaseAwaitingApproval, nil, "phase", chartEnabledPhase())
		if got != levelVerifyHeld {
			t.Fatalf("levelVerifyDecision() = %v, want levelVerifyHeld", got)
		}
	})

	// ...but once the operator resolves it (`tide resume` / approve both write
	// WaveOrLevelPaused=False, and neither clears ExitReason), the level must
	// proceed — otherwise the fix would convert every recoverable park into a
	// permanent stall.
	t.Run("escalated_then_resolved_by_operator_converges", func(t *testing.T) {
		spec := lockedVerificationSpec()
		ls := &tideprojectv1alpha3.LoopStatus{ExitReason: tideprojectv1alpha3.ExitEscalated}
		for _, reason := range []string{tideprojectv1alpha3.ReasonApprovedByUser, tideprojectv1alpha3.ReasonResumedByUser} {
			conds := []metav1.Condition{{
				Type:   tideprojectv1alpha3.ConditionWaveOrLevelPaused,
				Status: metav1.ConditionFalse,
				Reason: reason,
			}}
			if got := levelVerifyDecision(spec, ls, conds, tideprojectv1alpha3.LevelPhaseRunning, nil, "phase", chartEnabledPhase()); got != levelVerifyConverged {
				t.Fatalf("levelVerifyDecision(%s) = %v, want levelVerifyConverged", reason, got)
			}
		}
	})

	t.Run("engaging_needs_dispatch", func(t *testing.T) {
		spec := lockedVerificationSpec()
		ls := &tideprojectv1alpha3.LoopStatus{} // ExitReason empty: loop not yet concluded
		got := levelVerifyDecision(spec, ls, nil, "", nil, "phase", chartEnabledPhase())
		if got != levelVerifyNeedsDispatch {
			t.Fatalf("levelVerifyDecision() = %v, want levelVerifyNeedsDispatch", got)
		}
	})

	t.Run("engaging_already_verifying", func(t *testing.T) {
		spec := lockedVerificationSpec()
		ls := &tideprojectv1alpha3.LoopStatus{}
		got := levelVerifyDecision(spec, ls, nil, tideprojectv1alpha3.LevelPhaseVerifying, nil, "phase", chartEnabledPhase())
		if got != levelVerifyAlreadyVerifying {
			t.Fatalf("levelVerifyDecision() = %v, want levelVerifyAlreadyVerifying", got)
		}
	})

	t.Run("engaging_nil_loop_status_is_not_converged", func(t *testing.T) {
		spec := lockedVerificationSpec()
		got := levelVerifyDecision(spec, nil, nil, "", nil, "phase", chartEnabledPhase())
		if got != levelVerifyNeedsDispatch {
			t.Fatalf("levelVerifyDecision() = %v, want levelVerifyNeedsDispatch (nil LoopStatus must not be treated as converged)", got)
		}
	})
}

// TestLevelVerifyDecision_Enablement covers the Phase 53 D-04 enablement
// axis folded into levelVerifyDecision's FIRST early-return: a resolved,
// Locked contract with no chart default and no authored Project-scope entry
// is inactive (byte-identical to the no-contract off-switch); a chart
// Enabled:true default activates it; an authored Project-scope entry
// activates it even when the chart posture is disabled (operator intent on
// the CR outranks the install default, D-04's own precedence).
func TestLevelVerifyDecision_Enablement(t *testing.T) {
	spec := lockedVerificationSpec()
	ls := &tideprojectv1alpha3.LoopStatus{}

	t.Run("locked contract, no chart default, no authored entry -> inactive", func(t *testing.T) {
		got := levelVerifyDecision(spec, ls, nil, "", nil, "phase", VerifyDefaults{})
		if got != levelVerifyInactive {
			t.Fatalf("levelVerifyDecision() = %v, want levelVerifyInactive (chart-disabled, no authored entry)", got)
		}
	})

	t.Run("locked contract, chart Enabled:true -> needs dispatch", func(t *testing.T) {
		got := levelVerifyDecision(spec, ls, nil, "", nil, "phase", chartEnabledPhase())
		if got != levelVerifyNeedsDispatch {
			t.Fatalf("levelVerifyDecision() = %v, want levelVerifyNeedsDispatch (chart-enabled)", got)
		}
	})

	t.Run("locked contract, chart disabled, authored Project-scope entry -> needs dispatch (authored outranks chart)", func(t *testing.T) {
		project := &tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{
			Verification: tideprojectv1alpha3.VerificationDefaults{
				Phase: &tideprojectv1alpha3.VerificationSpec{GateCommand: "make test-phase-gate"},
			},
		}}
		chartDisabled := VerifyDefaults{Levels: map[string]pkgdispatch.LevelVerifyDefault{"phase": {Enabled: false}}}
		got := levelVerifyDecision(spec, ls, nil, "", project, "phase", chartDisabled)
		if got != levelVerifyNeedsDispatch {
			t.Fatalf("levelVerifyDecision() = %v, want levelVerifyNeedsDispatch (authored entry outranks chart-disabled)", got)
		}
	})
}

// TestLevelVerifyEnvelopeShape unit-tests buildLevelVerifierEnvelopeIn's
// construction shape: Branch populated from the caller-supplied run branch,
// Level stamped from target.Level, and the resolved Commands union ordered
// gate command first (D-01) — matches the plan's required "envelope shape"
// coverage.
func TestLevelVerifyEnvelopeShape(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj", UID: types.UID("11111111-1111-1111-1111-111111111111")},
	}
	target := levelVerifyTarget{
		Obj: &tideprojectv1alpha3.Phase{
			ObjectMeta: metav1.ObjectMeta{Name: "phase-01", Namespace: "default", UID: types.UID("22222222-2222-2222-2222-222222222222")},
		},
		Level: "phase",
		Goal:  "Ship the thing.",
	}
	spec := tideprojectv1alpha3.VerificationSpec{
		Phase:             verificationPhaseLocked,
		GateCommand:       "make test-phase-gate",
		Commands:          []string{"make lint", "make vet"},
		RequiredArtifacts: []string{"docs/OUTCOME.md"},
	}
	deps := PlannerReconcilerDeps{}

	envIn, data, err := buildLevelVerifierEnvelopeIn(deps, project, target, spec, "signed-token", "tide/run-proj-123")
	if err != nil {
		t.Fatalf("buildLevelVerifierEnvelopeIn() error = %v", err)
	}
	if len(data) == 0 {
		t.Fatal("buildLevelVerifierEnvelopeIn() returned empty marshalled JSON")
	}

	if envIn.Branch != "tide/run-proj-123" {
		t.Errorf("envIn.Branch = %q, want %q (D-07 point 4: the run branch — Task's own verifier never sets this)", envIn.Branch, "tide/run-proj-123")
	}
	if envIn.Level != "phase" {
		t.Errorf("envIn.Level = %q, want %q", envIn.Level, "phase")
	}
	if envIn.Role != "verifier" {
		t.Errorf("envIn.Role = %q, want %q", envIn.Role, "verifier")
	}
	// Phase 54 D-01/D-07: the verifier envelope now carries the REAL
	// resolved provider entity (resolveVerifierVendor), never the
	// "langgraph" framework literal — an empty deps/project here falls
	// through resolveVendor's full precedence chain to the compiled
	// "anthropic" default (D-02).
	if envIn.Provider.Vendor != "anthropic" {
		t.Errorf("envIn.Provider.Vendor = %q, want %q (the verifier is a logically independent process, TASK-04)", envIn.Provider.Vendor, "anthropic")
	}
	if envIn.Verify == nil {
		t.Fatal("envIn.Verify is nil")
	}
	wantCommands := []string{"make test-phase-gate", "make lint", "make vet"}
	if len(envIn.Verify.Commands) != len(wantCommands) {
		t.Fatalf("envIn.Verify.Commands = %v, want %v", envIn.Verify.Commands, wantCommands)
	}
	for i, want := range wantCommands {
		if envIn.Verify.Commands[i] != want {
			t.Errorf("envIn.Verify.Commands[%d] = %q, want %q (D-01: gate command first, guaranteed executed)", i, envIn.Verify.Commands[i], want)
		}
	}
	if envIn.Verify.GateCommand != spec.GateCommand {
		t.Errorf("envIn.Verify.GateCommand = %q, want %q", envIn.Verify.GateCommand, spec.GateCommand)
	}
	if envIn.Prompt == "" {
		t.Error("envIn.Prompt is empty — the level verifier template did not render")
	}
}

// TestLevelVerifyEnvelopeShape_LevelGoalRendersIntoPrompt proves target.Goal
// reaches the rendered prompt via levelVerifierRenderData.LevelGoal
// (phase_verifier.tmpl's {{.LevelGoal}} placeholder, D-09).
func TestLevelVerifyEnvelopeShape_LevelGoalRendersIntoPrompt(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj", UID: types.UID("11111111-1111-1111-1111-111111111111")},
	}
	const goal = "Ship v1.0.9 Slack Tide's per-level LoopPolicy parameterization."
	target := levelVerifyTarget{
		Obj: &tideprojectv1alpha3.Milestone{
			ObjectMeta: metav1.ObjectMeta{Name: "milestone-01", Namespace: "default", UID: types.UID("33333333-3333-3333-3333-333333333333")},
		},
		Level: "milestone",
		Goal:  goal,
	}
	spec := tideprojectv1alpha3.VerificationSpec{
		Phase:       verificationPhaseLocked,
		GateCommand: "make test-milestone-gate",
	}
	deps := PlannerReconcilerDeps{}

	envIn, _, err := buildLevelVerifierEnvelopeIn(deps, project, target, spec, "signed-token", "tide/run-proj-123")
	if err != nil {
		t.Fatalf("buildLevelVerifierEnvelopeIn() error = %v", err)
	}
	if !strings.Contains(envIn.Prompt, goal) {
		t.Errorf("rendered prompt does not contain LevelGoal %q", goal)
	}
}

// TestLevelVerifyNoEnvelopeOut proves synthesizeNoLevelVerifyEnvelopeOut
// preserves LoopRunID/AttemptID identity (fixed attempt=1) through a
// degraded/unreadable envelope, mirroring synthesizeNoEnvelopeOut's Task-level
// contract.
func TestLevelVerifyNoEnvelopeOut(t *testing.T) {
	obj := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj", UID: types.UID("44444444-4444-4444-4444-444444444444")},
	}
	out := synthesizeNoLevelVerifyEnvelopeOut(obj, nil)
	if out.TaskUID != string(obj.UID) {
		t.Errorf("out.TaskUID = %q, want %q", out.TaskUID, obj.UID)
	}
	if out.LoopRunID != string(obj.UID) {
		t.Errorf("out.LoopRunID = %q, want %q", out.LoopRunID, obj.UID)
	}
	wantAttemptID := string(obj.UID) + "-1"
	if out.AttemptID != wantAttemptID {
		t.Errorf("out.AttemptID = %q, want %q (attempt fixed at 1)", out.AttemptID, wantAttemptID)
	}
}

// TestLevelVerifyApplyLevelLoopStatus proves applyLevelLoopStatus fixes
// Iteration at 1 (D-07: exactly one attempt ever, never a repair-driven
// counter) and correctly counts high-severity findings.
func TestLevelVerifyApplyLevelLoopStatus(t *testing.T) {
	ls := &tideprojectv1alpha3.LoopStatus{}
	out := pkgdispatch.EnvelopeOut{
		LoopRunID: "run-1",
		Verdict: &pkgdispatch.GateDecision{
			Verdict: pkgdispatch.VerdictBlocked,
			Findings: []pkgdispatch.Finding{
				{Severity: gateCommandFindingSeverity, Dimension: gateCommandFindingDimension},
				{Severity: "advisory"},
			},
		},
	}
	applyLevelLoopStatus(ls, out, tideprojectv1alpha3.ExitEscalated)

	if ls.Iteration != 1 {
		t.Errorf("ls.Iteration = %d, want 1", ls.Iteration)
	}
	if ls.ExitReason != tideprojectv1alpha3.ExitEscalated {
		t.Errorf("ls.ExitReason = %q, want %q", ls.ExitReason, tideprojectv1alpha3.ExitEscalated)
	}
	if ls.LastEvaluation == nil {
		t.Fatal("ls.LastEvaluation is nil")
	}
	if ls.LastEvaluation.FindingsCount != 2 {
		t.Errorf("ls.LastEvaluation.FindingsCount = %d, want 2", ls.LastEvaluation.FindingsCount)
	}
	if ls.LastEvaluation.HighSeverityCount != 1 {
		t.Errorf("ls.LastEvaluation.HighSeverityCount = %d, want 1", ls.LastEvaluation.HighSeverityCount)
	}

	// nil-safety: must not panic.
	applyLevelLoopStatus(nil, out, tideprojectv1alpha3.ExitEscalated)
}

// TestApplyLevelLoopStatus covers the Phase 59 D-08 extraction: the shared
// bare-GateDecision helper (applyGateDecisionLoopStatus) stamps correctly on
// its own, and applyLevelLoopStatus's EnvelopeOut-shaped call site is
// behavior-unchanged after delegating its body to it.
func TestApplyLevelLoopStatus(t *testing.T) {
	decision := &pkgdispatch.GateDecision{
		Verdict: pkgdispatch.VerdictApproved,
		Summary: "clean floor-clearer",
		Findings: []pkgdispatch.Finding{
			{Severity: gateCommandFindingSeverity, Dimension: gateCommandFindingDimension},
			{Severity: "advisory"},
		},
	}
	completedAt := time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)

	t.Run("bare GateDecision stamps Iteration/ParentRunID/ExitReason/LastEvaluation", func(t *testing.T) {
		ls := &tideprojectv1alpha3.LoopStatus{}
		applyGateDecisionLoopStatus(ls, decision, "winner-uid-1", completedAt, tideprojectv1alpha3.ExitApproved)

		if ls.Iteration != 1 {
			t.Errorf("ls.Iteration = %d, want 1", ls.Iteration)
		}
		if ls.ParentRunID != "winner-uid-1" {
			t.Errorf("ls.ParentRunID = %q, want %q", ls.ParentRunID, "winner-uid-1")
		}
		if ls.ExitReason != tideprojectv1alpha3.ExitApproved {
			t.Errorf("ls.ExitReason = %q, want %q", ls.ExitReason, tideprojectv1alpha3.ExitApproved)
		}
		if ls.LastEvaluation == nil {
			t.Fatal("ls.LastEvaluation is nil")
		}
		if ls.LastEvaluation.Decision != string(pkgdispatch.VerdictApproved) {
			t.Errorf("ls.LastEvaluation.Decision = %q, want %q", ls.LastEvaluation.Decision, pkgdispatch.VerdictApproved)
		}
		if ls.LastEvaluation.FindingsCount != 2 {
			t.Errorf("ls.LastEvaluation.FindingsCount = %d, want 2", ls.LastEvaluation.FindingsCount)
		}
		if ls.LastEvaluation.HighSeverityCount != 1 {
			t.Errorf("ls.LastEvaluation.HighSeverityCount = %d, want 1", ls.LastEvaluation.HighSeverityCount)
		}
		if ls.LastEvaluation.CompletedAt == nil || !ls.LastEvaluation.CompletedAt.Time.Equal(completedAt) {
			t.Errorf("ls.LastEvaluation.CompletedAt = %v, want %v", ls.LastEvaluation.CompletedAt, completedAt)
		}
	})

	t.Run("nil decision stamps Iteration/ExitReason only", func(t *testing.T) {
		ls := &tideprojectv1alpha3.LoopStatus{}
		applyGateDecisionLoopStatus(ls, nil, "", time.Time{}, tideprojectv1alpha3.ExitEscalated)
		if ls.Iteration != 1 {
			t.Errorf("ls.Iteration = %d, want 1", ls.Iteration)
		}
		if ls.ExitReason != tideprojectv1alpha3.ExitEscalated {
			t.Errorf("ls.ExitReason = %q, want %q", ls.ExitReason, tideprojectv1alpha3.ExitEscalated)
		}
		if ls.LastEvaluation != nil {
			t.Errorf("ls.LastEvaluation = %v, want nil (no decision to summarize)", ls.LastEvaluation)
		}
	})

	t.Run("nil LoopStatus is a no-op, never panics", func(t *testing.T) {
		applyGateDecisionLoopStatus(nil, decision, "x", completedAt, tideprojectv1alpha3.ExitApproved)
	})

	t.Run("applyLevelLoopStatus (EnvelopeOut path) is behavior-unchanged after the extraction", func(t *testing.T) {
		ls := &tideprojectv1alpha3.LoopStatus{}
		out := pkgdispatch.EnvelopeOut{
			LoopRunID:   "run-1",
			CompletedAt: completedAt,
			Verdict:     decision,
		}
		applyLevelLoopStatus(ls, out, tideprojectv1alpha3.ExitApproved)

		if ls.Iteration != 1 {
			t.Errorf("ls.Iteration = %d, want 1", ls.Iteration)
		}
		if ls.ParentRunID != "run-1" {
			t.Errorf("ls.ParentRunID = %q, want %q", ls.ParentRunID, "run-1")
		}
		if ls.ExitReason != tideprojectv1alpha3.ExitApproved {
			t.Errorf("ls.ExitReason = %q, want %q", ls.ExitReason, tideprojectv1alpha3.ExitApproved)
		}
		if ls.LastEvaluation == nil || ls.LastEvaluation.FindingsCount != 2 || ls.LastEvaluation.HighSeverityCount != 1 {
			t.Fatalf("ls.LastEvaluation = %+v, want FindingsCount=2 HighSeverityCount=1", ls.LastEvaluation)
		}
	})
}

// TestFilterWinnerLoopSubstitution proves the Phase 59 D-08 winner-verdict
// LoopStatus substitution (tidepool.go's stampFilterWinnerLoopStatus): after
// a generate-and-filter round's winning candidate is stamped, the resolved
// seam's (here: a Phase, rung="phase") own LoopStatus records the winner's
// decision/findings/high-severity, and levelVerifyDecision reports
// levelVerifyConverged — the EXISTING maybeRunLevelVerify call site
// self-skips, no second identical dispatch. A re-stamp (idempotent
// re-reconcile) does not change the recorded iteration.
func TestFilterWinnerLoopSubstitution(t *testing.T) {
	s := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "target-phase", Namespace: "default", UID: types.UID("target-phase-uid")},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "host-plan", Namespace: "default", UID: types.UID("host-plan-uid")},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "target-phase"},
	}
	winner := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "winner-sibling", Namespace: "default", UID: types.UID("winner-uid")},
		Spec:       tideprojectv1alpha3.TaskSpec{Rung: "phase", PlanRef: "host-plan"},
	}
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj", Namespace: "default", UID: types.UID("proj-uid")},
	}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(targetPhase, hostPlan, winner, project).
		WithStatusSubresource(targetPhase).
		Build()

	r := &TaskReconciler{Client: c}
	decision := pkgdispatch.GateDecision{
		Verdict: pkgdispatch.VerdictApproved,
		Summary: "clean pick",
		Findings: []pkgdispatch.Finding{
			{Severity: gateCommandFindingSeverity},
			{Severity: "advisory"},
		},
	}

	if err := r.stampFilterWinnerLoopStatus(context.Background(), winner, decision, project); err != nil {
		t.Fatalf("stampFilterWinnerLoopStatus: %v", err)
	}

	var gotPhase tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), client.ObjectKey{Name: "target-phase", Namespace: "default"}, &gotPhase); err != nil {
		t.Fatalf("get target phase: %v", err)
	}
	if gotPhase.Status.LoopStatus.ExitReason != tideprojectv1alpha3.ExitApproved {
		t.Errorf("LoopStatus.ExitReason = %q, want %q", gotPhase.Status.LoopStatus.ExitReason, tideprojectv1alpha3.ExitApproved)
	}
	if gotPhase.Status.LoopStatus.LastEvaluation == nil {
		t.Fatal("LoopStatus.LastEvaluation is nil")
	}
	if gotPhase.Status.LoopStatus.LastEvaluation.Decision != string(pkgdispatch.VerdictApproved) {
		t.Errorf("LastEvaluation.Decision = %q, want APPROVED", gotPhase.Status.LoopStatus.LastEvaluation.Decision)
	}
	if gotPhase.Status.LoopStatus.LastEvaluation.FindingsCount != 2 {
		t.Errorf("LastEvaluation.FindingsCount = %d, want 2", gotPhase.Status.LoopStatus.LastEvaluation.FindingsCount)
	}
	if gotPhase.Status.LoopStatus.LastEvaluation.HighSeverityCount != 1 {
		t.Errorf("LastEvaluation.HighSeverityCount = %d, want 1", gotPhase.Status.LoopStatus.LastEvaluation.HighSeverityCount)
	}

	// The EXISTING level-verify call site self-skips: an APPROVED ExitReason
	// is levelVerifyConverged regardless of whether the level's verify tier
	// is separately enabled (chartEnabledPhase proves this is not merely the
	// off-switch masking the result).
	spec := lockedVerificationSpec()
	got := levelVerifyDecision(spec, &gotPhase.Status.LoopStatus, gotPhase.Status.Conditions, gotPhase.Status.Phase, nil, "phase", chartEnabledPhase())
	if got != levelVerifyConverged {
		t.Fatalf("levelVerifyDecision() = %v, want levelVerifyConverged (D-08 self-skip)", got)
	}

	// Idempotent re-stamp: re-running the SAME substitution does not change
	// the recorded iteration.
	if err := r.stampFilterWinnerLoopStatus(context.Background(), winner, decision, project); err != nil {
		t.Fatalf("stampFilterWinnerLoopStatus (2nd): %v", err)
	}
	var gotPhaseAgain tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), client.ObjectKey{Name: "target-phase", Namespace: "default"}, &gotPhaseAgain); err != nil {
		t.Fatalf("get target phase (2nd): %v", err)
	}
	if gotPhaseAgain.Status.LoopStatus.Iteration != gotPhase.Status.LoopStatus.Iteration {
		t.Errorf("re-stamp changed Iteration: %d -> %d", gotPhase.Status.LoopStatus.Iteration, gotPhaseAgain.Status.LoopStatus.Iteration)
	}
}

// fakeLevelVerifierEnvReader is a minimal podjob.EnvelopeReader stub for
// exercising handleLevelVerifierCompletion's fail-closed unreadable-envelope
// path without a real PVC/PodStatusEnvelopeReader.
type fakeLevelVerifierEnvReader struct {
	err error
	out pkgdispatch.EnvelopeOut
}

func (f *fakeLevelVerifierEnvReader) ReadOut(_ context.Context, _, _ string) (pkgdispatch.EnvelopeOut, error) {
	return f.out, f.err
}

// newLevelVerifyFakeClient builds a fake client with the TIDE + batch
// schemes registered and status-subresource tracking enabled for Phase and
// Project (mirrors newFakeClientForController, dispatch_helpers_test.go,
// extended with WithStatusSubresource so the level-verify machinery's
// Status().Patch calls round-trip through the fake tracker).
func newLevelVerifyFakeClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	s := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme tide: %v", err)
	}
	if err := batchv1.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme batchv1: %v", err)
	}
	return fake.NewClientBuilder().
		WithScheme(s).
		WithObjects(objs...).
		WithStatusSubresource(&tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Project{}).
		Build()
}

// TestLevelVerifyMaybeRun_NeedsDispatch_NoVerifierImage drives
// maybeRunLevelVerify's levelVerifyNeedsDispatch branch end-to-end (real
// fake-client Status().Patch through patchLevelStatus, then
// dispatchLevelVerifier's LO-01 empty-VerifierImage skip) — proving the
// Verifying transition lands even when no verifier Job gets created.
func TestLevelVerifyMaybeRun_NeedsDispatch_NoVerifierImage(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj", Namespace: "default", UID: types.UID("11111111-1111-1111-1111-111111111111")},
		Spec: tideprojectv1alpha3.ProjectSpec{
			Verification: tideprojectv1alpha3.VerificationDefaults{
				Phase: &tideprojectv1alpha3.VerificationSpec{
					Phase:       verificationPhaseLocked,
					GateCommand: "make test-phase-gate",
				},
			},
		},
	}
	phaseObj := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "phase-01", Namespace: "default", UID: types.UID("22222222-2222-2222-2222-222222222222")},
	}
	c := newLevelVerifyFakeClient(t, project, phaseObj)
	target := levelVerifyTarget{
		Obj:        phaseObj,
		Conditions: &phaseObj.Status.Conditions,
		PhasePtr:   &phaseObj.Status.Phase,
		LoopStatus: &phaseObj.Status.LoopStatus,
		Level:      "phase",
		Goal:       "Ship the thing.",
	}
	deps := PlannerReconcilerDeps{} // VerifierImage empty: LO-01 skip

	handled, _, err := maybeRunLevelVerify(context.Background(), c, nil, deps, project, target)
	if err != nil {
		t.Fatalf("maybeRunLevelVerify() error = %v", err)
	}
	if !handled {
		t.Error("maybeRunLevelVerify() handled = false, want true (active contract, not yet concluded)")
	}
	if phaseObj.Status.Phase != tideprojectv1alpha3.LevelPhaseVerifying {
		t.Errorf("phaseObj.Status.Phase = %q, want %q", phaseObj.Status.Phase, tideprojectv1alpha3.LevelPhaseVerifying)
	}
}

// TestLevelVerifyMaybeRun_AlreadyVerifying_UnreadableEnvelope drives
// maybeRunLevelVerify's levelVerifyAlreadyVerifying branch through a
// pre-existing terminal verifier Job into handleLevelVerifierCompletion's
// fail-closed unreadable-envelope path, which routes through
// exhaustLevelVerify -> exhaustVerifyLoop -> settleLevelVerifierSpend and
// emitLevelEvaluatorSpan — the end-to-end escalate leg (no OnExhaustion
// authored, so the resolver defaults phase/milestone/project to
// requireApproval per ResolveLoopPolicy's own doc; this fixture proves the
// AwaitingApproval park path since GateCommand has no OnExhaustion override).
func TestLevelVerifyMaybeRun_AlreadyVerifying_UnreadableEnvelope(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj", Namespace: "default", UID: types.UID("11111111-1111-1111-1111-111111111111")},
		Spec: tideprojectv1alpha3.ProjectSpec{
			Verification: tideprojectv1alpha3.VerificationDefaults{
				Phase: &tideprojectv1alpha3.VerificationSpec{
					Phase:       verificationPhaseLocked,
					GateCommand: "make test-phase-gate",
				},
			},
		},
	}
	phaseObj := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "phase-01", Namespace: "default", UID: types.UID("22222222-2222-2222-2222-222222222222")},
		Status: tideprojectv1alpha3.PhaseStatus{
			Phase: tideprojectv1alpha3.LevelPhaseVerifying,
		},
	}
	terminalJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "tide-verifier-phase-22222222-2222-2222-2222-222222222222-1",
			Namespace: "default",
		},
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}},
		},
	}
	c := newLevelVerifyFakeClient(t, project, phaseObj, terminalJob)
	target := levelVerifyTarget{
		Obj:        phaseObj,
		Conditions: &phaseObj.Status.Conditions,
		PhasePtr:   &phaseObj.Status.Phase,
		LoopStatus: &phaseObj.Status.LoopStatus,
		Level:      "phase",
	}
	deps := PlannerReconcilerDeps{
		EnvReader: &fakeLevelVerifierEnvReader{err: context.DeadlineExceeded},
	}

	handled, _, err := maybeRunLevelVerify(context.Background(), c, nil, deps, project, target)
	if err == nil || !handled || phaseObj.Status.Phase != tideprojectv1alpha3.LevelPhaseVerifying || project.Status.Budget.UnknownCostDispatches != 0 {
		t.Fatalf("transport failure must retain Verifying without charge: handled=%v err=%v", handled, err)
	}
	deps.EnvReader = &fakeLevelVerifierEnvReader{err: fmt.Errorf("fixture receipt absent")}
	handled, _, err = maybeRunLevelVerify(context.Background(), c, nil, deps, project, target)
	if err != nil {
		t.Fatalf("maybeRunLevelVerify() error = %v", err)
	}
	if !handled {
		t.Error("maybeRunLevelVerify() handled = false, want true (terminal non-APPROVED verdict)")
	}
	if phaseObj.Status.LoopStatus.ExitReason != tideprojectv1alpha3.ExitEscalated {
		t.Errorf("phaseObj.Status.LoopStatus.ExitReason = %q, want %q", phaseObj.Status.LoopStatus.ExitReason, tideprojectv1alpha3.ExitEscalated)
	}
	// Escalate (default onExhaustion) freezes the level at VerifyHalted;
	// requireApproval would instead park at AwaitingApproval — either way
	// the level must NOT be Succeeded.
	if phaseObj.Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Errorf("phaseObj.Status.Phase = %q, want a non-Succeeded terminal", phaseObj.Status.Phase)
	}
}

// TestLevelVerifyMaybeRun_CapHit_Requeues proves the ESC-04/D-10
// cap-before-reserve ordering: with defaultVerifierConcurrencyCap in-flight
// verifier Jobs already occupying the pool, dispatchLevelVerifier defers via
// a requeue rather than dispatching a third — and that the caller's returned
// ctrl.Result actually carries the RequeueAfter signal (maybeRunLevelVerify's
// res return value is genuinely read by callers, not dead).
func TestLevelVerifyMaybeRun_CapHit_Requeues(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj", Namespace: "default", UID: types.UID("11111111-1111-1111-1111-111111111111")},
		Spec: tideprojectv1alpha3.ProjectSpec{
			Verification: tideprojectv1alpha3.VerificationDefaults{
				Phase: &tideprojectv1alpha3.VerificationSpec{
					Phase:       verificationPhaseLocked,
					GateCommand: "make test-phase-gate",
				},
			},
		},
	}
	phaseObj := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "phase-01", Namespace: "default", UID: types.UID("22222222-2222-2222-2222-222222222222")},
	}
	fillerJobs := make([]client.Object, 0, defaultVerifierConcurrencyCap)
	for i := range defaultVerifierConcurrencyCap {
		fillerJobs = append(fillerJobs, &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "filler-verifier-" + string(rune('a'+i)),
				Namespace: "default",
				Labels: map[string]string{
					"tideproject.k8s/role": "verifier",
					owner.LabelProject:     project.Name,
				},
			},
			// Non-terminal: no JobComplete/JobFailed condition — still in flight.
		})
	}
	c := newLevelVerifyFakeClient(t, append([]client.Object{project, phaseObj}, fillerJobs...)...)
	target := levelVerifyTarget{
		Obj:        phaseObj,
		Conditions: &phaseObj.Status.Conditions,
		PhasePtr:   &phaseObj.Status.Phase,
		LoopStatus: &phaseObj.Status.LoopStatus,
		Level:      "phase",
	}
	deps := PlannerReconcilerDeps{VerifierImage: "verifier:latest"}

	handled, res, err := maybeRunLevelVerify(context.Background(), c, nil, deps, project, target)
	if err != nil {
		t.Fatalf("maybeRunLevelVerify() error = %v", err)
	}
	if !handled {
		t.Error("maybeRunLevelVerify() handled = false, want true")
	}
	if res.RequeueAfter != 10*time.Second {
		t.Errorf("res.RequeueAfter = %v, want 10s (ESC-04 cap-hit deferred dispatch)", res.RequeueAfter)
	}
}

// The defect this closes, asserted at the seam that caused the damage: a
// Project whose level-verify escalated must not be stamped Complete. Complete
// fast-paths into reconcileBoundaryPush, so laundering the verdict here
// publishes a BLOCKED run branch to the operator's real repository — the exact
// outcome checkProjectComplete's own comment ("an unverified outcome must not
// publish") exists to prevent. checkVerifyHalt gates dispatch only; nothing on
// this path consults it.
func TestBlockedProjectVerifyNeverReachesComplete(t *testing.T) {
	for _, tc := range []struct {
		name         string
		exitReason   tideprojectv1alpha3.ExitReason
		resolved     bool
		wantComplete bool
	}{
		{name: "escalated_holds", exitReason: tideprojectv1alpha3.ExitEscalated, wantComplete: false},
		{name: "approved_completes", exitReason: tideprojectv1alpha3.ExitApproved, wantComplete: true},
		{name: "escalated_then_resolved_completes", exitReason: tideprojectv1alpha3.ExitEscalated, resolved: true, wantComplete: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := lockedVerificationSpec()
			ls := &tideprojectv1alpha3.LoopStatus{ExitReason: tc.exitReason}
			var conds []metav1.Condition
			if tc.resolved {
				conds = []metav1.Condition{{
					Type:   tideprojectv1alpha3.ConditionWaveOrLevelPaused,
					Status: metav1.ConditionFalse,
					Reason: tideprojectv1alpha3.ReasonResumedByUser,
				}}
			}
			got := levelVerifyDecision(spec, ls, conds, tideprojectv1alpha3.LevelPhaseVerifyHalted, nil,
				"project", VerifyDefaults{Levels: map[string]pkgdispatch.LevelVerifyDefault{"project": {Enabled: true}}})
			// converged is precisely the value that lets checkProjectComplete
			// fall through and patch PhaseComplete.
			completes := got == levelVerifyConverged
			if completes != tc.wantComplete {
				t.Errorf("decision = %v (proceeds-to-Complete=%v), want proceeds-to-Complete=%v", got, completes, tc.wantComplete)
			}
		})
	}
}

// A persisted terminal verdict must repair an interrupted cross-object halt write
// even when existing children take the planner's idempotency exit.
func TestVerifyHaltInterruptedProjectWrite(t *testing.T) {
	for _, level := range []string{"phase", "milestone", "plan", "project"} {
		t.Run(level, func(t *testing.T) {
			ctx := context.Background()
			project := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "fixture", UID: "project-uid"}}
			ms := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "milestone", Namespace: "fixture"}, Spec: tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name}}
			ph := &tideprojectv1alpha3.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: "fixture"}, Spec: tideprojectv1alpha3.PhaseSpec{MilestoneRef: ms.Name}}
			plan := &tideprojectv1alpha3.Plan{ObjectMeta: metav1.ObjectMeta{Name: "plan", Namespace: "fixture"}, Spec: tideprojectv1alpha3.PlanSpec{PhaseRef: ph.Name}}
			scheme := runtime.NewScheme()
			if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			if err := batchv1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, ms, ph, plan).WithStatusSubresource(project, ms, ph, plan).Build()
			var obj client.Object
			var conditions *[]metav1.Condition
			var phase *string
			var loop *tideprojectv1alpha3.LoopStatus
			var reconcile func(client.Client) error
			switch level {
			case "phase":
				obj, conditions, phase, loop = ph, &ph.Status.Conditions, &ph.Status.Phase, &ph.Status.LoopStatus
				reconcile = func(c client.Client) error {
					r := &PhaseReconciler{Client: c, Scheme: scheme}
					_, err := r.reconcilePlannerDispatch(ctx, ph)
					return err
				}
			case "milestone":
				obj, conditions, phase, loop = ms, &ms.Status.Conditions, &ms.Status.Phase, &ms.Status.LoopStatus
				reconcile = func(c client.Client) error {
					r := &MilestoneReconciler{Client: c, Scheme: scheme}
					_, err := r.reconcilePlannerDispatch(ctx, ms)
					return err
				}
			case "plan":
				obj, conditions, phase, loop = plan, &plan.Status.Conditions, &plan.Status.Phase, &plan.Status.LoopStatus
				reconcile = func(c client.Client) error {
					r := &PlanReconciler{Client: c, Scheme: scheme}
					_, _, err := r.reconcilePlannerDispatch(ctx, plan)
					return err
				}
			case "project":
				obj, conditions, phase, loop = project, &project.Status.Conditions, &project.Status.Phase, &project.Status.LoopStatus
				reconcile = func(c client.Client) error {
					r := &ProjectReconciler{Client: c, Scheme: scheme}
					_, err := r.reconcilePhase3Lifecycle(ctx, project)
					return err
				}
			}
			injected := 0
			c := interceptor.NewClient(base, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				if p, ok := obj.(*tideprojectv1alpha3.Project); ok && checkVerifyHalt(p) && injected < 2 {
					injected++
					return fmt.Errorf("injected Project halt write failure")
				}
				return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
			}})
			completedAt := time.Now().Add(-time.Minute)
			_, haltErr := exhaustVerifyLoop(ctx, c, project, obj, conditions, phase, level, tideprojectv1alpha3.LoopPolicy{}, completedAt, "blocked fixture", func(string) {
				loop.ExitReason = tideprojectv1alpha3.ExitEscalated
				loop.LastEvaluation = &tideprojectv1alpha3.EvaluationSummary{CompletedAt: &metav1.Time{Time: completedAt}}
			})
			if haltErr == nil {
				t.Fatal("initial hold write failure must request workqueue retry")
			}
			if injected != 1 {
				t.Fatal("fault injection did not execute")
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if checkVerifyHalt(project) {
				t.Fatal("fixture must lose the Project hold")
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
				t.Fatal(err)
			}
			if err := reconcile(c); err == nil {
				t.Fatal("recovery write failure must request workqueue retry")
			}
			if injected != 2 {
				t.Fatal("recovery did not attempt the Project hold write")
			}
			for range 3 {
				if err := base.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
					t.Fatal(err)
				}
				if *phase != tideprojectv1alpha3.LevelPhaseVerifyHalted {
					t.Fatalf("lost terminal verdict: %s", *phase)
				}
				if err := reconcile(base); err != nil {
					t.Fatal(err)
				}
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if !checkVerifyHalt(project) {
				t.Fatal("terminal level never repaired interrupted Project hold")
			}
			for _, dispatchLevel := range []string{"project", "milestone", "phase", "plan", "task"} {
				if held, _ := checkDispatchHolds(ctx, project, dispatchLevel, "new-work"); !held {
					t.Errorf("%s dispatch escaped hold", dispatchLevel)
				}
			}
			// Emulate the CLI's Project-clear-before-level-reset interruption. A stale
			// terminal level must not undo the durable operator resume fence.
			project.Annotations = map[string]string{tideprojectv1alpha3.AnnotationVerifyResumedAt: time.Now().UTC().Format(time.RFC3339)}
			if err := base.Update(ctx, project); err != nil {
				t.Fatal(err)
			}
			project.Status.Conditions = nil
			if err := base.Status().Update(ctx, project); err != nil {
				t.Fatal(err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
				t.Fatal(err)
			}
			if err := reconcile(base); err != nil {
				t.Fatal(err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if checkVerifyHalt(project) {
				t.Fatal("stale verdict undid operator resume")
			}
		})
	}
}
