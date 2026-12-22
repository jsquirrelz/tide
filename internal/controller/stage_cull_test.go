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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageCullUnstartedOutcome(t *testing.T) {
	t.Parallel()
	for _, reserved := range []bool{true, false} {
		t.Run(map[bool]string{true: "reserved", false: "prepared"}[reserved], func(t *testing.T) {
			t.Parallel()
			assertUnstartedOutcomeCull(t, reserved)
		})
	}
}

func assertUnstartedOutcomeCull(t *testing.T, reserved bool) {
	t.Helper()
	r, s, p, _ := unstartedSyntheticOutcome(t)
	ctx := context.Background()
	spent := p.Status.Budget.CostSpentCents
	if !reserved {
		r.Deps.Reservations.Release(s.Status.VerificationExecution.ID)
		s.Status.VerificationExecution.Reservation = nil
		if err := r.Status().Update(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	prior := s.Status.VerificationExecution.DeepCopy()
	r.OutcomeNow = func() time.Time { return prior.RequestedAt.Add(time.Second) }
	s.Spec.Cull = &tidev1.StageCull{Target: s.Status.AdmittedRevision.Key, Reason: "withdrawn", RequestedAt: metav1.Now()}
	if err := r.Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
	}
	e := s.Status.VerificationExecution
	if !meta.IsStatusConditionTrue(s.Status.Conditions, tidev1.ConditionCulled) || e.ID != prior.ID || !e.Settled || e.State != stageExecutionFailed || e.SettledCostCents == nil || *e.SettledCostCents != 0 || e.DispatchStartedAt != nil {
		t.Fatal("cull did not settle unstarted outcome before expiry", e.State, e.Settled)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil || p.Status.Budget.PendingUsage != nil || p.Status.Budget.CostSpentCents != spent || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
		t.Fatal("outcome accounting changed", err)
	}
	if !reserved {
		if e.Reservation != nil {
			t.Fatal("cull invented an outcome reservation")
		}
		return
	}
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, s); err != nil {
		t.Fatal(err)
	}
}

func TestStageCullUnstartedTaskCheck(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"unstarted", "unreserved"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			f := newStageTaskCheckCompletionFixture(t, false, mode)
			ctx := context.Background()
			original := f.task.Status.StageCheckExecution.DeepCopy()
			f.r.StageTaskCheckNow = func() time.Time { return original.RequestedAt.Add(time.Second) }
			if original.Reservation != nil {
				f.r.Deps.Reservations.ReserveForProject(f.project, original.ID, original.Reservation.Cents)
			}
			store := stageadmission.AdmissionLeaseStore{Reader: f.api, Writer: f.api}
			lease, err := store.AcquireForCleanup(ctx, f.project, "withdraw-check")
			if err != nil {
				t.Fatal(err)
			}
			err = lease.Run(ctx, func(work context.Context) error {
				denied := errors.New("cull target changed")
				if err := f.r.finishUnstartedStageTaskCheck(work, f.repo, f.task, f.project, lease, func(context.Context) error { return denied }); !errors.Is(err, denied) {
					t.Fatalf("expected cull fence: %v", err)
				}
				return f.r.finishUnstartedStageTaskCheck(work, f.repo, f.task, f.project, lease, lease.Check)
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), f.task); err != nil {
				t.Fatal(err)
			}
			e := f.task.Status.StageCheckExecution
			if e.ID != original.ID || !e.Settled || e.State != stageExecutionFailed || e.DispatchStartedAt != nil || e.SettledCostCents == nil || *e.SettledCostCents != 0 {
				t.Fatal("check receipt was not settled at zero")
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.CostSpentCents != 37 || f.project.Status.Budget.PendingUsage != nil || f.r.Deps.Reservations.TotalReservedForProject(f.project) != 0 {
				t.Fatal("check accounting changed", err)
			}
			if e.Reservation != nil {
				if err := readStageTaskCheckSettlement(ctx, f.repo, f.task); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// Exercise the planner settlement boundary independently of subtree
// selection. The CLI and API tests cover the selected membership.
func TestStageCullUnstartedPlanner(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"reserved", "prepared", "changed request"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, p, s := missingPlannerArchiveFixture(t)
			ctx := context.Background()
			e := s.Status.PlannerExecution
			e.DispatchStartedAt = nil
			if mode == "prepared" {
				e.Reservation = nil
				r.Deps.Reservations.Release(e.ID)
				delete(p.Annotations, budget.StageBypassClaimAnnotation)
				if err := r.Update(ctx, p); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Status().Update(ctx, s); err != nil {
				t.Fatal(err)
			}
			repo, err := r.stageRepository(s)
			if err != nil {
				t.Fatal(err)
			}
			parent := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "withdrawn", Namespace: s.Namespace, UID: "withdrawn-uid"}, Spec: tidev1.StageSpec{ProjectRef: s.Spec.ProjectRef, Cull: &tidev1.StageCull{Reason: "withdrawn", RequestedAt: metav1.Now()}}}
			if err := r.Create(ctx, parent); err != nil {
				t.Fatal(err)
			}
			lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).AcquireForCleanup(ctx, p, "withdraw-planner")
			if err != nil {
				t.Fatal(err)
			}
			b := stageCullBatch{project: p, scope: parent, lease: lease, repo: repo}
			if mode == "changed request" {
				parent.ResourceVersion = "superseded"
			}
			err = lease.Run(ctx, func(work context.Context) error {
				return r.finishUnstartedPlanner(work, &b, s)
			})
			if mode == "changed request" {
				if err == nil || r.Deps.Reservations.TotalReservedForProject(p) != 250 {
					t.Fatal("changed request released planner", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			current := s.Status.PlannerExecution
			if current.ID != e.ID || !current.Settled || current.State != stageExecutionFailed || current.DispatchStartedAt != nil || current.SettledCostCents == nil || *current.SettledCostCents != 0 {
				t.Fatal("planner receipt was not settled at zero")
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil || p.Status.Budget.CostSpentCents != 0 || p.Status.Budget.PendingUsage != nil || p.Annotations[budget.StageBypassClaimAnnotation] != "" || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
				t.Fatal("planner accounting or bypass claim changed", err)
			}
			if mode == "reserved" {
				if _, _, err := stageadmission.ReadPlannerExecutionSettlement(ctx, repo, s); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// The terminal Job and its receipt both remain, so recovery must charge the
// reported usage and never the larger reservation.
func completedPlannerFixture(t *testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage) {
	t.Helper()
	r, p, s := missingPlannerArchiveFixture(t)
	ctx := context.Background()
	if err := corev1.AddToScheme(r.Client.Scheme()); err != nil {
		t.Fatal(err)
	}
	e := s.Status.PlannerExecution
	e.JobUID, e.State = "original-job", stageExecutionRunning
	if err := r.Status().Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	job := suspendedStageTestJob(s)
	job.UID = "original-job"
	job.Spec.Suspend = nil
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	if err := r.Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := r.Status().Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, s)
	if err != nil {
		t.Fatal(err)
	}
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(s.UID), AttemptID: e.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Now().UTC(), Usage: dispatch.Usage{EstimatedCostCents: 37, InputTokens: 100, OutputTokens: 20}}
	if endpoint := input.Provider.Endpoint; endpoint != nil {
		out.Usage.EndpointName, out.Usage.EndpointDigest, out.Usage.CostSource = endpoint.Name, endpoint.Digest, "fixed"
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", string(s.UID)+"-"+e.ID, "out.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return r, p, s
}

// Disabling admission holds the replacement, never the charge for work that
// the original revision already started.
func TestStageRescopeSettlesWhileAdmissionDisabled(t *testing.T) {
	t.Parallel()
	verifier := func(t *testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage) {
		r, p, s, _ := terminalSyntheticOutcome(t)
		return r, p, s
	}
	for _, tc := range []struct {
		name  string
		setup func(*testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage)
		cents int64
	}{
		{"completed verifier", verifier, 13},
		{"missing planner Job", missingPlannerArchiveFixture, 250},
		{"completed planner", completedPlannerFixture, 37},
	} {
		for _, enabled := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s dispatch=%v", tc.name, enabled), func(t *testing.T) {
				t.Parallel()
				r, p, s := tc.setup(t)
				ctx := context.Background()
				spent := p.Status.Budget.CostSpentCents
				request := &tidev1.StageRescope{RequestID: "replace", ToRevision: 2, Mode: "drain", Reason: "replace", RequestedAt: metav1.Now()}
				if admitted := s.Status.AdmittedRevision; admitted != nil {
					request.From = admitted.Key
				}
				s.Spec.Rescope = request
				if err := r.Update(ctx, s); err != nil {
					t.Fatal(err)
				}
				spec, admitted := s.Spec.DeepCopy(), s.Status.AdmittedRevision.DeepCopy()
				r.StageAdmissionEnabled, r.PlannerDispatchEnabled, r.OutcomeDispatchEnabled = false, enabled, enabled
				// The repeat proves that a replay neither charges nor advances.
				for range 3 {
					if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
						t.Fatal(err)
					}
				}
				for _, obj := range []client.Object{p, s} {
					if err := r.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
						t.Fatal(err)
					}
				}
				if p.Status.Budget.CostSpentCents != spent+tc.cents || p.Status.Budget.PendingUsage != nil || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
					t.Fatalf("admitted charge did not settle: spent=%d want=%d reserved=%d", p.Status.Budget.CostSpentCents, spent+tc.cents, r.Deps.Reservations.TotalReservedForProject(p))
				}
				if s.Status.Rescope != nil || len(s.Status.Superseded) != 0 || !reflect.DeepEqual(s.Spec, *spec) || !reflect.DeepEqual(s.Status.AdmittedRevision, admitted) {
					t.Fatal("disabled admission advanced the replacement")
				}
				ready := meta.FindStatusCondition(s.Status.Conditions, "Ready")
				if ready == nil || ready.Status != metav1.ConditionFalse || ready.Reason != "StageAdmissionDisabled" {
					t.Fatalf("hold reason does not identify the admission switch: %+v", ready)
				}
			})
		}
	}
}
