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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Materialization publishes admission only after the complete observed UID
// batch passes independent verification under the same Project Lease.
func (r *StageReconciler) materializeStageChildren(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, parent *tidev1.Stage, policy stageadmission.ResolvedPolicy, check func(context.Context, *tidev1.Stage) error) error {
	proposals, err := stageadmission.ReadPendingPlanChildren(ctx, repo, project, parent, policy)
	if errors.Is(err, stageadmission.ErrApprovalRequired) {
		before := parent.DeepCopy()
		if !meta.SetStatusCondition(&parent.Status.Conditions, metav1.Condition{
			Type: "Ready", Status: metav1.ConditionFalse, Reason: "ApprovalRequired",
			Message: "The current revision requires approval before child admission", ObservedGeneration: parent.Generation,
		}) {
			return nil
		}
		return r.Status().Patch(ctx, parent, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
	}
	if err != nil {
		return err
	}
	for _, proposal := range proposals {
		switch child := proposal.Pending.(type) {
		case *tidev1.Task:
			if err := stageadmission.ValidateTaskAcceptanceContract(child.Spec, policy); err != nil {
				return fmt.Errorf("task child %s: %w", child.Spec.StageRef.ChildKey, err)
			}
			if pool := child.Spec.Tidepool; pool != nil {
				rails := ResolveTidepoolRails(project, "task", r.Deps.FanoutDefaults)
				if pool.Reduce == nil || pool.Reduce.Strategy != reduceStrategyQuorum {
					return fmt.Errorf("stage Tidepool reducer capability unavailable")
				}
				if int(pool.N) > rails.MaxShape {
					return fmt.Errorf("stage Tidepool exceeds configured shape bounds")
				}
			}
		}
	}
	validate := func(ctx context.Context) error {
		var fresh tidev1.Stage
		if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(parent), &fresh); err != nil {
			return err
		}
		if fresh.UID != parent.UID || fresh.ResourceVersion != parent.ResourceVersion || !fresh.DeletionTimestamp.IsZero() {
			return fmt.Errorf("parent changed during child materialization")
		}
		if err := check(ctx, &fresh); err != nil {
			return err
		}
		_, err := stageadmission.ReadPendingPlanChildren(ctx, repo, project, &fresh, policy)
		return err
	}
	record := parent.Status.PendingRevision
	guard := stageadmission.PendingAdmissionGuard{Reader: r.APIReader, Namespace: parent.Namespace, Project: parent.Spec.ProjectRef, Parent: tidev1.ScopeRef{Kind: "Stage", Name: parent.Name, UID: string(parent.UID)}, Key: record.Key, ChildMode: record.ChildMode, CheckExclusive: validate}
	materializer := stageadmission.PendingBatchMaterializer{
		Store:            stageadmission.PendingChildStore{Reader: r.APIReader, Writer: r.Client, CheckPending: guard.Check},
		ValidateProposal: func(ctx context.Context, _ []stageadmission.PendingChildProposal) error { return validate(ctx) },
		ValidateResolved: func(ctx context.Context, _ []stageadmission.PendingChildIntent) error { return validate(ctx) },
	}
	if len(proposals) != 0 {
		if _, err := materializer.Materialize(ctx, proposals); err != nil {
			return err
		}
	}
	return r.sealStageChildren(ctx, repo, parent, validate)
}

func (r *StageReconciler) sealStageChildren(ctx context.Context, repo *gogit.Repository, parent *tidev1.Stage, validate func(context.Context) error) error {
	if err := validate(ctx); err != nil {
		return err
	}
	seal, children, err := stageadmission.VerifyStageMaterialization(ctx, r.APIReader, repo, parent)
	if err != nil {
		return err
	}
	publisher := stageadmission.AdmissionPublisher{Reader: r.APIReader, Status: r.Status(),
		Validate: func(ctx context.Context, current client.Object, expectedSeal string, expectedChildren []stageadmission.VerifiedPendingChild) error {
			if err := validate(ctx); err != nil {
				return err
			}
			actualSeal, actualChildren, err := stageadmission.VerifyStageMaterialization(ctx, r.APIReader, repo, current.(*tidev1.Stage))
			if err != nil {
				return err
			}
			if actualSeal != expectedSeal || !reflect.DeepEqual(actualChildren, expectedChildren) {
				return fmt.Errorf("materialized child batch changed before admission")
			}
			return validate(ctx)
		},
		Policy: func(ctx context.Context, scope *tidev1.Stage) (stageadmission.ResolvedPolicy, error) {
			chain, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
			if err != nil {
				return stageadmission.ResolvedPolicy{}, err
			}
			policy := stageadmission.ResolvePolicy(chain.PolicyLayers()...)
			return policy, fenceStagePlannerAncestry(ctx, r.APIReader, chain)
		},
	}
	_, err = publisher.Publish(ctx, parent, seal, children)
	return err
}
