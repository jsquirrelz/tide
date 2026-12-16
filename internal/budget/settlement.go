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
	"errors"
	"fmt"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ErrLegacyReduceSettlement requires explicit accounting reconciliation. The
// historical winner marker could precede either a failed or a successful charge;
// neither charging again nor acknowledging without a charge is justified.
var ErrLegacyReduceSettlement = errors.New("budget: legacy reduce outcome has no billing acknowledgement; accounting reconciliation required")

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
	return rollUpSourceUsage(ctx, c, project, source, usage, dispatchID, "")
}

// RollUpExecutorUsage settles an ordinary Task executor before its terminal or
// Verifying transition. The Task acknowledgement also records cumulative cost.
func RollUpExecutorUsage(ctx context.Context, c client.Client, project *tidev1alpha3.Project, task *tidev1alpha3.Task, usage pkgdispatch.Usage, dispatchID string) error {
	return rollUpSourceUsage(ctx, c, project, task, usage, dispatchID, "executor")
}

// RollUpTaskVerifierUsage settles a Task verifier (or summed panel) before any
// verdict, repair dispatch or reservation release. Its marker is independent
// of the executor marker for the same attempt.
func RollUpTaskVerifierUsage(ctx context.Context, c client.Client, project *tidev1alpha3.Project, task *tidev1alpha3.Task, usage pkgdispatch.Usage, dispatchID string) error {
	return rollUpSourceUsage(ctx, c, project, task, usage, dispatchID, "verifier")
}

// ReduceDispatchID identifies one aggregate filter/tournament charge. Candidate
// verifier Jobs have separate UIDs; the bounded acknowledgement lives on the
// reduce Task and is independent of any later merge executor charge.
func ReduceDispatchID(task *tidev1alpha3.Task) string {
	return fmt.Sprintf("tide-reduce-%s-%d", task.UID, task.Status.Attempt)
}

// RollUpReduceUsage settles aggregate filter/tournament usage before routing.
func RollUpReduceUsage(ctx context.Context, c client.Client, project *tidev1alpha3.Project, task *tidev1alpha3.Task, usage pkgdispatch.Usage) error {
	if task == nil {
		return fmt.Errorf("budget: reduce settlement requires a Task")
	}
	return rollUpSourceUsage(ctx, c, project, task, usage, ReduceDispatchID(task), reduceLane)
}

func legacyReduceOutcome(source client.Object, lane, marker, dispatchID string) bool {
	if marker == dispatchID {
		return false
	}
	task, ok := source.(*tidev1alpha3.Task)
	if !ok || task.Status.TidepoolWinnerSettledUID != fmt.Sprintf("%s-%d", task.UID, task.Status.Attempt) {
		return false
	}
	if lane == reduceLane {
		return true
	}
	return lane == "executor" && task.Spec.Tidepool != nil && task.Spec.Tidepool.Reduce != nil && task.Spec.Tidepool.Reduce.Strategy == "judge"
}

// RollUpVerifierUsage acknowledges higher-level verifier usage before outcomes
// or repair can advance. Child levels use the shared pending transaction; the
// root Project commits its tally and acknowledgement together on one object.
func RollUpVerifierUsage(ctx context.Context, c client.Client, project *tidev1alpha3.Project, source client.Object, usage pkgdispatch.Usage, dispatchID string) error {
	if root, ok := source.(*tidev1alpha3.Project); ok {
		return rollUpProjectVerifierUsage(ctx, c, project, root, usage, dispatchID)
	}
	return rollUpSourceUsage(ctx, c, project, source, usage, dispatchID, "verifier")
}

func rollUpProjectVerifierUsage(ctx context.Context, c client.Client, project, source *tidev1alpha3.Project, usage pkgdispatch.Usage, dispatchID string) error {
	if project == nil || source == nil || project.UID == "" || source.UID != project.UID ||
		client.ObjectKeyFromObject(project) != client.ObjectKeyFromObject(source) ||
		dispatchID != fmt.Sprintf("tide-verifier-project-%s-1", source.UID) {
		return fmt.Errorf("budget: project verifier settlement requires matching scoped dispatch identities")
	}
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		latest := &tidev1alpha3.Project{}
		if err := c.Get(ctx, client.ObjectKeyFromObject(project), latest); err != nil {
			return err
		}
		if latest.UID != source.UID {
			return fmt.Errorf("budget: project identity changed")
		}
		patch := client.MergeFromWithOptions(latest.DeepCopy(), client.MergeFromWithOptimisticLock{})
		if latest.Status.VerifierRolledUpUID != dispatchID {
			if !apiequality.Semantic.DeepEqual(latest.Spec, source.Spec) {
				return fmt.Errorf("budget: source spec changed; retry current completion")
			}
			latest.Status.VerifierRolledUpUID = dispatchID
			latest.Status.Budget.CostSpentCents += usage.EstimatedCostCents
			latest.Status.Budget.TokensSpent += usage.InputTokens + usage.OutputTokens
			if usage.CostUnknown {
				latest.Status.Budget.UnknownCostDispatches++
			}
			if latest.Status.Budget.WindowStart == nil {
				now := metav1.Now()
				latest.Status.Budget.WindowStart = &now
			}
		}
		// Even an acknowledged cached read must pass a resourceVersion fence.
		if err := c.Status().Patch(ctx, latest, patch); err != nil {
			return err
		}
		latest.DeepCopyInto(project)
		if source != project {
			latest.DeepCopyInto(source)
		}
		return nil
	})
}

func rollUpSourceUsage(ctx context.Context, c client.Client, project *tidev1alpha3.Project, source client.Object, usage pkgdispatch.Usage, dispatchID, lane string) error {
	if project == nil || source == nil || project.UID == "" || source.GetUID() == "" ||
		project.Namespace != source.GetNamespace() || dispatchID == "" {
		return fmt.Errorf("budget: settlement requires scoped Project, source and dispatch identities")
	}
	kind, _, _, err := settlementSource(source, lane)
	if err != nil {
		return err
	}
	usage, err = stageSettlementUsage(source, usage, lane)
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
			current, err := newSettlementSource(kind)
			if err != nil {
				return err
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(source), current); err != nil {
				return err
			}
			if current.GetUID() != source.GetUID() {
				return fmt.Errorf("source identity changed")
			}
			if err := validateSettlementSource(current, source, latest, lane, dispatchID); err != nil {
				return err
			}
			// Even an apparent no-op must validate the cached marker/attempt.
			fence := client.MergeFromWithOptions(current.DeepCopyObject().(client.Object), client.MergeFromWithOptimisticLock{})
			if err := c.Status().Patch(ctx, current, fence); err != nil {
				return err
			}
			_, marker, _, _ := settlementSource(current, lane)
			if *marker == dispatchID {
				// The source marker can be newer than our cached Project read.
				// Validate that read too before returning its tally to cap checks.
				projectFence := client.MergeFromWithOptions(latest.DeepCopy(), client.MergeFromWithOptimisticLock{})
				if err := c.Status().Patch(ctx, latest, projectFence); err != nil {
					return err
				}
				project.Status.Budget = latest.Status.Budget
				copySettlementSource(current, source)
				return nil
			}
			if err := validateStageSettlementTotals(current, latest, usage, lane); err != nil {
				return err
			}
			patch := client.MergeFromWithOptions(latest.DeepCopy(), client.MergeFromWithOptimisticLock{})
			latest.Status.Budget.PendingUsage = &tidev1alpha3.PendingUsageSettlement{
				SourceKind: kind, SourceName: source.GetName(), SourceUID: string(source.GetUID()),
				DispatchID: dispatchID, PreviousDispatchID: *marker, Lane: lane,
			}
			if _, ok := source.(*tidev1alpha3.Task); ok {
				latest.Status.Budget.PendingUsage.SourceCostCents = usage.EstimatedCostCents
			}
			if _, ok := source.(*tidev1alpha3.Stage); ok {
				latest.Status.Budget.PendingUsage.SourceCostCents = usage.EstimatedCostCents
				latest.Status.Budget.PendingUsage.SourceCostRecorded = true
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
		return fmt.Errorf("budget: source settlement: %w", err)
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
	source, err := newSettlementSource(pending.SourceKind)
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
		if err := validateStageSettlementProject(source, project); err != nil {
			return err
		}
		if err := validatePendingStageExecution(source, pending.DispatchID, pending.Lane); err != nil {
			return err
		}
		_, marker, _, err := settlementSource(source, pending.Lane)
		if err != nil {
			return err
		}
		if err := validatePendingNativeCharge(source, pending); err != nil {
			return err
		}
		if *marker != pending.DispatchID {
			if *marker != pending.PreviousDispatchID {
				return fmt.Errorf("budget: source settlement marker changed")
			}
			if err := retainJobAcknowledgements(ctx, c, reader, project, source, pending.Lane, *marker); err != nil {
				return err
			}
			patch := client.MergeFromWithOptions(source.DeepCopyObject().(client.Object), client.MergeFromWithOptimisticLock{})
			acknowledgeSettlementSource(source, marker, pending.DispatchID, pending.Lane)
			if scope, ok := source.(*tidev1alpha3.Stage); ok {
				stageLaneExecution(scope, pending.Lane).SettledCostCents = new(pending.SourceCostCents)
				if loop := scope.Status.LoopStatus; loop != nil && loop.ParentRunID == pending.DispatchID {
					loop.CostCents = pending.SourceCostCents
				}
			}
			if task, ok := source.(*tidev1alpha3.Task); ok {
				if err := validateStageTaskCost(task, pending.SourceCostCents); err != nil {
					return err
				}
				task.Status.LoopStatus.CostCents += pending.SourceCostCents
				if isStageTaskSettlement(task) {
					acknowledgeStageTaskCharge(task, pending.Lane, pending.SourceCostCents)
				}
			}
			if err := c.Status().Patch(ctx, source, patch); err != nil {
				return err
			}
		}
		if err := retainJobAcknowledgements(ctx, c, reader, project, source, pending.Lane, pending.DispatchID); err != nil {
			return err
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

func newSettlementSource(kind string) (client.Object, error) {
	switch kind {
	case stageSourceKind:
		return &tidev1alpha3.Stage{}, nil
	case "Task":
		return &tidev1alpha3.Task{}, nil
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

func settlementSource(source client.Object, lane string) (kind string, marker *string, dispatchID string, err error) {
	if scope, ok := source.(*tidev1alpha3.Stage); ok {
		return stageSettlementSource(scope, lane)
	}
	if lane == "verifier" {
		switch v := source.(type) {
		case *tidev1alpha3.Plan:
			return "Plan", &v.Status.VerifierRolledUpUID, fmt.Sprintf("tide-verifier-plan-%s-%d", v.UID, int64(v.Status.LoopStatus.Iteration)+1), nil
		case *tidev1alpha3.Phase:
			return "Phase", &v.Status.VerifierRolledUpUID, fmt.Sprintf("tide-verifier-phase-%s-1", v.UID), nil
		case *tidev1alpha3.Milestone:
			return "Milestone", &v.Status.VerifierRolledUpUID, fmt.Sprintf("tide-verifier-milestone-%s-1", v.UID), nil
		}
	}
	if v, ok := source.(*tidev1alpha3.Task); ok {
		if isStageTaskSettlement(v) {
			return stageTaskSettlementSource(v, lane)
		}
		switch lane {
		case "executor":
			return "Task", &v.Status.ExecutorRolledUpUID, fmt.Sprintf("tide-task-%s-%d", v.UID, v.Status.Attempt), nil
		case "verifier":
			return "Task", &v.Status.VerifierRolledUpUID, fmt.Sprintf("tide-verifier-task-%s-%d", v.UID, v.Status.Attempt), nil
		case reduceLane:
			return "Task", &v.Status.ReduceRolledUpUID, ReduceDispatchID(v), nil
		}
	}
	if lane != "" {
		return "", nil, "", fmt.Errorf("budget: unsupported settlement lane %q for %T", lane, source)
	}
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

func copySettlementSource(from, to client.Object) {
	switch v := from.(type) {
	case *tidev1alpha3.Stage:
		v.DeepCopyInto(to.(*tidev1alpha3.Stage))
	case *tidev1alpha3.Task:
		v.DeepCopyInto(to.(*tidev1alpha3.Task))
	case *tidev1alpha3.Milestone:
		v.DeepCopyInto(to.(*tidev1alpha3.Milestone))
	case *tidev1alpha3.Phase:
		v.DeepCopyInto(to.(*tidev1alpha3.Phase))
	case *tidev1alpha3.Plan:
		v.DeepCopyInto(to.(*tidev1alpha3.Plan))
	}
}

func settlementSpec(source client.Object) any {
	switch v := source.(type) {
	case *tidev1alpha3.Stage:
		return struct {
			Spec      tidev1alpha3.StageSpec
			Execution *tidev1alpha3.StagePlannerExecution
			Outcome   *tidev1alpha3.StageOutcomeExecution
		}{v.Spec, v.Status.PlannerExecution, v.Status.VerificationExecution}
	case *tidev1alpha3.Task:
		if isStageTaskSettlement(v) {
			return struct {
				Spec           tidev1alpha3.TaskSpec
				Execution      *tidev1alpha3.StageTaskExecution
				CheckExecution *tidev1alpha3.StageTaskCheckExecution
			}{v.Spec, v.Status.StageExecution, v.Status.StageCheckExecution}
		}
		return v.Spec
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

func validateSettlementSource(current, source client.Object, project *tidev1alpha3.Project, lane, dispatchID string) error {
	_, marker, expected, err := settlementSource(current, lane)
	if err != nil {
		return err
	}
	if err := validateStageSettlementProject(current, project); err != nil {
		return err
	}
	if dispatchID != expected {
		return fmt.Errorf("source dispatch changed; retry current completion")
	}
	if *marker != dispatchID && !apiequality.Semantic.DeepEqual(settlementSpec(current), settlementSpec(source)) {
		return fmt.Errorf("source spec changed; retry current completion")
	}
	if legacyReduceOutcome(current, lane, *marker, dispatchID) {
		return ErrLegacyReduceSettlement
	}

	return nil
}
