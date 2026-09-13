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

package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestHigherVerifierMissingReceiptIdentity(t *testing.T) {
	for _, fault := range []string{"none", "replaced", "wrong_source", "wrong_project", "nonterminal", "api_unavailable", "transport"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			p := &tide.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "fixture", UID: "project-uid"}}
			source := &tide.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: p.Namespace, UID: "phase-uid"}}
			job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "tide-verifier-phase-phase-uid-1", Namespace: p.Namespace, UID: "job-uid",
				Labels: map[string]string{"tideproject.k8s/task-uid": string(source.UID), "tideproject.k8s/project-uid": string(p.UID), "tideproject.k8s/estimated-cost": "25"}},
				Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}}}
			original := job.DeepCopy()
			original.Labels["tideproject.k8s/estimated-cost"] = "999" // stale input must not supply the debit
			switch fault {
			case "replaced":
				job.UID = "replacement"
			case "wrong_source":
				job.Labels["tideproject.k8s/task-uid"] = "other-source"
			case "wrong_project":
				job.Labels["tideproject.k8s/project-uid"] = "other-project"
			case "nonterminal":
				job.Status.Conditions = nil
			}
			base := newLevelVerifyFakeClient(t, p, source, job).(client.WithWatch)
			gets := 0
			reader := interceptor.NewClient(base, interceptor.Funcs{Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				gets++
				if fault == "api_unavailable" {
					return fmt.Errorf("fixture API unavailable")
				}
				return cl.Get(ctx, key, obj, opts...)
			}})
			env := newMapEnvReader()
			env.SetErr(string(source.UID), fmt.Errorf("fixture receipt absent"))
			if fault == "transport" {
				env.SetErr(string(source.UID), context.DeadlineExceeded)
			}
			out, receiptErr, err := readHigherVerifierCompletion(ctx, base, PlannerReconcilerDeps{EnvReader: env, CompletionReader: reader}, p, source, original)
			if receiptErr == nil {
				t.Fatal("missing receipt was not preserved")
			}
			if fault == "none" {
				if err != nil || !out.Usage.CostUnknown || out.Usage.EstimatedCostCents != 25 || gets != 1 {
					t.Fatalf("wrong missing debit: usage=%+v gets=%d err=%v", out.Usage, gets, err)
				}
			} else if err == nil {
				t.Fatal("unproven completion was consumed")
			}
			if fault == "transport" && gets != 0 {
				t.Fatal("transport failure treated as missing usage")
			}
		})
	}
}

// TestHigherVerifierBoundReceiptGone covers the bound-reader arm of the
// 2026-09-12 ascent-wedge class one seam over: a level verifier whose
// original Job is authoritatively gone (nil after TTL-GC, or deleted per the
// uncached reader) must degrade to the synthesized unknown-debit envelope —
// (rErr non-nil, readErr nil) so the caller settles and exhausts fail-closed
// — never surface a retryable error that wedges the Verifying level forever.
// The stale cached Job's estimated-cost label must not supply the debit.
func TestHigherVerifierBoundReceiptGone(t *testing.T) {
	for _, fault := range []string{"nil_job", "deleted_job"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			p := &tide.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "fixture", UID: "project-uid"}}
			source := &tide.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: p.Namespace, UID: "phase-uid"}}
			original := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: podjob.VerifierJobName("phase", string(source.UID), 1), Namespace: p.Namespace, UID: "job-uid",
				Labels: map[string]string{"tideproject.k8s/task-uid": string(source.UID), "tideproject.k8s/project-uid": string(p.UID), "tideproject.k8s/role": "verifier", "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "999"}},
				Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}}}
			job := original
			if fault == "nil_job" {
				job = nil
			}
			c := newLevelVerifyFakeClient(t, p, source) // the Job is gone from the API either way
			deps := PlannerReconcilerDeps{EnvReader: &podjob.PodStatusEnvelopeReader{Client: c}, CompletionReader: c}

			out, rErr, readErr := readHigherVerifierCompletion(ctx, c, deps, p, source, job)
			if rErr == nil {
				t.Fatal("missing receipt was not preserved")
			}
			if readErr != nil {
				t.Fatalf("authoritative Job absence must degrade, not retry forever: %v", readErr)
			}
			if !out.Usage.CostUnknown || out.Usage.EstimatedCostCents != 0 {
				t.Fatalf("stale cached Job must not supply the debit: %+v", out.Usage)
			}
		})
	}
}

// Exercise the shipped completion handlers, including their terminal writes.
// A failed charge must leave the current attempt retryable and reserved. An
// acknowledged charge releases its reservation even if outcome writes fail;
// uncertain committed writes must never charge twice.
func TestHigherVerifierSettlementOrdering(t *testing.T) {
	for _, level := range []string{"plan", "phase", "milestone", "project"} {
		for _, verdict := range []dispatch.Verdict{dispatch.VerdictApproved, dispatch.VerdictBlocked, dispatch.VerdictRepairable, dispatch.Verdict("MISSING")} {
			for _, fault := range []string{"stale", "tally_failed", "tally_response_lost", "ack_failed", "outcome_failed", "outcome_response_lost"} {
				if level == "project" && fault == "ack_failed" {
					continue // Project acknowledgement and tally are one write.
				}
				t.Run(level+"/"+string(verdict)+"/"+fault, func(t *testing.T) {
					ctx := context.Background()
					scheme := runtime.NewScheme()
					if err := tide.AddToScheme(scheme); err != nil {
						t.Fatal(err)
					}
					if err := batchv1.AddToScheme(scheme); err != nil {
						t.Fatal(err)
					}
					p := &tide.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "fixture", UID: "project-uid"}}
					ms := &tide.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "milestone", Namespace: p.Namespace, UID: "milestone-uid"}}
					ph := &tide.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: p.Namespace, UID: "phase-uid"}}
					plan := &tide.Plan{ObjectMeta: metav1.ObjectMeta{Name: "plan", Namespace: p.Namespace, UID: "plan-uid"}}
					p.Status.Phase, ms.Status.Phase, ph.Status.Phase, plan.Status.Phase = "Verifying", "Verifying", "Verifying", "Verifying"
					source := map[string]client.Object{"project": p, "milestone": ms, "phase": ph, "plan": plan}[level]
					base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p, ms, ph, plan).
						WithStatusSubresource(p, ms, ph, plan).
						WithIndex(&tide.Task{}, taskPlanRefIndexKey, func(obj client.Object) []string { return []string{obj.(*tide.Task).Spec.PlanRef} }).Build()
					if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
						t.Fatal(err)
					}
					stale := source.DeepCopyObject().(client.Object)
					injected := false
					c := interceptor.NewClient(base, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
						charge := false
						if project, ok := obj.(*tide.Project); ok {
							charge = project.Status.Budget.CostSpentCents == 10
						}
						ack := obj.GetUID() == source.GetUID() && higherVerifierMarker(obj) != "" && level != "project"
						outcome := obj.GetUID() == source.GetUID() && (higherVerifierPhase(obj) != "Verifying" || (level != "plan" && higherVerifierTarget(obj, level).LoopStatus.ExitReason != ""))
						matches := charge && (fault == "tally_failed" || fault == "tally_response_lost") || ack && fault == "ack_failed" || outcome && (fault == "outcome_failed" || fault == "outcome_response_lost")
						if !injected && matches {
							injected = true
							if fault == "tally_response_lost" || fault == "outcome_response_lost" {
								if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
									return err
								}
							}
							return fmt.Errorf("fixture interrupted %s", fault)
						}
						return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
					}})
					reader := newMapEnvReader()
					reader.SetOut(string(source.GetUID()), dispatch.EnvelopeOut{TaskUID: string(source.GetUID()),
						Usage:   dispatch.Usage{InputTokens: 8, OutputTokens: 2, EstimatedCostCents: 10, CostUnknown: true},
						Verdict: &dispatch.GateDecision{Verdict: verdict}})
					store := budget.NewReservationStore()
					store.Reserve(string(source.GetUID()), 25)
					deps := PlannerReconcilerDeps{EnvReader: reader, Reservations: store}
					job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: podjob.VerifierJobName(level, string(source.GetUID()), 1), Namespace: p.Namespace}}
					if verdict == "MISSING" {
						reader.SetErr(string(source.GetUID()), fmt.Errorf("fixture receipt absent"))
						job.UID = "completed-job-uid"
						job.Labels = map[string]string{"tideproject.k8s/estimated-cost": "10"}
						job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
						if err := base.Create(ctx, job); err != nil {
							t.Fatal(err)
						}
					}
					complete := func(obj client.Object) error {
						if v, ok := obj.(*tide.Plan); ok {
							r := &PlanReconciler{Client: c, Scheme: scheme, Deps: deps}
							_, err := r.handlePlanVerifierCompletion(ctx, v, p, job)
							return err
						}
						target := higherVerifierTarget(obj, level)
						_, _, err := handleLevelVerifierCompletion(ctx, c, deps, p, target, job)
						return err
					}
					err := complete(source)
					if fault == "stale" {
						if err != nil {
							t.Fatal(err)
						}
					} else {
						if !injected || err == nil {
							t.Errorf("failure must retry: injected=%v err=%v", injected, err)
						}
						current := source.DeepCopyObject().(client.Object)
						if err := base.Get(ctx, client.ObjectKeyFromObject(source), current); err != nil {
							t.Fatal(err)
						}
						if fault != "outcome_response_lost" && higherVerifierPhase(current) != "Verifying" {
							t.Errorf("advanced before successful settlement/outcome: %s", higherVerifierPhase(current))
						}
						expectedReservation := int64(25)
						if fault == "outcome_failed" || fault == "outcome_response_lost" {
							expectedReservation = 0
						}
						if got := store.ReservedFor(string(source.GetUID())); got != expectedReservation {
							t.Errorf("reservation must track unacknowledged usage: got=%d want=%d", got, expectedReservation)
						}
						if err := base.Get(ctx, client.ObjectKeyFromObject(source), stale); err != nil {
							t.Fatal(err)
						}
					}
					// Plan repair advances the attempt. Replaying the old Job must
					// be rejected, while every other stale completion is idempotent.
					err = complete(stale)
					if err != nil && (level != "plan" || verdict != dispatch.VerdictRepairable || (fault != "stale" && fault != "outcome_response_lost")) {
						t.Fatal(err)
					}
					if err := base.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
						t.Fatal(err)
					}
					expectedTokens := int64(10)
					if verdict == "MISSING" {
						expectedTokens = 0
					}
					if b := p.Status.Budget; b.CostSpentCents != 10 || b.TokensSpent != expectedTokens || b.UnknownCostDispatches != 1 || b.PendingUsage != nil {
						t.Errorf("expected one settled dispatch, got %+v", b)
					}
					if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
						t.Fatal(err)
					}
					if higherVerifierMarker(source) != job.Name {
						t.Errorf("missing durable verifier acknowledgement: %q", higherVerifierMarker(source))
					}
				})
			}
		}
	}
}

func higherVerifierMarker(obj client.Object) string {
	data, _ := json.Marshal(obj)
	var record struct {
		Status struct {
			VerifierRolledUpUID string `json:"verifierRolledUpUID"`
		} `json:"status"`
	}
	_ = json.Unmarshal(data, &record)
	return record.Status.VerifierRolledUpUID
}

func higherVerifierPhase(obj client.Object) string {
	if v, ok := obj.(*tide.Plan); ok {
		return v.Status.Phase
	}
	return *higherVerifierTarget(obj, "").PhasePtr
}

func higherVerifierTarget(obj client.Object, level string) levelVerifyTarget {
	target := levelVerifyTarget{Obj: obj, Level: level}
	switch v := obj.(type) {
	case *tide.Project:
		target.Conditions, target.PhasePtr, target.LoopStatus = &v.Status.Conditions, &v.Status.Phase, &v.Status.LoopStatus
	case *tide.Milestone:
		target.Conditions, target.PhasePtr, target.LoopStatus = &v.Status.Conditions, &v.Status.Phase, &v.Status.LoopStatus
	case *tide.Phase:
		target.Conditions, target.PhasePtr, target.LoopStatus = &v.Status.Conditions, &v.Status.Phase, &v.Status.LoopStatus
	}
	return target
}

// A crash between the exhaustion phase write and a separate ConditionFailed/
// LoopStatus write would persist a terminal level with an empty ExitReason —
// unrepairable (terminal phases short-circuit), and on the requireApproval
// leg invisible to planVerifyResolvedByOperator (which requires
// ExitReason==ExitEscalated), recreating the DEFECT-C endless
// approve→re-verify→re-park cycle. The invariant, matching Task haltVerify's
// atomic shape: every status patch that shows a level in a verify-exhaustion
// terminal also shows LoopStatus.ExitReason in the same payload.
func TestExhaustionCommitsExitReasonAtomically(t *testing.T) {
	for _, level := range []string{"milestone", "phase", "plan"} {
		for _, leg := range []string{"escalate", "requireApproval"} {
			t.Run(level+"/"+leg, func(t *testing.T) {
				ctx := context.Background()
				scheme := runtime.NewScheme()
				if err := tide.AddToScheme(scheme); err != nil {
					t.Fatal(err)
				}
				if err := batchv1.AddToScheme(scheme); err != nil {
					t.Fatal(err)
				}
				p := &tide.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "fixture", UID: "project-uid"}}
				ms := &tide.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "milestone", Namespace: p.Namespace, UID: "milestone-uid"}}
				ph := &tide.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: p.Namespace, UID: "phase-uid"}}
				plan := &tide.Plan{ObjectMeta: metav1.ObjectMeta{Name: "plan", Namespace: p.Namespace, UID: "plan-uid"}}
				ms.Status.Phase, ph.Status.Phase, plan.Status.Phase = "Verifying", "Verifying", "Verifying"
				source := map[string]client.Object{"milestone": ms, "phase": ph, "plan": plan}[level]
				base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p, ms, ph, plan).
					WithStatusSubresource(p, ms, ph, plan).
					WithIndex(&tide.Task{}, taskPlanRefIndexKey, func(obj client.Object) []string { return []string{obj.(*tide.Task).Spec.PlanRef} }).Build()
				if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
					t.Fatal(err)
				}
				exitReasonOf := func(obj client.Object) tide.ExitReason {
					if v, ok := obj.(*tide.Plan); ok {
						return v.Status.LoopStatus.ExitReason
					}
					return higherVerifierTarget(obj, level).LoopStatus.ExitReason
				}
				sawTerminal := false
				c := interceptor.NewClient(base, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
					if obj.GetUID() == source.GetUID() {
						if phase := higherVerifierPhase(obj); phase == tide.LevelPhaseVerifyHalted || phase == tide.LevelPhaseAwaitingApproval {
							sawTerminal = true
							if exitReasonOf(obj) == "" {
								t.Errorf("exhaustion patch persists phase %s without ExitReason in the same payload", phase)
							}
						}
					}
					return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
				}})
				reader := newMapEnvReader()
				reader.SetOut(string(source.GetUID()), dispatch.EnvelopeOut{TaskUID: string(source.GetUID()),
					Usage:   dispatch.Usage{EstimatedCostCents: 10},
					Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictBlocked}})
				store := budget.NewReservationStore()
				store.Reserve(string(source.GetUID()), 25)
				deps := PlannerReconcilerDeps{EnvReader: reader, Reservations: store,
					VerifyDefaults: VerifyDefaults{Levels: map[string]dispatch.LevelVerifyDefault{level: {Enabled: true, OnExhaustion: leg}}}}
				job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: podjob.VerifierJobName(level, string(source.GetUID()), 1), Namespace: p.Namespace}}
				if v, ok := source.(*tide.Plan); ok {
					r := &PlanReconciler{Client: c, Scheme: scheme, Deps: deps}
					if _, err := r.handlePlanVerifierCompletion(ctx, v, p, job); err != nil {
						t.Fatal(err)
					}
				} else {
					target := higherVerifierTarget(source, level)
					if _, _, err := handleLevelVerifierCompletion(ctx, c, deps, p, target, job); err != nil {
						t.Fatal(err)
					}
				}
				if !sawTerminal {
					t.Fatal("fixture never reached a verify-exhaustion terminal patch")
				}
				if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
					t.Fatal(err)
				}
				if exitReasonOf(source) == "" {
					t.Error("persisted exhaustion state is missing LoopStatus.ExitReason")
				}
				// Condition precedence, now that both writes share one patch: the
				// caller's specific ConditionFailed reason must still win over the
				// exhaustion state's generic ReasonVerifyExhausted on the SAME
				// condition type. This is exactly what the stamp hook's placement
				// (after the exhaustion condition, before the patch) preserves —
				// move the hook earlier and the caller's reason is silently
				// swallowed, with no other assertion to catch it.
				var conditions []metav1.Condition
				if v, ok := source.(*tide.Plan); ok {
					conditions = v.Status.Conditions
				} else {
					conditions = *higherVerifierTarget(source, level).Conditions
				}
				failed := meta.FindStatusCondition(conditions, tide.ConditionFailed)
				paused := meta.FindStatusCondition(conditions, tide.ConditionWaveOrLevelPaused)
				if leg == "requireApproval" {
					if failed != nil && failed.Status == metav1.ConditionTrue {
						t.Errorf("a parked (not failed) level must not carry Failed=True: %+v", failed)
					}
					if paused == nil || paused.Reason != tide.ReasonVerifyExhausted {
						t.Errorf("park marker = %+v, want WaveOrLevelPaused/%s", paused, tide.ReasonVerifyExhausted)
					}
					return
				}
				wantReason := map[string]string{"milestone": "VerifyBlocked", "phase": "VerifyBlocked", "plan": "PlanCheckExhausted"}[level]
				if failed == nil || failed.Status != metav1.ConditionTrue || failed.Reason != wantReason {
					t.Errorf("Failed condition = %+v, want True/%s (caller reason must outrank %s)",
						failed, wantReason, tide.ReasonVerifyExhausted)
				}
			})
		}
	}
}
