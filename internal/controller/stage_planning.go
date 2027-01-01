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

// The Project's own limits win over the installation's time for an endpoint.
func (r *StageReconciler) stagePlannerCaps(project *tidev1.Project, provider pkgdispatch.ProviderSpec) *tidev1.Caps {
	caps := podjob.DefaultCaps(nil, podjob.JobKindPlanner)
	caps.Iterations = defaultPlannerIterations
	if seconds := r.Deps.StagePlannerWallSeconds[provider.EndpointRef]; provider.Endpoint != nil && seconds > 0 {
		caps.WallClockSeconds = seconds
	}
	limits := runLimits(project, stagePlannerLevel)
	if limits.WallClockSeconds > 0 {
		caps.WallClockSeconds = limits.WallClockSeconds
	}
	if limits.Iterations > 0 {
		caps.Iterations = limits.Iterations
	}
	return caps
}

var errStagePlanningHeld = errors.New("stage planning preparation held")

var errStageCapabilityUnavailable = errors.New("stage capability unavailable")

func (r *StageReconciler) reconcileStagePlannerIntent(ctx context.Context, scope *tidev1.Stage) (ctrl.Result, error) {
	condition := metav1.Condition{Type: "PlannerIntentReady", Status: metav1.ConditionFalse, Reason: "PlannerIntentHeld", ObservedGeneration: scope.Generation}
	var workErr error
	if scope.Spec.Plan != nil {
		condition.Reason = "PlanAlreadySupplied"
		condition.Message = "This Stage already has a plan; authoring preparation is not required"
	} else {
		workErr = r.prepareStagePlannerIntent(ctx, scope)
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
	if fresh.UID != scope.UID || !fresh.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, fmt.Errorf("stage changed during planning preparation")
	}
	if workErr == nil && fresh.Generation != scope.Generation {
		return ctrl.Result{}, stageadmission.ObservationChanged("stage changed during planning preparation")
	}
	before := fresh.DeepCopy()
	condition.ObservedGeneration = fresh.Generation
	meta.SetStatusCondition(&fresh.Status.Conditions, condition)
	if !reflect.DeepEqual(before.Status, fresh.Status) {
		if err := r.Status().Update(ctx, &fresh); err != nil {
			return ctrl.Result{}, err
		}
	}
	return stagePlannerIntentResult(workErr)
}

// errStagePinsMoved ends the reconcile that moved a Stage's pins. The next one
// plans from the changed Stage.
var errStagePinsMoved = stageadmission.Wait("PrerequisiteMoved", time.Second, errors.New("the Stage now waits for the revision that replaced the one it named"))

// stagePlannerIntentResult returns a planning preparation outcome for the
// reconcile exit. A planning hold names its detail as a second cause, so it is
// re-declared as one outcome; Lease contention is already one.
func stagePlannerIntentResult(workErr error) (ctrl.Result, error) {
	if _, ok := stageadmission.OutcomeOf(workErr); ok {
		return ctrl.Result{}, workErr
	}
	if errors.Is(workErr, errStagePlanningHeld) && !errors.Is(workErr, stageadmission.ErrAdmissionLeaseBusy) {
		reason := "PlanningHeld"
		if errors.Is(workErr, errStageCapabilityUnavailable) {
			reason = "CapabilityUnavailable"
		}
		return ctrl.Result{}, stageadmission.Wait(reason, 30*time.Second, workErr)
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, workErr
}

func (r *StageReconciler) prepareStagePlannerIntent(ctx context.Context, scope *tidev1.Stage) error {
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err != nil {
		return err
	}
	// A planner waiting for an accepted sibling must leave the Project
	// lease available to that sibling. If a pin could move, or classification
	// is ambiguous, retain the normal leased path and all of its guards.
	if pending := stageadmission.CheckPendingPlanningPrerequisites(ctx, r.APIReader, scope, ancestry); errors.Is(pending, stageadmission.ErrStageAcceptancePending) {
		if moved, moveErr := stageadmission.MovePins(ctx, r.APIReader, ancestry.Project, scope.DeepCopy()); moveErr == nil && !moved {
			return fmt.Errorf("%w: %w", errStagePlanningHeld, pending)
		}
	}
	lease, err := acquireStageWork(ctx, "planner-preparation", r.APIReader, r.Client, ancestry.Project)
	if err != nil {
		return err
	}
	return lease.Run(ctx, func(workCtx context.Context) error {
		repo, err := r.stageRepository(scope)
		if err != nil {
			return err
		}
		// Work it waits for may have been replaced since the parent sealed.
		moved := scope.DeepCopy()
		if changed, err := stageadmission.MovePins(workCtx, r.APIReader, ancestry.Project, moved); err != nil {
			return err
		} else if changed && r.StageAdmissionEnabled {
			if err := lease.CheckProject(workCtx, ancestry.Project); err != nil {
				return err
			}
			if err := r.Patch(workCtx, moved, client.MergeFromWithOptions(scope, client.MergeFromWithOptimisticLock{})); err != nil {
				return err
			}
			return errStagePinsMoved
		}
		// A manager restart with dispatch disabled can observe a later
		// requested slot. Rebuild that slot and revalidate its original inputs.
		// Requested plan changes start a new slot after the settled one.
		var position *stageadmission.PlannerRoundStep
		requested := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
		attempt := int32(1)
		if e := scope.Status.PlannerExecution; e != nil {
			retained, err := stageadmission.ReadPlannerExecutionInput(workCtx, repo, scope)
			if err != nil {
				return err
			}
			if stageadmission.PlanChangesPending(scope) && !stageadmission.AnswersPlanChanges(scope, retained) {
				attempt = e.Attempt + 1
			} else {
				position, requested, attempt = retained.Round, e.RequestedAt, e.Attempt
			}
		}
		input, project, err := r.stagePlannerInputAt(workCtx, repo, scope, position, requested.Time)
		if err != nil {
			return err
		}
		writer := r.stageIntentWriter(repo, project, lease, requested.Time)
		_, err = writer.Ensure(workCtx, scope, input, attempt, requested)
		return err
	})
}

// The requested time is the one the writer records; a repair slot pins its cap to it.
func (r *StageReconciler) stageIntentWriter(repo *gogit.Repository, project *tidev1.Project, lease *stageadmission.AdmissionLease, requested time.Time) stageadmission.PlannerIntentWriter {
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	return stageadmission.PlannerIntentWriter{Reader: r.APIReader, Status: r.Status(), Repository: repo, AuthorName: name, AuthorEmail: email, Check: func(checkCtx context.Context, current *tidev1.Stage, expected *stageadmission.PlannerInput) error {
		if err := lease.CheckProject(checkCtx, project); err != nil {
			return err
		}
		actual, owner, err := r.stagePlannerInputAt(checkCtx, repo, current, expected.Round, requested)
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
		if err := stageadmission.FenceVersion("stage planning inputs changed during preparation", project, owner, string(a) == string(b)); err != nil {
			return err
		}
		return lease.CheckProject(checkCtx, project)
	}}
}

func (r *StageReconciler) stagePlannerInput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (*stageadmission.PlannerInput, *tidev1.Project, error) {
	var requested time.Time
	if p := scope.Status.PlannerExecution; p != nil {
		requested = p.RequestedAt.Time
	}
	return r.stagePlannerInputAt(ctx, repo, scope, nil, requested)
}

// requested is when the slot is, or was, requested; only a repair reads it.
func (r *StageReconciler) stagePlannerInputAt(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, position *stageadmission.PlannerRoundStep, requested time.Time) (*stageadmission.PlannerInput, *tidev1.Project, error) {
	admission, err := stageadmission.ReadContainingAdmission(ctx, r.APIReader, repo, scope)
	if err != nil {
		return nil, nil, err
	}
	ancestry := admission.Ancestry

	if err := r.stagePlanningHolds(ctx, ancestry); err != nil {
		return nil, nil, err
	}
	policy := stageadmission.ResolvePolicy(ancestry.PolicyLayers()...)
	// Charge the full estimate only on entry. A replay or continuation
	// already includes settled charges and current authoritative reservations.
	var round *pkgdispatch.StagePlanningRound
	if position == nil {
		round, err = r.resolveStagePlanningRound(ancestry.Project, policy)
	} else {
		round, err = r.stageRoundConfig(ancestry.Project, policy)
	}
	if err != nil {
		return nil, nil, err
	}
	inventory, graph := admission.Inventory, admission.Graph
	if err := checkStagePlannerCapacity(ancestry, inventory, graph); err != nil {
		return nil, nil, err
	}
	if err := r.checkStagePlannerEvidence(ctx, repo, ancestry, inventory, graph); err != nil {
		return nil, nil, err
	}
	if _, err := r.Deps.HelmProviderDefaults.WorkerEnvironments.verifier(ancestry.Project, nil, ""); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", errStagePlanningHeld, err)
	}
	provider := ResolveProvider(ancestry.Project, stagePlannerLevel, r.Deps.HelmProviderDefaults)
	if !vendorOverrideModelSatisfied(ancestry.Project, stagePlannerLevel, provider.Vendor, r.Deps.HelmProviderDefaults) {
		return nil, nil, fmt.Errorf("%w: Stage vendor override requires an explicit model", errStagePlanningHeld)
	}
	caps := r.stagePlannerCaps(ancestry.Project, provider)
	revision := int64(1)
	if scope.Status.PlannerExecution != nil {
		revision = scope.Status.PlannerExecution.TargetRevision
	}
	// The planner reads the accepted work that its Stage waited for.
	base, err := stageadmission.PlanningBase(ctx, r.APIReader, repo, ancestry)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: planning base: %w", errStagePlanningHeld, err)
	}
	var repair *stageadmission.PlannerRepair
	var changes *stageadmission.PlannerChanges
	if stageadmission.PlanChangesPending(scope) {
		// None of the refused plan's work started, so there is nothing of it to read.
		changes, err = stageadmission.NewPlannerChanges(ctx, repo, scope)
		if err != nil {
			return nil, nil, err
		}
		revision = scope.Spec.Plan.Revision + 1
	} else if scope.Spec.Plan != nil {
		repair, base, err = r.stageRepairContext(ctx, repo, scope, ancestry)
		if err != nil {
			return nil, nil, err
		}
		revision = scope.Spec.Plan.Revision + 1
		if caps.WallClockSeconds, err = stageRepairPlannerWorkerSeconds(ctx, repo, scope, repair.LoopID, caps.WallClockSeconds, requested); err != nil {
			return nil, nil, err
		}
	}
	input, err := stageadmission.NewPlannerInput(scope, ancestry.Project, policy, provider, resolveImage(ancestry.Project, stagePlannerLevel, r.Deps.HelmProviderDefaults), base, revision, pkgdispatch.Caps{WallClockSeconds: int(caps.WallClockSeconds), Iterations: int(caps.Iterations), InputTokens: defaultInputTokens, OutputTokens: defaultOutputTokens, FinishSeconds: int(runLimits(ancestry.Project, stagePlannerLevel).FinishSeconds)}, stagePlannerInputAncestry(ancestry)...)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %v", errStagePlanningHeld, err)
	}
	input.Repair, input.Changes = repair, changes
	if round != nil {
		if err := r.bindPlanningSlot(ctx, repo, scope, ancestry.Project, input, round, position, requested); err != nil {
			return nil, nil, err
		}
	}
	if err := fenceStagePlannerAncestry(ctx, r.APIReader, ancestry); err != nil {
		return nil, nil, err
	}
	return input, ancestry.Project, nil
}

func (r *StageReconciler) bindPlanningSlot(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput, config *pkgdispatch.StagePlanningRound, position *stageadmission.PlannerRoundStep, requested time.Time) error {
	var prior []string
	if position != nil {
		prior = position.Prior
	}
	step, err := stageadmission.NewPlannerRoundStep(input, *config, prior)
	if err != nil {
		return err
	}
	input.Round = step
	provider, image, caps, err := r.resolveStageOutcomeRuntime(project, scope)
	if err != nil {
		return fmt.Errorf("%w: %w: review runtime: %w", errStagePlanningHeld, errStageCapabilityUnavailable, err)
	}
	if step.Slot.Role == pkgdispatch.StagePlanningReducer {
		if position != nil && position.Merge != nil {
			step.Merge = slices.Clone(position.Merge)
			return nil
		}
		return input.BindPlannerMerge(ctx, repo)
	}
	if step.Slot.Role != "verifier" {
		return nil
	}
	if panel := config.Panel; panel != nil && len(panel.Seats) > 0 {
		seat := panel.Seats[step.Slot.Seat-1]
		if seat.Vendor == "" {
			seat.Vendor = provider.Vendor
		}
		if seat.Model == "" {
			if seat.Vendor != provider.Vendor {
				return fmt.Errorf("%w: tournament vendor override requires a model", errStagePlanningHeld)
			}
			seat.Model = provider.Model
		}
		provider = resolveVerifierSeatProvider(project, stagePlannerLevel, seat, r.Deps.HelmProviderDefaults)
		if err := stageadmission.ValidateProvider(scope.Namespace, provider); err != nil {
			return fmt.Errorf("%w: invalid panel runtime: %w", errStagePlanningHeld, err)
		}
	}
	input.Provider, input.Image, input.Caps = provider, image, caps
	if input.Repair != nil {
		// A review has its own limit, and it joins the same window as the planner.
		seconds, err := stageRepairPlannerWorkerSeconds(ctx, repo, scope, input.Repair.LoopID, int32(caps.WallClockSeconds), requested)
		if err != nil {
			return err
		}
		input.Caps.WallClockSeconds = int(seconds)
	}
	if position != nil && position.Review != nil {
		// Ensure checks the entire archive independently. Rebuilding
		// mutable policy and runtime here needs no second archive walk.
		review := *position.Review
		step.Review = &review
		return nil
	}
	return input.BindPlannerReview(ctx, repo)
}

func stagePlannerInputAncestry(ancestry *stageadmission.Ancestry) []stageadmission.TaskInputAncestor {
	result := make([]stageadmission.TaskInputAncestor, 0, len(ancestry.Stages))
	for _, ancestor := range ancestry.Stages {
		result = append(result, stageadmission.TaskInputAncestor{Stage: tidev1.ScopeRef{Kind: stageKind, Name: ancestor.Name, UID: string(ancestor.UID)}, Parent: ancestor.Spec.ParentRef})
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
		if err := stageadmission.FenceVersion("planning ancestry changed during verification", expected, actual, actual.GetDeletionTimestamp().IsZero()); err != nil {
			return err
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
	round, err := r.stageRoundConfig(project, policy)
	if err != nil || round == nil {
		return round, err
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

func (r *StageReconciler) stageRoundConfig(project *tidev1.Project, policy stageadmission.ResolvedPolicy) (*pkgdispatch.StagePlanningRound, error) {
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
	return round, nil
}

// retryInitialPlanner uses the original immutable input. The intent writer
// rebuilds and compares it under the admission lease, including the worker,
// limits, policy and planning base. The normal dispatcher still owns every
// reservation, hold and Job. No plan, approval or charge is carried forward.
func (r *StageReconciler) retryInitialPlanner(ctx context.Context, scope *tidev1.Stage) (ctrl.Result, error) {
	if !r.StageAdmissionEnabled || !r.PlannerDispatchEnabled {
		return ctrl.Result{}, stageadmission.Wait("PlannerDispatchDisabled", 30*time.Second, errors.New("planner retry waits for Stage admission and dispatch"))
	}
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err != nil {
		return ctrl.Result{}, err
	}
	lease, err := acquireStageWork(ctx, "planner-preparation", r.APIReader, r.Client, ancestry.Project)
	if err != nil {
		return stagePlannerIntentResult(err)
	}
	err = lease.Run(ctx, func(workCtx context.Context) error {
		repo, err := r.stageRepository(scope)
		if err != nil {
			return err
		}
		if ancestry.Project.Status.Budget.PendingUsage != nil {
			return stageadmission.Wait("PlanningHeld", 30*time.Second, errors.New("planner retry waits for pending accounting"))
		}
		if _, _, err = stageadmission.ReadPlannerExecutionSettlement(workCtx, repo, scope); err != nil {
			return err
		}
		original, err := stageadmission.ReadPlannerExecutionInput(workCtx, repo, scope)
		if err != nil {
			return err
		}
		requested := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
		writer := r.stageIntentWriter(repo, ancestry.Project, lease, requested.Time)
		_, err = writer.Ensure(workCtx, scope, original, scope.Status.PlannerExecution.Attempt+1, requested)
		return err
	})
	if err != nil {
		return stagePlannerIntentResult(err)
	}
	return ctrl.Result{RequeueAfter: time.Second}, nil
}
