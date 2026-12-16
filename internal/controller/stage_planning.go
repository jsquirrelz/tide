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
	"reflect"
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stagePlannerLevel = "stage"

var errStagePlanningHeld = errors.New("stage planning preparation held")

var errStageCapabilityUnavailable = errors.New("stage capability unavailable")

func (r *StageReconciler) reconcileStagePlannerIntent(ctx context.Context, scope *tidev1.Stage) (ctrl.Result, error) {
	condition := metav1.Condition{Type: "PlannerIntentReady", Status: metav1.ConditionFalse, Reason: "PlannerIntentHeld", ObservedGeneration: scope.Generation}
	var workErr error
	if scope.Spec.Plan != nil {
		condition.Reason = "PlanAlreadySupplied"
		condition.Message = "This Stage already has a plan; authoring preparation is not required"
	} else {
		_, workErr = r.prepareStagePlannerIntent(ctx, scope)
		if workErr == nil {
			condition.Status = metav1.ConditionTrue
			condition.Reason = "PlannerIntentRecorded"
			condition.Message = "Immutable planning inputs and durable attempt are recorded; Job dispatch remains disabled"
			if r.PlannerDispatchEnabled {
				condition.Message = "Immutable planning inputs and durable attempt are recorded; planner dispatch is pending"
			}
		} else {
			if errors.Is(workErr, stageadmission.ErrPrerequisiteRevisionChanged) {
				condition.Reason = stageadmission.ErrPrerequisiteRevisionChanged.Error()
			} else if errors.Is(workErr, stageadmission.ErrBlockedByCulledScope) {
				condition.Reason = stageadmission.ErrBlockedByCulledScope.Error()
			} else if errors.Is(workErr, errStageCapabilityUnavailable) {
				condition.Reason = "CapabilityUnavailable"
			}
			condition.Message = workErr.Error()
		}
	}
	var fresh tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(scope), &fresh); err != nil {
		return ctrl.Result{}, err
	}
	if fresh.UID != scope.UID || !fresh.DeletionTimestamp.IsZero() || workErr == nil && fresh.Generation != scope.Generation {
		return ctrl.Result{}, fmt.Errorf("stage changed during planning preparation")
	}
	before := fresh.DeepCopy()
	condition.ObservedGeneration = fresh.Generation
	meta.SetStatusCondition(&fresh.Status.Conditions, condition)
	if !reflect.DeepEqual(before.Status, fresh.Status) {
		if err := r.Status().Update(ctx, &fresh); err != nil {
			return ctrl.Result{}, err
		}
	}
	if errors.Is(workErr, errStagePlanningHeld) || errors.Is(workErr, stageadmission.ErrAdmissionLeaseBusy) {
		workErr = nil
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, workErr
}

func (r *StageReconciler) prepareStagePlannerIntent(ctx context.Context, scope *tidev1.Stage) (*tidev1.Stage, error) {
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err != nil {
		return nil, err
	}
	lease, err := acquireStageWork(ctx, r.APIReader, r.Client, ancestry.Project)
	if err != nil {
		return nil, err
	}
	var result *tidev1.Stage
	err = lease.Run(ctx, func(workCtx context.Context) error {
		repo, err := r.stageRepository(scope)
		if err != nil {
			return err
		}
		input, project, err := r.stagePlannerInput(workCtx, repo, scope)
		if err != nil {
			return err
		}
		name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
		writer := stageadmission.PlannerIntentWriter{Reader: r.APIReader, Status: r.Status(), Repository: repo, AuthorName: name, AuthorEmail: email, Check: func(checkCtx context.Context, current *tidev1.Stage, expected *stageadmission.PlannerInput) error {
			if err := lease.Check(checkCtx); err != nil {
				return err
			}
			actual, _, err := r.stagePlannerInput(checkCtx, repo, current)
			if err != nil {
				return err
			}
			a, err := json.Marshal(actual)
			if err != nil {
				return err
			}
			b, err := json.Marshal(expected)
			if err != nil {
				return err
			}
			if string(a) != string(b) {
				return fmt.Errorf("stage planning inputs changed during preparation")
			}
			return lease.Check(checkCtx)
		}}
		attempt := int32(1)
		if scope.Status.PlannerExecution != nil {
			attempt = scope.Status.PlannerExecution.Attempt
		}
		result, err = writer.Ensure(workCtx, scope, input, attempt, metav1.Now())
		return err
	})
	return result, err
}

func (r *StageReconciler) stagePlannerInput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*stageadmission.PlannerInput, *tidev1.Project, error) {
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err != nil {
		return nil, nil, err
	}
	if err := stageadmission.VerifyContainingAdmission(ctx, r.APIReader, repo, scope); err != nil {
		return nil, nil, err
	}
	if err := r.stagePlanningHolds(ctx, ancestry); err != nil {
		return nil, nil, err
	}
	policy := stageadmission.ResolvePolicy(ancestry.PolicyLayers()...)
	round, err := r.resolveStagePlanningRound(ancestry.Project, policy)
	if err != nil {
		return nil, nil, err
	}
	if round != nil {
		return nil, nil, fmt.Errorf("%w: %w: %s requires a Stage planning round, cannot publish a single planner intent", errStagePlanningHeld, errStageCapabilityUnavailable, round.Strategy)
	}
	inventory, err := stageadmission.ReadProjectInventory(ctx, r.APIReader, ancestry.Project)
	if err != nil {
		return nil, nil, err
	}
	graph, err := inventory.CurrentGraph()
	if err != nil {
		return nil, nil, err
	}
	if err := checkStagePlannerCapacity(ancestry, inventory, graph); err != nil {
		return nil, nil, err
	}
	if err := r.checkStagePlannerEvidence(ctx, repo, ancestry, inventory, graph); err != nil {
		return nil, nil, err
	}
	provider := ResolveProvider(ancestry.Project, stagePlannerLevel, r.Deps.HelmProviderDefaults)
	if !vendorOverrideModelSatisfied(ancestry.Project, stagePlannerLevel, provider.Vendor, r.Deps.HelmProviderDefaults) {
		return nil, nil, fmt.Errorf("%w: Stage vendor override requires an explicit model", errStagePlanningHeld)
	}
	caps := podjob.DefaultCaps(nil, podjob.JobKindPlanner)
	revision := int64(1)
	if scope.Status.PlannerExecution != nil {
		revision = scope.Status.PlannerExecution.TargetRevision
	}
	base := ancestry.Project.Status.Git.BaseSHA
	var repair *stageadmission.PlannerRepair
	if scope.Spec.Plan != nil {
		repair, base, err = r.stageRepairContext(ctx, repo, scope, ancestry)
		if err != nil {
			return nil, nil, err
		}
		revision = scope.Spec.Plan.Revision + 1
	}
	input, err := stageadmission.NewPlannerInput(scope, ancestry.Project, policy, provider, resolveImage(ancestry.Project, stagePlannerLevel, r.Deps.HelmProviderDefaults), base, revision, pkgdispatch.Caps{WallClockSeconds: int(caps.WallClockSeconds), Iterations: defaultPlannerIterations, InputTokens: 1000000, OutputTokens: 131072}, stagePlannerInputAncestry(ancestry)...)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", errStagePlanningHeld, err)
	}
	input.Repair = repair
	if err := fenceStagePlannerAncestry(ctx, r.APIReader, ancestry); err != nil {
		return nil, nil, err
	}
	return input, ancestry.Project, nil
}

func stagePlannerInputAncestry(ancestry *stageadmission.Ancestry) []stageadmission.TaskInputAncestor {
	result := make([]stageadmission.TaskInputAncestor, 0, len(ancestry.Stages))
	for _, ancestor := range ancestry.Stages {
		result = append(result, stageadmission.TaskInputAncestor{Stage: tidev1.ScopeRef{Kind: stageAccountingKind, Name: ancestor.Name, UID: string(ancestor.UID)}, Parent: ancestor.Spec.ParentRef})
	}
	return result
}

// Use the same hold semantics for root admission, planning and publication.
// The existing Project budget gate handles explicit bypasses. Uncertain
// budget status and individual Stage holds cannot grant a bypass.
func checkStagePlanningConditions(ctx context.Context, ancestry *stageadmission.Ancestry, level, name string) error {
	project := ancestry.Project
	held, _ := checkDispatchHolds(ctx, project, level, name)
	if err := stageadmission.CheckAncestryExecutionHolds(ancestry); err != nil {
		return fmt.Errorf("%w: %w", errStagePlanningHeld, err)
	}
	if c := meta.FindStatusCondition(project.Status.Conditions, tidev1.ConditionBudgetBlocked); c != nil && c.Status == metav1.ConditionUnknown {
		return fmt.Errorf("%w: Project %s has unknown %s", errStagePlanningHeld, project.Name, tidev1.ConditionBudgetBlocked)
	}
	if held {
		return errStagePlanningHeld
	}
	for _, scope := range ancestry.Stages {
		if c := meta.FindStatusCondition(scope.Status.Conditions, tidev1.ConditionBudgetBlocked); c != nil && c.Status != metav1.ConditionFalse {
			return fmt.Errorf("%w: ancestor Stage %s has %s", errStagePlanningHeld, scope.Name, c.Type)
		}
	}
	return nil
}

func (r *StageReconciler) stagePlanningHolds(ctx context.Context, ancestry *stageadmission.Ancestry) error {
	// The local Stage is planning its proposal; only containing proposals must
	// already have current approval. Its own approval gates child admission.
	containing := &stageadmission.Ancestry{Project: ancestry.Project, Stages: ancestry.Stages[:len(ancestry.Stages)-1]}
	if err := stageadmission.CheckRequiredApprovals(containing); err != nil {
		return fmt.Errorf("%w: %w", errStagePlanningHeld, err)
	}
	project := ancestry.Project
	if project.Spec.MCP != nil {
		for _, server := range project.Spec.MCP.Servers {
			if slices.Contains(server.Roles, rolePlanner) {
				return fmt.Errorf("%w: Stage planner MCP authority is not qualified", errStagePlanningHeld)
			}
		}
	}
	if project.Spec.Memory != nil && project.Spec.Memory.Mode != stageMemoryDisabled {
		return fmt.Errorf("%w: Stage memory input binding is not qualified", errStagePlanningHeld)
	}

	if err := checkStagePlanningConditions(ctx, ancestry, stagePlannerLevel, ancestry.Stages[len(ancestry.Stages)-1].Name); err != nil {
		return err
	}
	bypassed := budget.IsStageBudgetBypassed(project, ancestry.Stages[len(ancestry.Stages)-1], time.Now())
	if project.Status.Phase == tidev1.PhaseBudgetExceeded && !bypassed {
		return errStagePlanningHeld
	}
	if budget.IsCapExceededWith(project, r.Deps.Reservations.CapDefaults()) && !bypassed {
		return fmt.Errorf("%w: Project budget cap exceeded", errStagePlanningHeld)
	}
	if err := r.stagePlanningHeadroom(ctx, ancestry, bypassed); err != nil {
		return err
	}
	for _, scope := range ancestry.Stages {
		if scope.Status.PendingRevision != nil && scope.Spec.Plan == nil {
			return fmt.Errorf("%w: pending Stage revision requires recovery", errStagePlanningHeld)
		}
	}
	return nil
}

func fenceStagePlannerAncestry(ctx context.Context, reader client.Reader, ancestry *stageadmission.Ancestry) error {
	objects := make([]client.Object, 0, 1+len(ancestry.Stages))
	objects = append(objects, ancestry.Project)
	for _, scope := range ancestry.Stages {
		objects = append(objects, scope)
	}
	for _, expected := range objects {
		actual := expected.DeepCopyObject().(client.Object)
		if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), actual); err != nil {
			return err
		}
		if actual.GetUID() != expected.GetUID() || actual.GetResourceVersion() != expected.GetResourceVersion() || !actual.GetDeletionTimestamp().IsZero() {
			return fmt.Errorf("planning ancestry changed during verification")
		}
	}
	return nil
}

// Preparation adds an estimate; an admitted attempt already owns its estimate.
// Dispatch must still count all authoritative obligations and current holds.
func (r *StageReconciler) stagePlanningHeadroom(ctx context.Context, ancestry *stageadmission.Ancestry, bypassed bool) error {
	if !r.Deps.Reservations.RecoveryReady() {
		return fmt.Errorf("%w: Project reservation recovery is unavailable", errStagePlanningHeld)
	}
	current := ancestry.Stages[len(ancestry.Stages)-1]
	if e := current.Status.PlannerExecution; e != nil && !e.Settled && e.Reservation != nil {
		admission := budget.StageReservationAdmission{Reader: r.APIReader, Store: r.Deps.Reservations}
		if err := admission.CheckReservedHeadroom(ctx, current, ancestry.Project); err != nil {
			return fmt.Errorf("%w: %v", errStagePlanningHeld, err)
		}
		return nil
	}
	if !bypassed && !r.Deps.Reservations.HasHeadroom(ancestry.Project, r.Deps.ReserveEstimateCents) {
		return fmt.Errorf("%w: Project reservation headroom is unavailable", errStagePlanningHeld)
	}
	return nil
}

// A nil round with no error means single planning. Disabled authoring
// requires a supplied plan. Each advanced strategy needs its own Stage
// configuration and headroom for all candidates, checks and paid reduction.
func (r *StageReconciler) resolveStagePlanningRound(project *tidev1.Project, policy stageadmission.ResolvedPolicy) (*pkgdispatch.StagePlanningRound, error) {
	if err := stageadmission.ValidatePolicy(policy.Policy); err != nil {
		return nil, err
	}
	if policy.Policy == nil || policy.Policy.Planning == nil || policy.Policy.Planning.Enabled == nil || !*policy.Policy.Planning.Enabled {
		return nil, fmt.Errorf("%w: planning is disabled; a supplied plan is required", errStagePlanningHeld)
	}
	planning := policy.Policy.Planning
	if planning.Strategy == nil {
		return nil, fmt.Errorf("%w: %w: missing Stage planning strategy", errStagePlanningHeld, errStageCapabilityUnavailable)
	}
	if *planning.Strategy == "single" {
		return nil, nil
	}
	rails := ResolveTidepoolRails(project, stagePlannerLevel, r.Deps.FanoutDefaults)
	round, err := pkgdispatch.ResolveStagePlanningRound(*planning.Strategy, planning.Candidates,
		r.Deps.GenerateFilterDefaults[stagePlannerLevel], r.Deps.TournamentDefaults[stagePlannerLevel], rails.MaxShape)
	if err != nil {
		return nil, fmt.Errorf("%w: %w: %w", errStagePlanningHeld, errStageCapabilityUnavailable, err)
	}
	if int(round.Candidates) > rails.AggregateCap {
		return nil, fmt.Errorf("%w: Stage planning candidates exceed the aggregate cap", errStagePlanningHeld)
	}
	estimate, err := round.EstimateCents(r.Deps.ReserveEstimateCents)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errStagePlanningHeld, err)
	}
	if project == nil || r.Deps.Reservations == nil || !r.Deps.Reservations.HasHeadroom(project, estimate) {
		return nil, fmt.Errorf("%w: Stage planning round requires %d cents of Project headroom", errStagePlanningHeld, estimate)
	}
	return round, nil
}
