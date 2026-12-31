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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
)

func TestStageAcceptanceObservationRetryBoundary(t *testing.T) {
	t.Parallel()
	drift := stageadmission.ErrNativeReferencesChanged
	authority := errors.New("acceptance proof changed")
	for _, tc := range []struct {
		name        string
		first, next error
		cancel      bool
		calls       int
	}{
		{"stable", nil, nil, false, 1},
		{"persistent", drift, drift, false, 2},
		{"invalid on second read", drift, authority, false, 2},
		{"mixed", errors.Join(drift, authority), nil, false, 1},
		{"cancelled", drift, nil, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			err := retryNativeObservation(ctx, func() error {
				calls++
				if tc.cancel {
					cancel()
				}
				if calls == 1 {
					return tc.first
				}
				return tc.next
			})
			want := tc.first
			if tc.calls == 2 {
				want = tc.next
			}
			if calls != tc.calls || err != want {
				t.Fatalf("observations=%d err=%v, want %d and %v", calls, err, tc.calls, want)
			}
		})
	}
}

func TestStageAcceptanceObservationDoesNotAcquireWriterLease(t *testing.T) {
	t.Parallel()
	r, p, s, _ := approvedSyntheticStageOutcome(t)
	ctx := context.Background()
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
	for range 2 {
		if _, err := r.Reconcile(ctx, request); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, request.NamespacedName, s); err != nil {
			t.Fatal(err)
		}
	}
	if !meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
		t.Fatal("fixture did not reach native acceptance")
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	originalReader := r.APIReader
	foreign, err := testAdmissionLeaseStore(originalReader, r.Client).AcquireForCleanup(ctx, p, "foreign-accepted-stage-writer")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := foreign.Release(ctx); err != nil {
			t.Error(err)
		}
	})
	var leases coordinationv1.LeaseList
	if err := r.List(ctx, &leases, client.InNamespace(s.Namespace)); err != nil || len(leases.Items) != 1 {
		t.Fatal("fixture requires one original Project lease", err)
	}
	beforeLease := leases.Items[0].DeepCopy()
	beforeScope, beforeProject := s.DeepCopy(), p.DeepCopy()
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	// A sibling can publish an unrelated reference while this read-only
	// reconciliation verifies the accepted child. No writer lease is available.
	reader := &stageAcceptanceLeaseReadCounter{Reader: originalReader}
	reader.onTask = func() error {
		reader.onTask = nil
		return repo.Storer.SetReference(plumbing.NewHashReference(
			"refs/tide/observation/accepted-sibling", plumbing.NewHash(s.Status.VerificationExecution.Input.Commit)))
	}
	r.APIReader = reader
	r.Deps.EndpointAdmission.ReadyForDispatch = func() bool {
		t.Fatal("accepted observation readmitted endpoint")
		return false
	}
	result, err := r.Reconcile(ctx, request)
	if reader.onTask != nil {
		t.Fatal("accepted child was never checked")
	}
	if err != nil || result.RequeueAfter != acceptedRevalidationBackstop || reader.leaseReads != 0 {
		t.Fatalf("accepted observation contends with writer: result=%+v leaseReads=%d error=%v", result, reader.leaseReads, err)
	}
	var afterLease coordinationv1.Lease
	if err := originalReader.Get(ctx, client.ObjectKeyFromObject(beforeLease), &afterLease); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, request.NamespacedName, s); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeLease, &afterLease) || !reflect.DeepEqual(beforeScope, s) || !reflect.DeepEqual(beforeProject, p) || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
		t.Fatal("read-only observation changed original lease, accepted scope, accounting or reservation")
	}
}

type stageAcceptanceLeaseReadCounter struct {
	client.Reader
	leaseReads int
	onTask     func() error
}

func (r *stageAcceptanceLeaseReadCounter) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if _, lease := obj.(*coordinationv1.Lease); lease {
		r.leaseReads++
	}
	if _, task := obj.(*tidev1.Task); task && r.onTask != nil {
		if err := r.onTask(); err != nil {
			return err
		}
	}
	return r.Reader.Get(ctx, key, obj, opts...)
}

// A07-merge at 66da4702: a sibling's write between the reads of an accepted
// observation is a read race, not evidence against the retained acceptance.
// Ready stands and the reconcile polls the observation again.
func TestStageAcceptanceControllerRetainsAcceptanceOnObservationRace(t *testing.T) {
	t.Parallel()
	r, _, s, _ := approvedSyntheticStageOutcome(t)
	ctx := context.Background()
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
	for range 2 {
		if _, err := r.Reconcile(ctx, request); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, request.NamespacedName, s); err != nil {
			t.Fatal(err)
		}
	}
	accepted := meta.FindStatusCondition(s.Status.Conditions, "Ready")
	if accepted == nil || accepted.Status != metav1.ConditionTrue || accepted.Reason != stageAcceptedReason {
		t.Fatal("fixture did not reach native acceptance", accepted)
	}
	writes := 0
	reader := &stageAcceptanceLeaseReadCounter{Reader: r.APIReader}
	reader.onTask = func() error {
		var tasks tidev1.TaskList
		if err := r.List(ctx, &tasks, client.InNamespace(s.Namespace)); err != nil {
			return err
		}
		for i := range tasks.Items {
			writes++
			metav1.SetMetaDataAnnotation(&tasks.Items[i].ObjectMeta, "test.tideproject.k8s/observation-race", strings.Repeat("x", writes))
			if err := r.Update(ctx, &tasks.Items[i]); err != nil {
				return err
			}
		}
		return nil
	}
	r.APIReader = reader
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.observeStageAcceptedCondition(ctx, repo, s, false); !errors.Is(err, stageadmission.ErrObservationChanged) {
		t.Fatal("fixture must reproduce the accepted observation race", err)
	}
	result, err := r.Reconcile(ctx, request)
	if err != nil || result.RequeueAfter != time.Second {
		t.Fatalf("observation race must poll as an outcome: result=%+v error=%v", result, err)
	}
	if err := r.Get(ctx, request.NamespacedName, s); err != nil {
		t.Fatal(err)
	}
	if ready := meta.FindStatusCondition(s.Status.Conditions, "Ready"); !reflect.DeepEqual(ready, accepted) {
		t.Fatal("observation race revoked retained Stage acceptance", ready)
	}
	if writes == 0 {
		t.Fatal("fixture never raced the observation")
	}
}

func TestStageAcceptanceControllerPublishesAfterOriginalLoopExpiry(t *testing.T) {
	t.Parallel()
	r, p, s, job := approvedSyntheticStageOutcome(t)
	ctx := context.Background()
	spent := p.Status.Budget.CostSpentCents
	// The result finished inside its pinned original loop. Acceptance recovers
	// later without renewing credentials, admitting workers or restarting time.
	r.OutcomeNow = func() time.Time { return s.Status.VerificationExecution.RequestedAt.Add(24 * time.Hour) }
	r.Deps.EndpointAdmission.ReadyForDispatch = func() bool { t.Fatal("acceptance readmitted endpoint"); return false }
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
	var receipt *tidev1.StageOutcomeExecution
	for i := range 3 {
		if _, err := r.Reconcile(ctx, request); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
			t.Fatal(err)
		}
		if p.Status.Budget.CostSpentCents != spent+13 || p.Status.Budget.PendingUsage != nil || !s.Status.VerificationExecution.Settled {
			t.Fatal("acceptance changed original settlement")
		}
		if i == 0 {
			receipt = s.Status.VerificationExecution.DeepCopy()
		}
		if !reflect.DeepEqual(receipt, s.Status.VerificationExecution) {
			t.Fatal("acceptance changed original attempt")
		}
	}
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	ref, accepted, err := stageadmission.VerifyAcceptedStage(ctx, r.APIReader, repo, s)
	if err != nil || ref.ExecutionID != receipt.ID || !reflect.DeepEqual(&accepted.Execution, receipt) {
		t.Fatal("controller did not publish exact current acceptance", err)
	}
	ready := meta.FindStatusCondition(s.Status.Conditions, "Ready")
	if ready == nil || ready.Status != metav1.ConditionTrue || ready.Reason != "StageAccepted" || ready.ObservedGeneration != s.Generation || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
		t.Fatal("native acceptance did not supply current accepted observation")
	}
	// Rollback and original Job TTL preserve the authenticated record.
	if err := r.Delete(ctx, job); err != nil {
		t.Fatal(err)
	}
	r.OutcomeDispatchEnabled = false
	if _, err := r.Reconcile(ctx, request); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	again, _, err := stageadmission.VerifyAcceptedStage(ctx, r.APIReader, repo, s)
	if err != nil || !reflect.DeepEqual(ref, again) || !meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
		t.Fatal("rollback lost accepted evidence", err)
	}
}

func TestStageAcceptanceControllerInvalidatesChangedChildEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, p, s, _ := approvedSyntheticStageOutcome(t)
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
	for range 2 {
		if _, err := r.Reconcile(ctx, request); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, request.NamespacedName, s); err != nil {
			t.Fatal(err)
		}
	}
	if !meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
		t.Fatal("fixture did not reach native acceptance")
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	receipt, spent := s.Status.VerificationExecution.DeepCopy(), p.Status.Budget.CostSpentCents
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	ref, record, err := stageadmission.VerifyAcceptedStage(ctx, r.APIReader, repo, s)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, s)
	if err != nil {
		t.Fatal(err)
	}
	var task tidev1.Task
	if err := r.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: input.Subject.Children[0].Binding.Scope.Name}, &task); err != nil {
		t.Fatal(err)
	}
	original := task.Spec.DeepCopy()
	task.Spec.StageRef.Revision++
	if err := r.Update(ctx, &task); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reconcile(ctx, request); err == nil {
		t.Fatal("changed child supplied current acceptance")
	}
	if err := r.Get(ctx, request.NamespacedName, s); err != nil {
		t.Fatal(err)
	}
	ready := meta.FindStatusCondition(s.Status.Conditions, "Ready")
	if ready == nil || ready.Status == metav1.ConditionTrue || ready.Reason != "StageAcceptanceUnverified" {
		t.Fatal("failed verification left stale accepted status", ready)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(receipt, s.Status.VerificationExecution) || spent != p.Status.Budget.CostSpentCents {
		t.Fatal("acceptance invalidation changed original attempt or charge")
	}
	again, historical, err := stageadmission.ReadStageAcceptance(ctx, repo, s.Namespace, s.Spec.ProjectRef, record.Stage, record.Execution.ID)
	if err != nil || !reflect.DeepEqual(ref, again) || !reflect.DeepEqual(record, historical) {
		t.Fatal("changed child erased original immutable acceptance", err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(&task), &task); err != nil {
		t.Fatal(err)
	}
	task.Spec = *original
	if err := r.Update(ctx, &task); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reconcile(ctx, request); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, request.NamespacedName, s); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	if !meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") || !reflect.DeepEqual(receipt, s.Status.VerificationExecution) || spent != p.Status.Budget.CostSpentCents {
		t.Fatal("restoring exact evidence changed attempt, charge or acceptance")
	}
}

func TestStageAcceptanceControllerHoldsNewPublication(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"billing", "verify hold", "runtime", "failed Job"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			r, p, s, job := approvedSyntheticStageOutcome(t)
			ctx := context.Background()
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
			if _, err := r.Reconcile(ctx, request); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			receipt, spent := s.Status.VerificationExecution.DeepCopy(), p.Status.Budget.CostSpentCents
			switch fault {
			case "billing":
				meta.SetStatusCondition(&p.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture"})
				if err := r.Status().Update(ctx, p); err != nil {
					t.Fatal(err)
				}
			case "verify hold":
				meta.SetStatusCondition(&s.Status.Conditions, metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionUnknown, Reason: "Fixture"})
				if err := r.Status().Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			case "runtime":
				r.Deps.VerifierImage = "example.invalid/changed@sha256:" + strings.Repeat("c", 64)
			case "failed Job":
				if err := r.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
					t.Fatal(err)
				}
				job.Status.Conditions = append(job.Status.Conditions, batchv1.JobCondition{Type: batchv1.JobFailed, Status: "True"})
				if err := r.Status().Update(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			// A declared hold polls without an error; a changed runtime or failed Job is a failure.
			held := fault == "billing" || fault == "verify hold"
			if result, err := r.Reconcile(ctx, request); held && (err != nil || result.RequeueAfter == 0) || !held && err == nil {
				t.Fatal("held authority published Stage acceptance", result, err)
			}
			repo, err := r.stageRepository(s)
			if err != nil {
				t.Fatal(err)
			}
			owner := tidev1.ScopeRef{Kind: "Stage", Name: s.Name, UID: string(s.UID)}
			if _, _, err := stageadmission.ReadStageAcceptance(ctx, repo, s.Namespace, s.Spec.ProjectRef, owner, receipt.ID); !errors.Is(err, stageadmission.ErrStageAcceptanceMissing) {
				t.Fatal("held publication retained accepted evidence", err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if p.Status.Budget.CostSpentCents != spent || !reflect.DeepEqual(receipt, s.Status.VerificationExecution) || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
				t.Fatal("acceptance hold changed original charge or attempt")
			}
			if held && !meta.IsStatusConditionTrue(s.Status.Conditions, stageWaitingCondition) {
				t.Fatal("a held acceptance is not visible on the Stage", s.Status.Conditions)
			}
		})
	}
}

func TestStageAcceptanceControllerRecoversAcceptedConditionResponse(t *testing.T) {
	t.Parallel()
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before write", true: "after write"}[after], func(t *testing.T) {
			t.Parallel()
			r, p, s, _ := approvedSyntheticStageOutcome(t)
			ctx := context.Background()
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
			if _, err := r.Reconcile(ctx, request); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, request.NamespacedName, s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			receipt, spent := s.Status.VerificationExecution.DeepCopy(), p.Status.Budget.CostSpentCents
			fault := &outcomeTerminalPatchFault{Client: r.Client, after: after, failure: errors.New("lost accepted condition response")}
			r.Client, r.APIReader = fault, fault
			r.acceptanceWakes = make(chan event.GenericEvent, 1)
			if _, err := r.Reconcile(ctx, request); !errors.Is(err, fault.failure) || !fault.fired {
				t.Fatal("accepted condition write cut not exercised", err)
			}
			// Waiting parents consume the retained receipt. They are woken even
			// when its Ready observation is lost and no Stage update is watched.
			select {
			case woken := <-r.acceptanceWakes:
				if woken.Object.GetUID() != s.UID {
					t.Fatal("receipt retention woke the dependents of another Stage")
				}
			default:
				t.Fatal("receipt retention did not wake the Stages waiting on it")
			}
			repo, err := r.stageRepository(s)
			if err != nil {
				t.Fatal(err)
			}
			owner := tidev1.ScopeRef{Kind: "Stage", Name: s.Name, UID: string(s.UID)}
			ref, _, err := stageadmission.ReadStageAcceptance(ctx, repo, s.Namespace, s.Spec.ProjectRef, owner, receipt.ID)
			if err != nil {
				t.Fatal("condition response lost native acceptance", err)
			}
			for range 2 {
				if _, err := r.Reconcile(ctx, request); err != nil {
					t.Fatal(err)
				}
				if err := r.Get(ctx, request.NamespacedName, s); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			again, _, err := stageadmission.VerifyAcceptedStage(ctx, r.APIReader, repo, s)
			if err != nil || !reflect.DeepEqual(ref, again) || !reflect.DeepEqual(receipt, s.Status.VerificationExecution) || spent != p.Status.Budget.CostSpentCents || !meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
				t.Fatal("accepted condition recovery changed attempt, cost or artifact", err)
			}
		})
	}
}

// Component evidence: retained accepted children plus synthetic root outcome.
// Project observation must recover after rollback and Job TTL without new work.
func TestStageProjectObservesAcceptedRootAfterRollback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, p, root, job := approvedSyntheticStageOutcome(t)
	for range 2 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(root)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(root), root); err != nil {
		t.Fatal(err)
	}
	if !meta.IsStatusConditionTrue(root.Status.Conditions, "Ready") {
		t.Fatal("root fixture is not accepted")
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	before := p.DeepCopy()
	receipt := root.Status.VerificationExecution.DeepCopy()
	if err := r.Delete(ctx, job); err != nil {
		t.Fatal(err)
	}
	projectReconciler := &ProjectReconciler{Client: r.Client, Scheme: r.Scheme, SettlementReader: r.APIReader, StageWorkspaceRoot: r.WorkspaceRoot, Deps: r.Deps}
	for pass := range 2 {
		lease := projectLeaseVersion(ctx, t, r.Client, p)
		if _, err := projectReconciler.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(p)}); err != nil {
			t.Fatal(err)
		}
		if pass == 1 && projectLeaseVersion(ctx, t, r.Client, p) != lease {
			t.Fatal("unchanged Project acceptance observation contended for the Project Lease")
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
			t.Fatal(err)
		}
		ready := meta.FindStatusCondition(p.Status.Conditions, "StageReady")
		if ready == nil || ready.Status != metav1.ConditionTrue || ready.Reason != "StageProjectAccepted" || ready.ObservedGeneration != p.Generation {
			t.Fatalf("accepted root did not establish current Project observation: %+v", ready)
		}
		if !reflect.DeepEqual(before.Status.Budget, p.Status.Budget) || !reflect.DeepEqual(before.Status.StageRootAdmission, p.Status.StageRootAdmission) || before.Status.Phase != p.Status.Phase {
			t.Fatal("Project observation changed accounting, root admission or legacy phase")
		}
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(root), root); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(receipt, root.Status.VerificationExecution) {
		t.Fatal("Project observation restarted original root attempt")
	}
}

// deliveryFixture is an accepted Project with a delivery-capable Project
// reconciler. It returns the commit the root outcome checked.
type deliveryFixture struct {
	t      *testing.T
	r      *StageReconciler
	pr     *ProjectReconciler
	p      *tidev1.Project
	commit string
}

func newDeliveryFixture(t *testing.T) *deliveryFixture {
	t.Helper()
	ctx := context.Background()
	r, p, root, _ := approvedSyntheticStageOutcome(t)
	for range 2 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(root)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	repo, err := r.stageRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	tip, err := repo.Reference(plumbing.NewBranchReferenceName(p.Status.Git.BranchName), false)
	if err != nil {
		t.Fatal(err)
	}
	deps := r.Deps
	deps.TidePushImage = "example.invalid/tide-push:test"
	pr := &ProjectReconciler{Client: r.Client, Scheme: r.Scheme, SettlementReader: r.APIReader, StageWorkspaceRoot: r.WorkspaceRoot, Deps: deps, StageDispatchEnabled: true, SharedPVCName: "workspace"}
	return &deliveryFixture{t: t, r: r, pr: pr, p: p, commit: tip.Hash().String()}
}

// reconcile runs the Project reconciler and returns the Delivered condition,
// which must name the accepted commit, while acceptance stays reported.
func (f *deliveryFixture) reconcile() *metav1.Condition {
	f.t.Helper()
	ctx := context.Background()
	if _, err := f.pr.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(f.p)}); err != nil {
		f.t.Fatal(err)
	}
	if err := f.r.Get(ctx, client.ObjectKeyFromObject(f.p), f.p); err != nil {
		f.t.Fatal(err)
	}
	if ready := meta.FindStatusCondition(f.p.Status.Conditions, "StageReady"); ready == nil || ready.Reason != stageProjectAcceptedReason {
		f.t.Fatalf("delivery changed acceptance: %+v", ready)
	}
	c := meta.FindStatusCondition(f.p.Status.Conditions, tidev1.ConditionDelivered)
	if c == nil || !strings.Contains(c.Message, f.commit) {
		f.t.Fatalf("Delivered condition missing or not naming %s: %+v", f.commit, c)
	}
	return c
}

func (f *deliveryFixture) jobs() []batchv1.Job {
	f.t.Helper()
	var jobs batchv1.JobList
	if err := f.r.List(context.Background(), &jobs, client.InNamespace(f.p.Namespace), client.MatchingLabels{"tideproject.k8s/delivery": "true"}); err != nil {
		f.t.Fatal(err)
	}
	return jobs.Items
}

// finish marks the delivery Job finished with the given termination envelope.
func (f *deliveryFixture) finish(succeeded bool, envelope string) {
	f.t.Helper()
	ctx := context.Background()
	job := f.jobs()[0]
	if succeeded {
		job.Status.Succeeded = 1
		job.Status.CompletionTime = new(metav1.Now())
		job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
	} else {
		job.Status.Failed = 1
		job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: "PodFailurePolicy"}}
	}
	if err := f.r.Status().Update(ctx, &job); err != nil {
		f.t.Fatal(err)
	}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: job.Name + "-pod", Namespace: f.p.Namespace, Labels: map[string]string{"job-name": job.Name}}}
	if err := f.r.Create(ctx, pod); err != nil {
		f.t.Fatal(err)
	}
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: pushContainerName, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: envelope}}}}
	if err := f.r.Status().Update(ctx, pod); err != nil {
		f.t.Fatal(err)
	}
}

func (f *deliveryFixture) envelope(projectUID, commit string, exit int, reason string) string {
	return fmt.Sprintf(`{"kind":"DeliveryResult","projectUID":%q,"branch":%q,"headSHA":%q,"exitCode":%d,"reason":%q}`, projectUID, f.p.Status.Git.BranchName, commit, exit, reason)
}

// An accepted Project pushes exactly the commit its root outcome checked to the
// Project remote through one deterministic tide-push Job, records the delivery
// only from that Job's matching result, and never delivers the same commit
// twice. Acceptance stays its own condition throughout.
func TestStageProjectDeliversAcceptedCommitOnce(t *testing.T) {
	t.Parallel()
	f := newDeliveryFixture(t)
	for range 2 {
		c := f.reconcile()
		jobs := f.jobs()
		if len(jobs) != 1 || !metav1.IsControlledBy(&jobs[0], f.p) {
			t.Fatalf("want one Project-owned delivery Job, got %d", len(jobs))
		}
		args := strings.Join(jobs[0].Spec.Template.Spec.Containers[0].Args, " ")
		for _, want := range []string{"--mode=deliver", "--deliver-commit=" + f.commit, "--branch=" + f.p.Status.Git.BranchName, "--base-sha=" + f.p.Status.Git.BaseSHA, "--project-uid=" + string(f.p.UID)} {
			if !strings.Contains(args, want) {
				t.Fatalf("delivery Job args %q lack %q", args, want)
			}
		}
		if strings.Contains(args, "--last-pushed-sha") || c.Status != metav1.ConditionFalse || c.Reason != tidev1.ReasonDeliveryPending || f.p.Status.Delivery != nil {
			t.Fatalf("running first delivery reported %+v, delivery %+v, args %q", c, f.p.Status.Delivery, args)
		}
	}
	f.finish(true, f.envelope(string(f.p.UID), f.commit, 0, ""))
	for range 2 {
		if c := f.reconcile(); c.Status != metav1.ConditionTrue || c.Reason != tidev1.ReasonDelivered {
			t.Fatalf("verified delivery reported %+v", c)
		}
		if d := f.p.Status.Delivery; d == nil || d.Commit != f.commit || d.Ref != "refs/heads/"+f.p.Status.Git.BranchName || d.DeliveredAt.IsZero() {
			t.Fatalf("delivery record = %+v", d)
		}
		if jobs := f.jobs(); len(jobs) != 0 {
			t.Fatalf("a delivered commit kept or recreated %d delivery Jobs", len(jobs))
		}
	}
}

// Delivery fails closed: a failed Job parks with its cause and is kept until
// the operator deletes it, a success without this Project's matching result
// is unverified, and a paused manager starts no Job. None records a delivery.
func TestStageProjectDeliveryFailsClosed(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name      string
		paused    bool
		succeeded bool
		envelope  func(*deliveryFixture) string
		reason    string
	}{
		{name: "paused", paused: true, reason: tidev1.ReasonDeliveryPaused},
		{name: "lease rejected", envelope: func(f *deliveryFixture) string { return f.envelope(string(f.p.UID), f.commit, 11, "lease-rejected") }, reason: tidev1.ReasonDeliveryLeaseRejected},
		{name: "leak detected", envelope: func(f *deliveryFixture) string { return f.envelope(string(f.p.UID), f.commit, 10, "leak-detected") }, reason: tidev1.ReasonDeliveryLeakDetected},
		{name: "unknown failure", envelope: func(*deliveryFixture) string { return "" }, reason: tidev1.ReasonDeliveryFailed},
		{name: "foreign Project result", succeeded: true, envelope: func(f *deliveryFixture) string { return f.envelope("other-project", f.commit, 0, "") }, reason: tidev1.ReasonDeliveryUnverified},
		{name: "other commit result", succeeded: true, envelope: func(f *deliveryFixture) string { return f.envelope(string(f.p.UID), f.p.Status.Git.BaseSHA, 0, "") }, reason: tidev1.ReasonDeliveryUnverified},
		{name: "refusal reported as success", succeeded: true, envelope: func(f *deliveryFixture) string { return f.envelope(string(f.p.UID), f.commit, 0, "lease-rejected") }, reason: tidev1.ReasonDeliveryUnverified},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newDeliveryFixture(t)
			f.pr.StageDispatchEnabled = !c.paused
			if !c.paused {
				f.reconcile()
				f.finish(c.succeeded, c.envelope(f))
			}
			for range 2 {
				if got := f.reconcile(); got.Status != metav1.ConditionFalse || got.Reason != c.reason {
					t.Fatalf("Delivered = %s/%s %q, want False/%s", got.Status, got.Reason, got.Message, c.reason)
				}
				if f.p.Status.Delivery != nil {
					t.Fatalf("a refused delivery was recorded: %+v", f.p.Status.Delivery)
				}
				if want := map[bool]int{true: 0, false: 1}[c.paused]; len(f.jobs()) != want {
					t.Fatalf("delivery Jobs = %d, want %d kept as the outcome", len(f.jobs()), want)
				}
			}
		})
	}
}

// projectLeaseVersion is the Project admission Lease resourceVersion, empty
// before its first acquisition. An observation that writes nothing must not
// acquire, renew or release it.
func projectLeaseVersion(ctx context.Context, t interface {
	Helper()
	Fatal(...any)
}, c client.Reader, project *tidev1.Project) string {
	t.Helper()
	digest := sha256.Sum256([]byte(project.UID))
	var lease coordinationv1.Lease
	err := c.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: "stage-admission-" + hex.EncodeToString(digest[:])[:40]}, &lease)
	if apierrors.IsNotFound(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return lease.ResourceVersion
}

type projectAcceptancePatchFault struct {
	client.Client
	after, fired bool
	failure      error
}

func (f *projectAcceptancePatchFault) Status() client.SubResourceWriter {
	return projectAcceptanceFaultStatus{SubResourceWriter: f.Client.Status(), fault: f}
}

type projectAcceptanceFaultStatus struct {
	client.SubResourceWriter
	fault *projectAcceptancePatchFault
}

func (w projectAcceptanceFaultStatus) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	project, ok := obj.(*tidev1.Project)
	if !ok || w.fault.fired || !meta.IsStatusConditionTrue(project.Status.Conditions, "StageReady") {
		return w.SubResourceWriter.Patch(ctx, obj, patch, opts...)
	}
	w.fault.fired = true
	if w.fault.after {
		if err := w.SubResourceWriter.Patch(ctx, obj, patch, opts...); err != nil {
			return err
		}
	}
	return w.fault.failure
}

func TestStageProjectAcceptanceRecoversConditionWriteCuts(t *testing.T) {
	t.Parallel()
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before write", true: "after write"}[after], func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, p, root, _ := approvedSyntheticStageOutcome(t)
			for range 2 {
				if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(root)}); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			before := p.DeepCopy()
			fault := &projectAcceptancePatchFault{Client: r.Client, after: after, failure: errors.New("lost Project acceptance condition response")}
			pr := &ProjectReconciler{Client: fault, Scheme: r.Scheme, SettlementReader: fault, StageWorkspaceRoot: r.WorkspaceRoot, Deps: r.Deps}
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(p)}
			if _, err := pr.Reconcile(ctx, request); !errors.Is(err, fault.failure) || !fault.fired {
				t.Fatal("Project condition boundary not interrupted", err)
			}
			for range 2 {
				if _, err := pr.Reconcile(ctx, request); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if !meta.IsStatusConditionTrue(p.Status.Conditions, "StageReady") || !reflect.DeepEqual(before.Status.Budget, p.Status.Budget) || !reflect.DeepEqual(before.Status.StageRootAdmission, p.Status.StageRootAdmission) {
				t.Fatal("lost condition response changed original accounting or admission")
			}
		})
	}
}

func TestStageProjectAcceptanceInvalidatesChangedChildren(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, p, root, _ := approvedSyntheticStageOutcome(t)
	for range 2 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(root)}); err != nil {
			t.Fatal(err)
		}
	}
	pr := &ProjectReconciler{Client: r.Client, Scheme: r.Scheme, SettlementReader: r.APIReader, StageWorkspaceRoot: r.WorkspaceRoot, Deps: r.Deps}
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(p)}
	if _, err := pr.Reconcile(ctx, request); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	before := p.DeepCopy()
	if err := r.Get(ctx, client.ObjectKeyFromObject(root), root); err != nil {
		t.Fatal(err)
	}
	receipt := root.Status.VerificationExecution.DeepCopy()
	repo, err := r.stageRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, root)
	if err != nil {
		t.Fatal(err)
	}
	var task tidev1.Task
	if err := r.Get(ctx, client.ObjectKey{Namespace: p.Namespace, Name: input.Subject.Children[0].Binding.Scope.Name}, &task); err != nil {
		t.Fatal(err)
	}
	task.Spec.StageRef.Revision++
	if err := r.Update(ctx, &task); err != nil {
		t.Fatal(err)
	}
	if _, err := pr.Reconcile(ctx, request); err == nil {
		t.Fatal("changed child still established Project completion")
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	ready := meta.FindStatusCondition(p.Status.Conditions, "StageReady")
	if ready == nil || ready.Status != metav1.ConditionFalse || ready.Reason != "StageProjectAcceptanceUnverified" {
		t.Fatal("changed child left stale Project acceptance", ready)
	}
	if !reflect.DeepEqual(before.Status.Budget, p.Status.Budget) || !reflect.DeepEqual(before.Status.StageRootAdmission, p.Status.StageRootAdmission) {
		t.Fatal("failed observation changed original accounting or root admission")
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(root), root); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(receipt, root.Status.VerificationExecution) {
		t.Fatal("failed Project observation changed original outcome")
	}
	if _, _, err := stageadmission.ReadStageAcceptance(ctx, repo, root.Namespace, root.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Stage", Name: root.Name, UID: string(root.UID)}, receipt.ID); err != nil {
		t.Fatal("failed Project observation erased historical acceptance", err)
	}
}

func TestStageAcceptanceHistoryDuringHolds(t *testing.T) {
	t.Parallel()
	r, _, s, _ := approvedSyntheticStageOutcome(t)
	ctx := t.Context()
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
	for range 2 {
		if _, err := r.Reconcile(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Get(ctx, req.NamespacedName, s); err != nil {
		t.Fatal(err)
	}
	accepted := meta.FindStatusCondition(s.Status.Conditions, "Accepted")
	if accepted == nil || accepted.Status != metav1.ConditionTrue {
		t.Fatal("no accepted revision")
	}
	history := *accepted
	// Alternate between the real status invalidation path and replay of
	// the previously observed Ready condition. Neither can grant dispatch.
	ready := *meta.FindStatusCondition(s.Status.Conditions, "Ready")
	for i := range 100 {
		if i%2 == 0 {
			if err := r.invalidateUnverifiedStageAcceptance(ctx, s); err != nil {
				t.Fatal(err)
			}
		} else {
			meta.SetStatusCondition(&s.Status.Conditions, ready)
			rememberAcceptance(s)
			if err := r.Status().Update(ctx, s); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.Get(ctx, req.NamespacedName, s); err != nil {
			t.Fatal(err)
		}
		if got := meta.FindStatusCondition(s.Status.Conditions, "Accepted"); got == nil || *got != history || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") != (i%2 == 1) {
			t.Fatalf("acceptance changed at step %d", i)
		}
	}
}
