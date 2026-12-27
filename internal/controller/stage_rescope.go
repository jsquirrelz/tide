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
	"reflect"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const rescopePlanning = "Planning"

func rescopePending(s *tidev1.Stage) bool {
	return s.Spec.Rescope != nil && (!stageadmission.RescopeMatches(s.Status.Rescope, s.Spec.Rescope) || s.Status.Rescope.State != "Complete")
}

// Rollback holds the replacement only. Work that the original revision already
// started must still reach its own settlement before admission resumes.
func (r *StageReconciler) holdRescope(ctx context.Context, s *tidev1.Stage) (ctrl.Result, error) {
	if err := r.recordStagePublicationHold(ctx, s, stageAdmissionDisabledReason, "The rescope request is retained. New revision admission is disabled in this manager"); err != nil {
		return ctrl.Result{}, err
	}
	return r.recoverWithdrawingStage(ctx, s, ctrl.Result{RequeueAfter: time.Second})
}

// Each transition is one resource-version-fenced write. The original seal
// stays in history before spec changes, even if the manager stops between
// applying the replacement and publishing its new pending revision.
func (r *StageReconciler) recordRescope(ctx context.Context, s *tidev1.Stage, state string) error {
	req := s.Spec.Rescope
	if stageadmission.RescopeMatches(s.Status.Rescope, req) && s.Status.Rescope.State == state {
		return nil
	}
	before := s.DeepCopy()
	progress := &tidev1.StageRescopeStatus{RequestID: req.RequestID, From: req.From, ToRevision: req.ToRevision, State: state}
	s.Status.Rescope = progress
	switch state {
	case "Superseding":
		old := s.Status.AdmittedRevision
		if old == nil || old.Key != req.From || old.Seal == "" || old.AdmittedAt == nil {
			return fmt.Errorf("rescope lacks a sealed predecessor")
		}
		s.Status.Superseded = append(s.Status.Superseded, tidev1.SupersededStageRevision{Request: *req, Admission: *old, Cull: s.Spec.Cull})
	case rescopePlanning:
		s.Status.PendingRevision = nil
		s.Status.AdmittedRevision = nil
		// The replacement gets an evaluation and a repair window of its own. The
		// old revision's stays in Git with its charge.
		s.Status.VerificationExecution, s.Status.LoopStatus, s.Status.LoopStartedAt = nil, nil, nil
		meta.RemoveStatusCondition(&s.Status.Conditions, tidev1.ConditionCulled)
		meta.RemoveStatusCondition(&s.Status.Conditions, tidev1.ConditionRescopeHold)
	case "Complete":
		now := metav1.Now()
		progress.CompletedAt = &now
	default:
		meta.SetStatusCondition(&s.Status.Conditions, metav1.Condition{Type: tidev1.ConditionRescopeHold, Status: metav1.ConditionTrue, Reason: "Rescoping", Message: req.Reason, ObservedGeneration: s.Generation})
	}
	meta.SetStatusCondition(&s.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: "Rescope" + state, Message: "Replacement work requires independent acceptance.", ObservedGeneration: s.Generation})
	return r.Status().Patch(ctx, s, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}

func (r *StageReconciler) advanceRescope(ctx context.Context, lease *stageadmission.AdmissionLease, chain *stageadmission.Ancestry, s *tidev1.Stage) error {
	req := s.Spec.Rescope
	if !stageadmission.RetainedRescope(s) || s.Spec.Plan == nil {
		return fmt.Errorf("rescope predecessor missing")
	}
	repo, err := r.stageRepository(s)
	if err != nil {
		return err
	}
	if err := stageadmission.VerifyContainingAdmission(ctx, r.APIReader, repo, s); err != nil {
		return err
	}
	expected, err := stageadmission.RescopeSpec(ctx, repo, chain, req)
	if err != nil {
		return err
	}
	if err := lease.CheckProject(ctx, chain.Project); err != nil {
		return err
	}
	if s.Status.Rescope.State == rescopePlanning {
		digest, err := stageadmission.PolicyDigest(stageadmission.ResolvePolicy(chain.PolicyLayers()...))
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(expected, s.Spec.DeepCopy()) || !stageadmission.AdmissionMatches(s, digest) || s.Status.AdmittedRevision.Key.Revision != req.ToRevision {
			return fmt.Errorf("replacement lacks current admission")
		}
		if _, _, err := stageadmission.VerifyStageMaterialization(ctx, r.APIReader, repo, s); err != nil {
			return err
		}
		if err := lease.CheckProject(ctx, chain.Project); err != nil {
			return err
		}
		return r.recordRescope(ctx, s, "Complete")
	}
	prior := s.Status.Superseded[len(s.Status.Superseded)-1]
	if !reflect.DeepEqual(&prior.Admission, s.Status.AdmittedRevision) {
		return fmt.Errorf("rescope predecessor changed")
	}
	if s.Spec.Plan.Revision == req.From.Revision {
		next := s.DeepCopy()
		next.Spec = *expected
		if err := stageadmission.ValidateRescopeUpdate(ctx, r.APIReader, repo, s, next); err != nil {
			return err
		}
		if err := lease.CheckProject(ctx, chain.Project); err != nil {
			return err
		}
		return r.Update(ctx, next)
	}
	if !reflect.DeepEqual(expected, &s.Spec) {
		return fmt.Errorf("replacement no longer matches the rescope request")
	}
	if e := s.Status.VerificationExecution; e != nil && e.Reservation != nil {
		if _, _, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, s); err != nil {
			return fmt.Errorf("the replaced revision's evaluation is not archived: %w", err)
		}
	}
	return r.recordRescope(ctx, s, rescopePlanning)
}
