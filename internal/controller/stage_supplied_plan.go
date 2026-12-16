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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *StageReconciler) reconcileSuppliedStagePlan(ctx context.Context, scope *tidev1.Stage) (ctrl.Result, error) {
	result := ctrl.Result{RequeueAfter: 30 * time.Second}
	var reason, message string
	err := r.admitSuppliedStagePlan(ctx, scope)
	switch {
	case err == nil:
		return ctrl.Result{}, nil
	case errors.Is(err, stageadmission.ErrAdmissionLeaseBusy):
		return ctrl.Result{RequeueAfter: time.Second}, nil
	case errors.Is(err, stageadmission.ErrApprovalRequired):
		reason, message = "ApprovalRequired", "The supplied revision requires approval before child admission"
	case errors.Is(err, stageadmission.ErrPrerequisiteRevisionChanged):
		reason, message = stageadmission.ErrPrerequisiteRevisionChanged.Error(), err.Error()
	case errors.Is(err, stageadmission.ErrBlockedByCulledScope):
		reason, message = stageadmission.ErrBlockedByCulledScope.Error(), err.Error()
	case errors.Is(err, errStagePlanningHeld):
		reason, message = "SuppliedPlanHeld", err.Error()
	default:
		return ctrl.Result{}, err
	}
	var current tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(scope), &current); err != nil {
		return result, err
	}
	if scope.UID != current.UID || scope.Generation != current.Generation || current.Status.AdmittedRevision != nil || !current.DeletionTimestamp.IsZero() {
		return result, nil
	}
	before := current.DeepCopy()
	if meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: reason, Message: message, ObservedGeneration: current.Generation}) {
		return result, r.Status().Patch(ctx, &current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
	}
	return result, nil
}

func (r *StageReconciler) admitSuppliedStagePlan(ctx context.Context, scope *tidev1.Stage) error {
	chain, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err != nil {
		return err
	}
	project := chain.Project
	policy := stageadmission.ResolvePolicy(chain.PolicyLayers()...)
	repo, err := r.stageRepository(scope)
	if err != nil {
		return err
	}
	lease, err := acquireStageWork(ctx, r.APIReader, r.Client, project)
	if err != nil {
		return err
	}
	return lease.Run(ctx, func(ctx context.Context) error {
		check := func(ctx context.Context, current *tidev1.Stage) error {
			if err := lease.Check(ctx); err != nil {
				return err
			}
			observed, err := stageadmission.ReadAncestry(ctx, r.APIReader, current)
			if err != nil {
				return err
			}
			if observed.Project.ResourceVersion != project.ResourceVersion || !reflect.DeepEqual(stageadmission.ResolvePolicy(observed.PolicyLayers()...), policy) {
				return fmt.Errorf("supplied revision policy or Project changed")
			}
			if err := stageadmission.VerifyContainingAdmission(ctx, r.APIReader, repo, current); err != nil {
				return err
			}
			if err := r.stagePlanningHolds(ctx, observed); err != nil {
				return err
			}
			proposal, err := stageadmission.ReadSuppliedPlan(ctx, repo, observed)
			if err != nil {
				return err
			}
			inventory, err := stageadmission.ReadProjectInventory(ctx, r.APIReader, project)
			if err != nil {
				return err
			}
			graph, err := inventory.CurrentGraph()
			if err != nil {
				return err
			}
			if err := r.checkStagePlannerEvidence(ctx, repo, observed, inventory, graph); err != nil {
				return err
			}
			if err := r.checkStageTaskProposalConfiguration(project, proposal); err != nil {
				return err
			}
			if err := r.checkProposalRefs(ctx, repo, project, inventory, proposal, current.Spec.Plan); err != nil {
				return err
			}
			if current.Status.PendingRevision != nil {
				children, err := stageadmission.ReadPendingPlanChildren(ctx, repo, project, current, policy)
				if err != nil {
					return err
				}
				if len(children) > 0 {
					if err := inventory.ValidateProposedGraph(children); err != nil {
						return err
					}
				}
			}
			if err := fenceStagePlannerAncestry(ctx, r.APIReader, observed); err != nil {
				return err
			}
			return lease.Check(ctx)
		}
		store := stageadmission.RevisionIntentStore{Reader: r.APIReader, Status: r.Status(), Validate: func(ctx context.Context, current *tidev1.Stage, _ *tidev1.StageAdmissionRecord) error {
			return check(ctx, current)
		}}
		pending, err := store.Record(ctx, scope, policy)
		if err != nil {
			return err
		}
		return r.materializeStageChildren(ctx, repo, project, pending, policy, check)
	})
}
