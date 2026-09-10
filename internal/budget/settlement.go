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

package budget

import (
	"context"
	"fmt"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// RollUpPlannerUsage settles one child planner using a bounded Project recovery
// record. Project tally + pending record commit together; source acknowledgement
// precedes clearing the record. Any later completion or Project reconcile can
// help finish an interrupted acknowledgement without incrementing again.
//
// Reads may come from a cache. A conditional no-op source status patch validates
// the source snapshot at the API server before trusting its marker. Combined
// with the Project optimistic lock, this prevents a stale marker read AFTER a
// pending record was cleared from authorizing a duplicate charge. A plain Get
// followed by a Project-only lock would not supply this guarantee.
//
// On success, refresh the caller's budget and source snapshot. Callers must stop completion on
// error and retry from the current source; they must not advance an attempt or
// release its reservation while settlement is incomplete.
func RollUpPlannerUsage(ctx context.Context, c client.Client, project *tidev1alpha3.Project, source client.Object, usage pkgdispatch.Usage, dispatchID string) error {
	if project == nil || source == nil || project.UID == "" || source.GetUID() == "" ||
		project.Namespace != source.GetNamespace() || dispatchID == "" {
		return fmt.Errorf("budget: planner settlement requires scoped Project, source and dispatch identities")
	}
	kind, _, _, err := plannerSettlementSource(source)
	if err != nil {
		return err
	}
	err = retry.RetryOnConflict(retry.DefaultRetry, func() error {
		// Bound helping work under contention. A reconcile retry resumes safely.
		for range 4 {
			latest := &tidev1alpha3.Project{}
			if err := c.Get(ctx, client.ObjectKeyFromObject(project), latest); err != nil {
				return err
			}
			if latest.UID != project.UID {
				return fmt.Errorf("project identity changed")
			}
			if latest.Status.Budget.PendingUsage != nil {
				if err := finishPendingUsage(ctx, c, c, latest, false); err != nil {
					return err
				}
				continue
			}
			current, err := newPlannerSettlementSource(kind)
			if err != nil {
				return err
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(source), current); err != nil {
				return err
			}
			if current.GetUID() != source.GetUID() {
				return fmt.Errorf("source identity changed")
			}
			_, marker, expected, err := plannerSettlementSource(current)
			if err != nil {
				return err
			}
			if dispatchID != expected {
				return fmt.Errorf("source dispatch changed; retry current completion")
			}
			if *marker != dispatchID && !apiequality.Semantic.DeepEqual(plannerSettlementSpec(current), plannerSettlementSpec(source)) {
				return fmt.Errorf("source spec changed; retry current completion")
			}
			// Even an apparent no-op must validate the cached marker/attempt.
			fence := client.MergeFromWithOptions(current.DeepCopyObject().(client.Object), client.MergeFromWithOptimisticLock{})
			if err := c.Status().Patch(ctx, current, fence); err != nil {
				return err
			}
			_, marker, _, _ = plannerSettlementSource(current)
			if *marker == dispatchID {
				// The source marker can be newer than our cached Project read.
				// Validate that read too before returning its tally to cap checks.
				projectFence := client.MergeFromWithOptions(latest.DeepCopy(), client.MergeFromWithOptimisticLock{})
				if err := c.Status().Patch(ctx, latest, projectFence); err != nil {
					return err
				}
				project.Status.Budget = latest.Status.Budget
				copyPlannerSettlementSource(current, source)
				return nil
			}
			patch := client.MergeFromWithOptions(latest.DeepCopy(), client.MergeFromWithOptimisticLock{})
			latest.Status.Budget.PendingUsage = &tidev1alpha3.PendingUsageSettlement{
				SourceKind: kind, SourceName: source.GetName(), SourceUID: string(source.GetUID()),
				DispatchID: dispatchID, PreviousDispatchID: *marker,
			}
			if usage.CostUnknown {
				latest.Status.Budget.UnknownCostDispatches++
			}
			latest.Status.Budget.TokensSpent += usage.InputTokens + usage.OutputTokens
			latest.Status.Budget.CostSpentCents += usage.EstimatedCostCents
			if latest.Status.Budget.WindowStart == nil {
				now := metav1.Now()
				latest.Status.Budget.WindowStart = &now
			}
			if err := c.Status().Patch(ctx, latest, patch); err != nil {
				return err
			}
			if err := finishPendingUsage(ctx, c, c, latest, false); err != nil {
				return err
			}
			// Re-read and validate the acknowledged source before returning a
			// fresh snapshot to the rest of the completion handler.
		}
		return fmt.Errorf("settlement contention; retry current completion")
	})
	if err != nil {
		return fmt.Errorf("budget: planner settlement: %w", err)
	}
	return nil
}

// FinishPendingUsage helps a previously charged settlement after restart or
// source deletion. The Project's tally is never incremented or refunded here.
func FinishPendingUsage(ctx context.Context, c client.Client, reader client.Reader, project *tidev1alpha3.Project) error {
	if reader == nil {
		return fmt.Errorf("budget: pending settlement recovery requires an API reader")
	}
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		latest := &tidev1alpha3.Project{}
		if err := reader.Get(ctx, client.ObjectKeyFromObject(project), latest); err != nil {
			return err
		}
		if latest.UID != project.UID {
			return fmt.Errorf("budget: pending settlement Project identity changed")
		}
		if err := finishPendingUsage(ctx, c, reader, latest, true); err != nil {
			return err
		}
		latest.DeepCopyInto(project)
		return nil
	})
}

func finishPendingUsage(ctx context.Context, c client.Client, reader client.Reader, project *tidev1alpha3.Project, authoritative bool) error {
	pending := project.Status.Budget.PendingUsage
	if pending == nil {
		return nil
	}
	source, err := newPlannerSettlementSource(pending.SourceKind)
	if err != nil {
		return err
	}
	err = reader.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: pending.SourceName}, source)
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	if !authoritative && (err != nil || string(source.GetUID()) != pending.SourceUID) {
		// Cache absence/replacement cannot prove that the charged source is
		// gone. Only the Project's API-reader recovery path may clear it.
		return fmt.Errorf("budget: pending source unavailable; authoritative recovery required")
	}
	// A deleted/recreated source cannot acknowledge its predecessor. Retain
	// the already committed charge and clear only this Project transaction.
	if err == nil && string(source.GetUID()) == pending.SourceUID {
		_, marker, _, err := plannerSettlementSource(source)
		if err != nil {
			return err
		}
		if *marker != pending.DispatchID {
			if *marker != pending.PreviousDispatchID {
				return fmt.Errorf("budget: source settlement marker changed")
			}
			patch := client.MergeFromWithOptions(source.DeepCopyObject().(client.Object), client.MergeFromWithOptimisticLock{})
			*marker = pending.DispatchID
			if err := c.Status().Patch(ctx, source, patch); err != nil {
				return err
			}
		}
	}
	next := project.DeepCopy()
	next.Status.Budget.PendingUsage = nil
	patch := client.MergeFromWithOptions(project, client.MergeFromWithOptimisticLock{})
	if err := c.Status().Patch(ctx, next, patch); err != nil {
		return err
	}
	next.DeepCopyInto(project)
	return nil
}

func newPlannerSettlementSource(kind string) (client.Object, error) {
	switch kind {
	case "Milestone":
		return &tidev1alpha3.Milestone{}, nil
	case "Phase":
		return &tidev1alpha3.Phase{}, nil
	case "Plan":
		return &tidev1alpha3.Plan{}, nil
	default:
		return nil, fmt.Errorf("budget: unsupported settlement source kind %q", kind)
	}
}

func plannerSettlementSource(source client.Object) (kind string, marker *string, dispatchID string, err error) {
	switch v := source.(type) {
	case *tidev1alpha3.Milestone:
		return "Milestone", &v.Status.MilestoneRolledUpUID, fmt.Sprintf("tide-milestone-%s-1", v.UID), nil
	case *tidev1alpha3.Phase:
		return "Phase", &v.Status.PhaseRolledUpUID, fmt.Sprintf("tide-phase-%s-1", v.UID), nil
	case *tidev1alpha3.Plan:
		return "Plan", &v.Status.PlanRolledUpUID, fmt.Sprintf("tide-plan-%s-%d", v.UID, int64(v.Status.LoopStatus.Iteration)+1), nil
	default:
		return "", nil, "", fmt.Errorf("budget: unsupported settlement source %T", source)
	}
}

func copyPlannerSettlementSource(from, to client.Object) {
	switch v := from.(type) {
	case *tidev1alpha3.Milestone:
		v.DeepCopyInto(to.(*tidev1alpha3.Milestone))
	case *tidev1alpha3.Phase:
		v.DeepCopyInto(to.(*tidev1alpha3.Phase))
	case *tidev1alpha3.Plan:
		v.DeepCopyInto(to.(*tidev1alpha3.Plan))
	}
}

func plannerSettlementSpec(source client.Object) any {
	switch v := source.(type) {
	case *tidev1alpha3.Milestone:
		return v.Spec
	case *tidev1alpha3.Phase:
		return v.Spec
	case *tidev1alpha3.Plan:
		return v.Spec
	default:
		return nil
	}
}
