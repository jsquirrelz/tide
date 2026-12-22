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
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageBlockedOutcomeProjectWriteInterruption(t *testing.T) {
	t.Parallel()
	for _, after := range []bool{false, true} {
		t.Run(fmt.Sprintf("after=%v", after), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, p, s, _ := syntheticStageVerdict(t, dispatch.VerdictBlocked)
			spent := p.Status.Budget.CostSpentCents
			api := r.Client
			lost := errors.New("interrupted verification halt")
			fault := &outcomeCompletionFault{Client: api, boundary: "verification halt", after: after, failure: lost}
			r.Client = fault
			req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
			if _, err := r.Reconcile(ctx, req); !errors.Is(err, lost) || !fault.fired {
				t.Fatal("missing halt write failure", err)
			}
			read := func() {
				t.Helper()
				if err := api.Get(ctx, req.NamespacedName, s); err != nil {
					t.Fatal(err)
				}
				if err := api.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
					t.Fatal(err)
				}
				if !meta.IsStatusConditionTrue(s.Status.Conditions, tidev1.ConditionVerifyHalt) || !s.Status.VerificationExecution.Settled || p.Status.Budget.CostSpentCents != spent+13 || p.Status.Budget.PendingUsage != nil {
					t.Fatal("lost local verdict or settlement")
				}
			}
			read()
			if meta.IsStatusConditionTrue(p.Status.Conditions, tidev1.ConditionVerifyHalt) != after {
				t.Fatal("wrong Project write boundary")
			}
			// Start from only persisted state. All sibling roles use this acquisition.
			lease, err := acquireStageWork(ctx, "test-work", api, api, p)
			if lease != nil || !errors.Is(err, errStagePlanningHeld) {
				t.Fatal("unresolved verification authorized sibling work", err)
			}
			read()
			hold := meta.FindStatusCondition(p.Status.Conditions, tidev1.ConditionVerifyHalt)
			if hold == nil || !meta.IsStatusConditionTrue(p.Status.Conditions, tidev1.ConditionVerifyHalt) || !strings.Contains(hold.Message, s.Status.VerificationExecution.ID) || !strings.Contains(hold.Message, s.Spec.Plan.Digest) || !strings.Contains(hold.Message, "tide resume stage/"+s.Name) {
				t.Fatal("missing exact recovery command", hold)
			}
			if meta.IsStatusConditionTrue(p.Status.Conditions, "StageReady") {
				t.Fatal("blocked Project accepted")
			}
			execution := s.Status.VerificationExecution.DeepCopy()
			target := stageadmission.VerificationTarget{ProjectUID: string(p.UID), UID: string(s.UID), StageUID: string(s.UID), ExecutionID: execution.ID, Revision: execution.Revision.Revision, Digest: execution.Revision.PlanDigest}
			stale := target
			stale.Revision++
			if err := stageadmission.ResumeVerification(ctx, api, s.DeepCopy(), stale); err == nil {
				t.Fatal("accepted stale resume")
			}
			read()
			var fence string
			for _, boundary := range []string{"resume fence", "local resolution", "project resolution"} {
				fault := &outcomeCompletionFault{Client: api, boundary: boundary, after: after, failure: lost}
				if err := stageadmission.ResumeVerification(ctx, fault, s.DeepCopy(), target); !errors.Is(err, lost) || !fault.fired {
					t.Fatalf("missing %s interruption: %v", boundary, err)
				}
				if err := api.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
					t.Fatal(err)
				}
				if err := api.Get(ctx, req.NamespacedName, s); err != nil {
					t.Fatal(err)
				}
				if fence == "" {
					fence = p.Annotations[tidev1.AnnotationVerifyResumedAt]
				}
				if fence != p.Annotations[tidev1.AnnotationVerifyResumedAt] || (meta.IsStatusConditionFalse(s.Status.Conditions, tidev1.ConditionVerifyHalt) && fence == "") {
					t.Fatal("missing or repeated fence", boundary)
				}
				if boundary != "project resolution" || !after {
					if lease, err := acquireStageWork(ctx, "test-work", api, api, p); lease != nil || !errors.Is(err, errStagePlanningHeld) {
						t.Fatal("partial resolution released work", boundary, err)
					}
				}
			}
			// The manager briefly holds the Project Lease while the operator resumes.
			worker, err := (stageadmission.AdmissionLeaseStore{Reader: api, Writer: api}).Acquire(ctx, p, "manager-worker")
			if err != nil {
				t.Fatal(err)
			}
			released := make(chan error, 1)
			go func() {
				time.Sleep(300 * time.Millisecond)
				released <- worker.Release(context.Background())
			}()
			for range 2 {
				if err := stageadmission.ResumeVerification(ctx, api, s.DeepCopy(), target); err != nil {
					t.Fatal(err)
				}
				if err := api.Get(ctx, req.NamespacedName, s); err != nil {
					t.Fatal(err)
				}
				if err := api.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
					t.Fatal(err)
				}
				if fence == "" || p.Annotations[tidev1.AnnotationVerifyResumedAt] != fence || !meta.IsStatusConditionFalse(p.Status.Conditions, tidev1.ConditionVerifyHalt) || !meta.IsStatusConditionFalse(s.Status.Conditions, tidev1.ConditionVerifyHalt) || !reflect.DeepEqual(execution, s.Status.VerificationExecution) || p.Status.Budget.CostSpentCents != spent+13 || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") || meta.IsStatusConditionTrue(p.Status.Conditions, "StageReady") {
					t.Fatal("resume changed evidence, cost, acceptance or fence")
				}
			}
			if err := <-released; err != nil {
				t.Fatal(err)
			}
			lease, err = acquireStageWork(ctx, "test-work", api, api, p)
			if err != nil {
				t.Fatal(err)
			}
			if err := lease.Release(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A published verification halt clears only through an exact operator resume.
// Every planner, executor, verifier and publication session would take the
// Project Lease only to find it held, so the hold is read without the Lease and
// the operator's resume is not starved by work that cannot start.
func TestStageWorkWaitsOnPublishedVerificationHaltWithoutLease(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, p, s, _ := syntheticStageVerdict(t, dispatch.VerdictBlocked)
	api := r.Client
	if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
		t.Fatal(err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	if !meta.IsStatusConditionTrue(p.Status.Conditions, tidev1.ConditionVerifyHalt) {
		t.Fatal("fixture did not publish the Project halt")
	}
	before := stageLeaseVersions(t, api, p.Namespace)
	if lease, err := acquireStageWork(ctx, "test-work", api, api, p); lease != nil || err != errProjectVerificationHeld { //nolint:errorlint // the clean hold sentinel, not a joined failure
		t.Fatal("published halt did not hold work", err)
	}
	if !reflect.DeepEqual(stageLeaseVersions(t, api, p.Namespace), before) {
		t.Fatal("a published verification halt took the Project Lease")
	}
}

// The manager writes owner and Project status outside the Project Lease, so a
// resume write can lose an optimistic-lock race at every boundary.
func TestStageVerificationResumeSurvivesConcurrentStatusWrites(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"resume fence", "local resolution", "project resolution"} {
		t.Run(boundary, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, p, s, _ := syntheticStageVerdict(t, dispatch.VerdictBlocked)
			api := r.Client
			req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
			if _, err := r.Reconcile(ctx, req); err != nil {
				t.Fatal(err)
			}
			if err := api.Get(ctx, req.NamespacedName, s); err != nil {
				t.Fatal(err)
			}
			const observed = "ManagerObserved"
			race := func(ctx context.Context, obj client.Object) error {
				current := obj.DeepCopyObject().(client.Object)
				if err := api.Get(ctx, client.ObjectKeyFromObject(obj), current); err != nil {
					return err
				}
				condition := metav1.Condition{Type: observed, Status: metav1.ConditionTrue, Reason: observed}
				switch o := current.(type) {
				case *tidev1.Stage:
					meta.SetStatusCondition(&o.Status.Conditions, condition)
					return api.Status().Update(ctx, o)
				case *tidev1.Project:
					meta.SetStatusCondition(&o.Status.Conditions, condition)
					return api.Status().Update(ctx, o)
				}
				return fmt.Errorf("unexpected %T", obj)
			}
			fault := &outcomeCompletionFault{Client: api, boundary: boundary, race: race}
			execution := s.Status.VerificationExecution.DeepCopy()
			target := stageadmission.VerificationTarget{ProjectUID: string(p.UID), UID: string(s.UID), StageUID: string(s.UID), ExecutionID: execution.ID, Revision: execution.Revision.Revision, Digest: execution.Revision.PlanDigest}
			if err := stageadmission.ResumeVerification(ctx, fault, s.DeepCopy(), target); err != nil || !fault.fired {
				t.Fatalf("resume lost a status race at %s: %v", boundary, err)
			}
			if err := api.Get(ctx, req.NamespacedName, s); err != nil {
				t.Fatal(err)
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if !meta.IsStatusConditionFalse(s.Status.Conditions, tidev1.ConditionVerifyHalt) || !meta.IsStatusConditionFalse(p.Status.Conditions, tidev1.ConditionVerifyHalt) || !reflect.DeepEqual(execution, s.Status.VerificationExecution) {
				t.Fatal("resume did not release exactly the addressed hold")
			}
			if boundary != "resume fence" && !meta.IsStatusConditionTrue(s.Status.Conditions, observed) && !meta.IsStatusConditionTrue(p.Status.Conditions, observed) {
				t.Fatal("resume erased the concurrent manager write")
			}
		})
	}
}
