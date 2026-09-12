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
	"fmt"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// Exercise the actual completion handlers, including the status transitions
// that normally make a subsequent reconcile stop reading a completed Job.
func TestTaskUsageRecovery(t *testing.T) {
	for _, family := range []string{"executor_success", "executor_failed", "executor_anti_gaming", "verifier_approved", "verifier_blocked", "verifier_approval_required"} {
		for _, fault := range []string{"stale_snapshot", "charge_failed", "charge_response_lost", "terminal_failed", "terminal_response_lost"} {
			t.Run(family+"/"+fault, func(t *testing.T) {
				ctx := context.Background()
				scheme := fakeSchemeWithAll(t)
				project := newRaceProject("usage-project", 3)
				project.UID = "usage-project-uid"
				task := newRaceTask("usage-task-uid", "usage-task")
				task.Labels = map[string]string{"tideproject.k8s/project": project.Name}
				task.Status.Attempt = 1
				task.Status.Phase = tidev1alpha3.LevelPhaseRunning
				if family == "executor_anti_gaming" {
					task.Spec.Verification = tidev1alpha3.VerificationSpec{GateCommand: "true", MaxIterations: 2, Phase: "Locked"}
				}
				verifier := strings.HasPrefix(family, "verifier")
				if verifier {
					task.Status.Phase = tidev1alpha3.LevelPhaseVerifying
					if family == "verifier_approval_required" {
						task.Spec.Verification = tidev1alpha3.VerificationSpec{GateCommand: "true", Phase: "Locked", OnExhaustion: "requireApproval"}
					}
				}
				initialPhase := task.Status.Phase
				base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, task).
					WithStatusSubresource(project, task).Build()
				if err := base.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
					t.Fatal(err)
				}
				stale := task.DeepCopy()
				injected := false
				c := interceptor.NewClient(base, interceptor.Funcs{
					SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
						interrupt := false
						if p, ok := obj.(*tidev1alpha3.Project); ok && p.Status.Budget.CostSpentCents == 10 && strings.HasPrefix(fault, "charge_") {
							interrupt = true
						}
						if v, ok := obj.(*tidev1alpha3.Task); ok && v.Status.Phase != initialPhase && strings.HasPrefix(fault, "terminal_") {
							interrupt = true
						}
						if interrupt && !injected {
							injected = true
							if strings.HasSuffix(fault, "response_lost") {
								if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
									return err
								}
							}
							return fmt.Errorf("fixture interrupted %s", fault)
						}
						return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
					},
				})
				out := pkgdispatch.EnvelopeOut{TaskUID: string(task.UID), Result: "success", CompletedAt: time.Now(),
					Usage: pkgdispatch.Usage{InputTokens: 8, OutputTokens: 2, EstimatedCostCents: 10, CostUnknown: true}}
				if family == "executor_failed" {
					out.ExitCode = 1
				}
				if family == "executor_anti_gaming" {
					out.RunEvidence = &pkgdispatch.RunEvidence{ChangedFiles: []pkgdispatch.ChangedFile{{Path: "internal/eval/scorer.go", Status: "M"}}}
				}
				if verifier {
					out.Verdict = &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved}
					if family == "verifier_blocked" || family == "verifier_approval_required" {
						out.Verdict.Verdict = pkgdispatch.VerdictBlocked
					}
				}
				reader := newMapEnvReader()
				reader.SetOut(string(task.UID), out)
				deps := newRaceReconcilerDeps()
				deps.EnvReader = reader
				deps.VerifyDefaults.Levels = map[string]pkgdispatch.LevelVerifyDefault{"task": {Enabled: true}}
				deps.Reservations = budget.NewReservationStore()
				deps.Reservations.Reserve(string(task.UID), 20)
				r := &TaskReconciler{Client: c, Scheme: scheme, Deps: deps}
				complete := func(v *tidev1alpha3.Task) error {
					if verifier {
						_, err := r.handleVerifierCompletion(ctx, v, project, nil)
						return err
					}
					_, err := r.handleJobCompletion(ctx, v, project, nil)
					return err
				}
				err := complete(task)
				if fault == "stale_snapshot" {
					if err != nil {
						t.Fatal(err)
					}
				} else if err == nil || !injected {
					t.Errorf("interruption must be returned: injected=%v err=%v", injected, err)
				}
				fresh := &tidev1alpha3.Task{}
				if err := base.Get(ctx, client.ObjectKeyFromObject(task), fresh); err != nil {
					t.Fatal(err)
				}
				if strings.HasPrefix(fault, "charge_") {
					if fresh.Status.Phase != initialPhase || deps.Reservations.ReservedFor(string(task.UID)) != 20 {
						t.Errorf("unsettled completion escaped: phase=%s reserved=%d", fresh.Status.Phase, deps.Reservations.ReservedFor(string(task.UID)))
					}
				}
				if fault != "stale_snapshot" {
					stale = fresh
				}
				if err := complete(stale); err != nil {
					t.Fatal(err)
				}
				if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
					t.Fatal(err)
				}
				if err := base.Get(ctx, client.ObjectKeyFromObject(task), fresh); err != nil {
					t.Fatal(err)
				}
				b := project.Status.Budget
				if b.PendingUsage != nil || b.CostSpentCents != 10 || b.TokensSpent != 10 || b.UnknownCostDispatches != 1 || fresh.Status.LoopStatus.CostCents != 10 {
					t.Errorf("one dispatch must have one Project and leaf debit: budget=%+v leaf=%d", b, fresh.Status.LoopStatus.CostCents)
				}
				if deps.Reservations.TotalReserved() != 0 {
					t.Error("settled completion retained reservation")
				}
				wantPhase := tidev1alpha3.LevelPhaseSucceeded
				switch family {
				case "executor_failed":
					wantPhase = tidev1alpha3.LevelPhaseFailed
				case "executor_anti_gaming", "verifier_blocked":
					wantPhase = tidev1alpha3.LevelPhaseVerifyHalted
				case "verifier_approval_required":
					wantPhase = tidev1alpha3.LevelPhaseAwaitingApproval
				}
				if fresh.Status.Phase != wantPhase {
					t.Errorf("completion did not reach its required outcome: got %s want %s", fresh.Status.Phase, wantPhase)
				}
				if (wantPhase == tidev1alpha3.LevelPhaseVerifyHalted || wantPhase == tidev1alpha3.LevelPhaseAwaitingApproval) && fresh.Status.LoopStatus.ExitReason != tidev1alpha3.ExitEscalated {
					t.Errorf("terminal halt lost its durable loop exit: %+v", fresh.Status.LoopStatus)
				}
				if wantPhase == tidev1alpha3.LevelPhaseVerifyHalted {
					// The normal terminal reconcile must recover a Project halt
					// missed after the Task write committed but its response was lost.
					r.handleVerifyHaltedTerminal(ctx, fresh)
					if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
						t.Fatal(err)
					}
					if !meta.IsStatusConditionTrue(project.Status.Conditions, tidev1alpha3.ConditionVerifyHalt) {
						t.Error("terminal retry did not propagate the Project verification halt")
					}
					// A later explicit resume remains authoritative on subsequent
					// terminal retries; do not turn recovery into a perpetual halt.
					project.Annotations = map[string]string{tidev1alpha3.AnnotationVerifyResumedAt: out.CompletedAt.Add(time.Minute).UTC().Format(time.RFC3339)}
					if err := base.Update(ctx, project); err != nil {
						t.Fatal(err)
					}
					meta.RemoveStatusCondition(&project.Status.Conditions, tidev1alpha3.ConditionVerifyHalt)
					if err := base.Status().Update(ctx, project); err != nil {
						t.Fatal(err)
					}
					r.handleVerifyHaltedTerminal(ctx, fresh)
					if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
						t.Fatal(err)
					}
					if meta.IsStatusConditionTrue(project.Status.Conditions, tidev1alpha3.ConditionVerifyHalt) {
						t.Error("terminal recovery undid a later operator resume")
					}
				}
			})
		}
	}
}

func TestTaskUsageVerifierRepairHandoff(t *testing.T) {
	ctx := context.Background()
	scheme := fakeSchemeWithAll(t)
	project := newRaceProject("handoff-project", 3)
	project.UID = "handoff-project-uid"
	task := newRaceTask("handoff-task-uid", "handoff-task")
	task.Status.Attempt = 1
	task.Status.Phase = tidev1alpha3.LevelPhaseRunning
	task.Spec.Verification = tidev1alpha3.VerificationSpec{GateCommand: "true", MaxIterations: 2, Phase: "Locked"}
	base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, task).WithStatusSubresource(project, task).Build()
	if err := base.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	staleExecutor := task.DeepCopy()
	denyVerifierCharge := true
	c := interceptor.NewClient(base, interceptor.Funcs{
		SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			if p, ok := obj.(*tidev1alpha3.Project); ok && p.Status.Budget.CostSpentCents == 14 && denyVerifierCharge {
				return fmt.Errorf("fixture verifier settlement unavailable")
			}
			return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
		},
		Create: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if job, ok := obj.(*batchv1.Job); ok && job.Name == "tide-task-handoff-task-uid-2" {
				p := &tidev1alpha3.Project{}
				v := &tidev1alpha3.Task{}
				if err := cl.Get(ctx, client.ObjectKeyFromObject(project), p); err != nil {
					return err
				}
				if err := cl.Get(ctx, client.ObjectKeyFromObject(task), v); err != nil {
					return err
				}
				if p.Status.Budget.CostSpentCents != 14 || p.Status.Budget.PendingUsage != nil || v.Status.LoopStatus.CostCents != 14 {
					t.Error("repair Job admitted before both usage acknowledgements")
				}
			}
			return cl.Create(ctx, obj, opts...)
		},
	})
	reader := newMapEnvReader()
	reader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{TaskUID: string(task.UID), Result: "success", Usage: pkgdispatch.Usage{EstimatedCostCents: 10}})
	deps := newRaceReconcilerDeps()
	deps.EnvReader = reader
	deps.VerifierImage = "tide-verifier:test"
	deps.HelmProviderDefaults.Image = "tide-executor:test"
	deps.VerifyDefaults.Levels = map[string]pkgdispatch.LevelVerifyDefault{"task": {Enabled: true}}
	deps.Reservations = budget.NewReservationStore()
	deps.ReserveEstimateCents = 20
	deps.Reservations.Reserve(string(task.UID), 20)
	r := &TaskReconciler{Client: c, Scheme: scheme, Deps: deps}
	if _, err := r.handleJobCompletion(ctx, task, project, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.handleJobCompletion(ctx, staleExecutor, project, nil); err != nil {
		t.Fatal(err)
	}
	if task.Status.Phase != tidev1alpha3.LevelPhaseVerifying || project.Status.Budget.CostSpentCents != 10 || deps.Reservations.TotalReserved() != 20 {
		t.Fatalf("stale executor changed verifier handoff: phase=%s cost=%d reserved=%d", task.Status.Phase, project.Status.Budget.CostSpentCents, deps.Reservations.TotalReserved())
	}
	verifierJob := &batchv1.Job{}
	if err := base.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: "tide-verifier-task-handoff-task-uid-1"}, verifierJob); err != nil {
		t.Fatal(err)
	}
	verifierJob.UID = "handoff-verifier-job"
	verifierJob.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
	if err := base.Update(ctx, verifierJob); err != nil {
		t.Fatal(err)
	}
	verifierJob.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
	if err := base.Status().Update(ctx, verifierJob); err != nil {
		t.Fatal(err)
	}
	staleVerifier := task.DeepCopy()
	reader.SetOut(string(task.UID), pkgdispatch.EnvelopeOut{TaskUID: string(task.UID), Usage: pkgdispatch.Usage{EstimatedCostCents: 4},
		Verdict: &pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictRepairable}})
	if _, err := r.handleVerifierCompletion(ctx, task, project, nil); err == nil {
		t.Fatal("failed verifier settlement did not stop repair")
	}
	var jobs batchv1.JobList
	if err := base.List(ctx, &jobs); err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) != 1 || deps.Reservations.TotalReserved() != 20 {
		t.Fatal("unsettled verifier admitted a repair or released its reservation")
	}
	denyVerifierCharge = false
	if err := base.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	if _, err := r.handleVerifierCompletion(ctx, task, project, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.handleVerifierCompletion(ctx, staleVerifier, project, nil); err == nil {
		t.Fatal("earlier verifier accepted after the repair attempt advanced")
	}
	if err := base.List(ctx, &jobs); err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) != 2 || task.Status.Attempt != 2 || task.Status.Phase != tidev1alpha3.LevelPhaseRunning || deps.Reservations.TotalReserved() != 20 {
		t.Fatalf("repair handoff lost: jobs=%d attempt=%d phase=%s reserved=%d", len(jobs.Items), task.Status.Attempt, task.Status.Phase, deps.Reservations.TotalReserved())
	}
}
