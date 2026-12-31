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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// A repairable evaluator has already stopped and settled. Read the original
// policy even when further work is disabled or a desired policy has changed.
func (r *StageReconciler) reconcileStageRepair(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, out dispatch.EnvelopeOut) (ctrl.Result, error) {
	wait := ctrl.Result{RequeueAfter: 30 * time.Second}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope)
	if err != nil {
		return wait, err
	}
	e := scope.Status.VerificationExecution
	maximum := input.Subject.Policy.VerificationAttempts()
	if e.Attempt >= maximum {
		reason := stageadmission.StageRepairExhaustedReason
		if p := input.Subject.Policy.Policy.Verification; p != nil && p.OnExhaustion != nil && *p.OnExhaustion == "requireApproval" {
			reason = stageadmission.StageRepairApprovalRequiredReason
		}
		return wait, r.recordStageRepair(ctx, scope, reason, fmt.Sprintf("Evaluation %d of %d requires repair. Review the findings for %s", e.Attempt, maximum, e.ID))
	}
	if isStageRepairPlanner(scope) {
		p := scope.Status.PlannerExecution
		if p.Settled && p.State == stageExecutionCompleted {
			if scope.Status.AdmittedRevision != nil && scope.Status.AdmittedRevision.Key.Revision == p.TargetRevision {
				return r.reconcileStageOutcomeIntent(ctx, scope)
			}
			return ctrl.Result{RequeueAfter: time.Second}, r.publishRecoveredStagePlan(ctx, scope)
		}
		if stagePlannerFailed(scope) {
			return ctrl.Result{}, r.holdFailedStagePlanner(ctx, scope)
		}
		if p.DispatchStartedAt != nil {
			// Recovery and settlement must run even when new dispatch is disabled.
			if handled, result, err := r.reconcileStagePlannerDispatch(ctx, scope); handled || err != nil {
				return result, err
			}
			if !p.Settled {
				if handled, err := r.recoverStagePlannerOutput(ctx, scope); handled || err != nil {
					return ctrl.Result{RequeueAfter: time.Second}, err
				}
				if handled, err := r.recoverMissingStageJob(ctx, scope); handled || err != nil {
					return wait, err
				}
			}
			return wait, r.recordStageRepair(ctx, scope, "StageRepairPlanning", fmt.Sprintf("Repair planner %s is %s", p.ID, p.State))
		}
	}
	if !r.StageAdmissionEnabled || !r.PlannerDispatchEnabled || !r.OutcomeDispatchEnabled {
		return wait, r.recordStageRepair(ctx, scope, "StageRepairDisabled", "Repair requires Stage admission, planning and outcome dispatch")
	}
	// Without an actionable cause there is no write to admit. Keep observing
	// the original result without acquiring a writer lease or spending attempts.
	// A retained planner still needs normal recovery and settlement.
	if !isStageRepairPlanner(scope) {
		if _, causeErr := stageadmission.SupportedRepairCauses(out, string(scope.UID), nil, 10, repairFindingsMaxSummaryBytes); causeErr != nil {
			return wait, r.recordStageRepair(ctx, scope, "RepairEvidenceHeld", causeErr.Error())
		}
	}
	lease, err := acquireStageWork(ctx, "stage-repair", r.APIReader, r.Client, project)
	if err == stageadmission.ErrAdmissionLeaseBusy { //nolint:errorlint // joined release failures must surface
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}
	if err != nil {
		return wait, err
	}
	err = lease.Run(ctx, func(ctx context.Context) error {
		prepared, err := r.prepareStageRepair(ctx, repo, scope, project, lease)
		if err != nil {
			return err
		}
		if !isStageRepairPlanner(scope) {
			return r.recordStageRepair(ctx, prepared, "StageRepairRequested", fmt.Sprintf("Evaluation %d of %d requires repair. Planner %s targets revision %d", e.Attempt, maximum, prepared.Status.PlannerExecution.ID, prepared.Status.PlannerExecution.TargetRevision))
		}
		_, _, err = r.dispatchStagePlannerWithLease(ctx, prepared, r.SharedPVCName, lease)
		return err
	})
	if err != nil {
		return wait, errors.Join(err, r.recordStageRepair(ctx, scope, "StageRepairHeld", err.Error()))
	}
	return ctrl.Result{RequeueAfter: time.Second}, nil
}

// A repair planner joins the original verification window, so its worker cap
// fits what remains of it when the repair is requested, with Job grace and
// bounded activation headroom, as a Task check's does. The retained request
// pins the cap, so every rederivation of the same repair input agrees. The
// evaluation's finish is no pin: settlement trails it by an unbounded delay
// that would consume the activation headroom and park a repair the window
// still holds. Desired policy cannot enlarge the window; one without room parks.
func stageRepairPlannerWorkerSeconds(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, loopID string, defaultSeconds int32, requested time.Time) (int32, error) {
	if requested.IsZero() {
		return 0, fmt.Errorf("repair planner requires its requested clock")
	}
	_, settlement, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, scope)
	if err != nil {
		return 0, err
	}
	finished := settlement.Execution.FinishedAt
	if finished == nil {
		return 0, fmt.Errorf("repair requires the settled evaluation's finish time")
	}
	if requested.Before(finished.Time) {
		return 0, fmt.Errorf("repair requested before its evaluation finished")
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope)
	if err != nil {
		return 0, err
	}
	worker, err := stageRepairWindowWorkerSeconds(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, input.Subject.Stage, loopID, requested, int64(defaultSeconds), "planner")
	return int32(worker), err
}

// stageRepairWindowWorkerSeconds is the lesser of a repair member's default
// worker cap and what the retained original verification window leaves at the
// pinned instant, less Job grace and activation headroom of at most the
// activation window and a quarter of the remainder.
func stageRepairWindowWorkerSeconds(ctx context.Context, repo *gogit.Repository, namespace string, project, owner tidev1.ScopeRef, loopID string, at time.Time, defaultSeconds int64, role string) (int64, error) {
	loop, err := stageadmission.ReadVerificationLoop(ctx, repo, namespace, project, owner, loopID)
	if err != nil {
		return 0, err
	}
	first := loop.Members()[0]
	initial, err := stageadmission.ReadOutcomeCheckInputArtifact(ctx, repo, owner, first.Input)
	if err != nil {
		return 0, err
	}
	verification := initial.Subject.Policy.Policy.Verification
	if verification == nil || verification.MaxDuration == nil || verification.MaxDuration.Duration <= 0 {
		return 0, fmt.Errorf("repair window lacks its original finite duration")
	}
	if at.Before(first.RequestedAt.Time) {
		return 0, fmt.Errorf("repair %s precedes its original window", role)
	}
	return stageRepairWindowWorker(first.RequestedAt.Add(verification.MaxDuration.Duration), at, defaultSeconds, role)
}

func stageRepairWindowWorker(deadline, at time.Time, defaultSeconds int64, role string) (int64, error) {
	seconds := int64(deadline.Sub(at) / time.Second)
	activation := min(int64(stageJobActivationWindow/time.Second), max(int64(0), seconds/4))
	worker := seconds - podjob.DefaultWallClockGraceSeconds - activation
	if worker < 1 {
		return 0, stageadmission.Park(stageadmission.VerificationLoopExhaustedReason, fmt.Errorf("repair %s cannot fit the remaining original verification window", role))
	}
	return min(defaultSeconds, worker), nil
}

// A repair Task executor joins the original verification window as its planner
// does. The intent's requested time pins the cap once, so every rederivation of
// the same input agrees; loop admission still parks an executor that no longer
// fits at dispatch. A retained input carrying the uncapped default, written
// before this rule, stays verifiable and remains subject to that admission.
func (r *TaskReconciler) stageRepairTaskExecutorCaps(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, caps dispatch.Caps, requested time.Time) (dispatch.Caps, error) {
	ref := task.Spec.StageRef
	if ref == nil || ref.Revision < 2 {
		return caps, nil
	}
	if e := task.Status.StageExecution; e != nil {
		stored, err := stageadmission.ReadTaskExecutionInput(ctx, repo, task)
		if err != nil {
			return dispatch.Caps{}, err
		}
		if reflect.DeepEqual(stored.Caps, caps) {
			return caps, nil
		}
		requested = e.RequestedAt.Time
	}
	return r.stageRepairTaskWindowCaps(ctx, repo, task, caps, requested, "Task executor")
}

// stageRepairTaskWindowCaps fits a repair Task member's worker cap to what the
// original verification window leaves at the member's pinned requested time.
// A Task outside a repair plan keeps its caps.
func (r *TaskReconciler) stageRepairTaskWindowCaps(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, caps dispatch.Caps, requested time.Time, role string) (dispatch.Caps, error) {
	ref := task.Spec.StageRef
	if ref == nil || ref.Revision < 2 {
		return caps, nil
	}
	if requested.IsZero() {
		return dispatch.Caps{}, fmt.Errorf("repair %s cap requires its requested clock", role)
	}
	var parent tidev1.Stage
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: ref.Name}, &parent); err != nil {
		return dispatch.Caps{}, err
	}
	plan := parent.Spec.Plan
	if string(parent.UID) != ref.UID || plan == nil || plan.Revision != ref.Revision {
		return dispatch.Caps{}, fmt.Errorf("repair Task has no matching parent")
	}
	if plan.Artifact.ExecutionID == "" {
		return caps, nil
	}
	if plan.Artifact.SourceUID != ref.UID {
		return dispatch.Caps{}, fmt.Errorf("repair Task has no matching parent")
	}
	planner, err := stageadmission.PlanRepairInput(ctx, repo, &parent)
	if err != nil {
		return dispatch.Caps{}, err
	}
	if planner == nil {
		return caps, nil
	}
	if parent.Status.PlannerExecution == nil || parent.Status.PlannerExecution.ID != plan.Artifact.ExecutionID {
		return dispatch.Caps{}, fmt.Errorf("repair Task parent changed")
	}
	worker, err := stageRepairWindowWorkerSeconds(ctx, repo, parent.Namespace, parent.Spec.ProjectRef, planner.Stage, planner.Repair.LoopID, requested, int64(caps.WallClockSeconds), role)
	if err != nil {
		return dispatch.Caps{}, err
	}
	caps.WallClockSeconds = int(worker)
	return caps, nil
}

// resolveStageTaskExecutorRuntime is resolveStageTaskRuntime with a repair
// Task's executor cap fitted to the original verification window.
func (r *TaskReconciler) resolveStageTaskExecutorRuntime(ctx context.Context, repo *gogit.Repository, project *tidev1.Project, task *tidev1.Task, requested time.Time) (dispatch.ProviderSpec, string, dispatch.Caps, error) {
	provider, image, caps, err := resolveStageTaskRuntime(project, task, r.Deps.HelmProviderDefaults)
	if err != nil {
		return provider, image, caps, err
	}
	caps, err = r.stageRepairTaskExecutorCaps(ctx, repo, task, caps, requested)
	return provider, image, caps, err
}

func isStageRepairPlanner(scope *tidev1.Stage) bool {
	p, e := scope.Status.PlannerExecution, scope.Status.VerificationExecution
	return p != nil && e != nil && p.TargetRevision-1 == e.TargetRevision
}

func (r *StageReconciler) recordStageRepair(ctx context.Context, scope *tidev1.Stage, reason, message string) error {
	before := scope.DeepCopy()
	condition := metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: reason, Message: message, ObservedGeneration: scope.Generation}
	if !meta.SetStatusCondition(&scope.Status.Conditions, blockedVerificationReadiness(scope.Status.Conditions, condition)) {
		return nil
	}
	return r.Status().Patch(ctx, scope, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}

// Recheck the same sealed work, exact original failure and stopped workers
// before each replacement write and through the standard planner admission.
func (r *StageReconciler) stageRepairContext(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, ancestry *stageadmission.Ancestry) (*stageadmission.PlannerRepair, string, error) {
	e := scope.Status.VerificationExecution
	if !r.StageAdmissionEnabled || !r.OutcomeDispatchEnabled || !r.PlannerDispatchEnabled || e == nil || e.State != stageExecutionCompleted || !e.Settled || e.Output == nil || scope.Status.AdmittedRevision == nil || e.Revision != scope.Status.AdmittedRevision.Key || e.Revision.Revision != scope.Spec.Plan.Revision {
		return nil, "", fmt.Errorf("repair requires a settled current evaluation and enabled dispatch")
	}
	if err := stageadmission.CheckRequiredApprovals(ancestry); err != nil {
		return nil, "", err
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope)
	if err != nil {
		return nil, "", err
	}
	subject, err := stageadmission.ReadOutcomeSubject(ctx, r.APIReader, repo, scope)
	if err != nil {
		return nil, "", err
	}
	if !reflect.DeepEqual(input.Subject, subject) || e.Attempt >= input.Subject.Policy.VerificationAttempts() {
		return nil, "", fmt.Errorf("repair subject changed or quality attempts exhausted")
	}
	if _, _, err = stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, scope); err != nil {
		return nil, "", err
	}
	out, err := stageadmission.ReadOutcomeOutput(ctx, repo, scope, *e.Output)
	if err != nil {
		return nil, "", err
	}
	if out.Verdict == nil || out.Verdict.Verdict != dispatch.VerdictRepairable || out.StageOutcomeCheck == nil {
		return nil, "", fmt.Errorf("repair requires authenticated independent findings")
	}
	if err := r.checkStageOutcomeOutputStopped(ctx, scope); err != nil {
		return nil, "", err
	}
	if err := r.checkStageAcceptedOutcomeJob(ctx, scope, input); err != nil {
		return nil, "", err
	}
	if err := r.checkStageRepairProducer(ctx, repo, scope, subject.Stage); err != nil {
		return nil, "", err
	}
	return repairForSubject(ctx, repo, scope, subject, out)
}
func repairForSubject(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, subject *stageadmission.OutcomeSubject, out dispatch.EnvelopeOut) (*stageadmission.PlannerRepair, string, error) {
	e := scope.Status.VerificationExecution
	loopID := e.ID
	if e.Attempt > 1 {
		_, producer, err := stageadmission.ReadPlannerSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, subject.Stage, subject.Scope.PriorPlan.Artifact.ExecutionID)
		if err != nil {
			return nil, "", err
		}
		stored, err := stageadmission.ReadPlannerInputArtifact(ctx, repo, subject.Stage, producer.Execution.Input)
		if err != nil {
			return nil, "", err
		}
		if stored.Repair == nil {
			return nil, "", fmt.Errorf("subsequent repair is missing its original planner association")
		}
		loopID = stored.Repair.LoopID
	}
	if isStageRepairPlanner(scope) {
		previous, readErr := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
		if readErr != nil {
			return nil, "", readErr
		}
		if previous.Repair != nil && len(previous.Repair.Findings) > 0 && previous.Repair.Findings[0].Cause == nil {
			return &stageadmission.PlannerRepair{LoopID: loopID, Outcome: *e.Output, Findings: stageRepairFindings(out)}, subject.BaseCommit, nil
		}
	}
	findings, err := stageadmission.SupportedRepairCauses(out, subject.Stage.UID, nil, 10, repairFindingsMaxSummaryBytes)
	if err != nil {
		return nil, "", err
	}
	return &stageadmission.PlannerRepair{LoopID: loopID, Outcome: *e.Output, Findings: findings}, subject.BaseCommit, nil
}

func (r *StageReconciler) checkStageRepairProducer(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, owner tidev1.ScopeRef) error {
	id := scope.Spec.Plan.Artifact.ExecutionID
	if id == "" {
		return fmt.Errorf("repair of a supplied plan requires parent rescope")
	}
	_, archive, err := stageadmission.ReadPlannerSettlement(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, owner, id)
	if err != nil {
		return err
	}
	if !isStageRepairPlanner(scope) && !reflect.DeepEqual(scope.Status.PlannerExecution, &archive.Execution) {
		// Filter rounds end with a review. The plan belongs to the elected
		// candidate, so authenticate the full selection before replacing it.
		if scope.Status.PlannerExecution == nil {
			return fmt.Errorf("repair predecessor differs from planner settlement")
		}
		input, err := stageadmission.ReadPlannerInputArtifact(ctx, repo, owner, archive.Execution.Input)
		if err != nil {
			return err
		}
		if err := stageadmission.ValidatePlanningRoundPlan(ctx, repo, scope, scope.Spec.Plan, input.Policy); err != nil {
			return err
		}
		if err := r.checkStagePlannerSettlementStopped(ctx, scope); err != nil {
			return err
		}
	}
	prior := scope.DeepCopy()
	prior.Status.PlannerExecution = archive.Execution.DeepCopy()
	return r.checkStagePlannerSettlementStopped(ctx, prior)
}

// stageCommandFinding says why a command failed. Evidence from before the output was
// kept names the command alone, as a repair that is under way was told.
func stageCommandFinding(kind string, result dispatch.StageTaskCommandResult) dispatch.Finding {
	if result.OutputTail == "" {
		return dispatch.Finding{Evidence: kind + ": " + result.Command}
	}
	return dispatch.Finding{Evidence: stageadmission.FailedCommandCause(kind, result, repairFindingsMaxSummaryBytes)}
}

func stageRepairFindings(out dispatch.EnvelopeOut) []dispatch.RepairFinding {
	result := out.StageOutcomeCheck
	findings := make([]dispatch.Finding, 0, len(result.Criteria)+1)
	if result.NoWork != nil && result.NoWork.Verdict == dispatch.VerdictRepairable {
		findings = append(findings, dispatch.Finding{Evidence: "No work rejected: " + result.NoWork.Reason})
	}
	for _, criterion := range result.Criteria {
		if criterion.Verdict == dispatch.VerdictRepairable {
			findings = append(findings, dispatch.Finding{Evidence: criterion.ID + ": " + criterion.Reason})
		}
	}
	for _, command := range result.Commands {
		if command.ExitCode != 0 {
			findings = append(findings, stageCommandFinding("Failed check", command))
		}
	}
	if gate := result.IntegrationGateResult; gate != nil && gate.ExitCode != 0 {
		findings = append(findings, stageCommandFinding("Failed integration gate", *gate))
	}
	findings = append(findings, out.Verdict.Findings...)
	if bounded := stageadmission.BoundRepairFindings(findings, repairFindingsMaxSummaryBytes); len(bounded) != 0 {
		return bounded
	}
	return stageadmission.BoundRepairFindings([]dispatch.Finding{{Evidence: "Independent evaluation requested repair. " + out.Verdict.Summary}}, repairFindingsMaxSummaryBytes)
}

func (r *StageReconciler) repairAccounting(repo *gogit.Repository, lease *stageadmission.AdmissionLease) budget.StageVerificationLoopAccounting {
	return budget.StageVerificationLoopAccounting{Reader: r.APIReader, Repository: repo, Store: r.Deps.Reservations, Now: r.stageOutcomeNow, WorkerGraceSeconds: new(int64(podjob.DefaultWallClockGraceSeconds)),
		Check: func(ctx context.Context, p *tidev1.Project, _ *tidev1.Stage) error { return lease.CheckProject(ctx, p) }}
}

func (r *StageReconciler) prepareStageRepair(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) (*tidev1.Stage, error) {
	var position *stageadmission.PlannerRoundStep
	requested := metav1.NewTime(r.stageOutcomeNow().UTC().Truncate(time.Second))
	if isStageRepairPlanner(scope) {
		retained, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
		if err != nil {
			return nil, err
		}
		position = retained.Round
		requested = scope.Status.PlannerExecution.RequestedAt
	}
	input, owner, err := r.stagePlannerInputAt(ctx, repo, scope, position, requested.Time)
	if err != nil {
		return nil, err
	}
	attempt := int32(1)
	if p := scope.Status.PlannerExecution; p != nil {
		attempt = p.Attempt
		if !isStageRepairPlanner(scope) {
			attempt++
		}
	}
	if owner.ResourceVersion != project.ResourceVersion {
		return nil, fmt.Errorf("repair authority changed")
	}
	return r.ensureStageRepairSlot(ctx, repo, scope, project, lease, input, attempt, requested)
}

// Record every paid slot before reservation, including reviews and merges.
// Replaying a lost write uses the same immutable position in the original loop.
// The requested time pins the slot's worker cap and becomes its receipt's.
func (r *StageReconciler) ensureStageRepairSlot(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease, input *stageadmission.PlannerInput, attempt int32, requested metav1.Time) (*tidev1.Stage, error) {
	if input.Repair == nil {
		return nil, fmt.Errorf("repair authority changed")
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	check := func(ctx context.Context, current *tidev1.Stage, expected *stageadmission.PlannerInput) error {
		actual, p, err := r.stagePlannerInputAt(ctx, repo, current, expected.Round, requested.Time)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(actual, expected) || p.ResourceVersion != project.ResourceVersion {
			return fmt.Errorf("repair inputs changed before intent")
		}
		if !isStageRepairPlanner(current) {
			view, err := r.repairAccounting(repo, lease).Read(ctx, current, expected.Repair.LoopID)
			if err != nil {
				return err
			}
			estimate := r.Deps.ReserveEstimateCents
			if endpoint := expected.Provider.Endpoint; endpoint != nil {
				estimate = max(estimate, endpoint.ReserveCents)
			}
			// Live reservations can still be released; settled charges and
			// elapsed time only grow, so a repair they exclude is parked.
			if view.ReservedCents != 0 {
				return stageadmission.Wait("VerificationLoopReserved", 30*time.Second, errors.New("repair awaits release of original loop reservations"))
			}
			if view.BudgetCents != nil && *view.BudgetCents-view.SettledCents < estimate || view.Remaining < time.Duration(expected.Caps.WallClockSeconds+podjob.DefaultWallClockGraceSeconds)*time.Second {
				return stageadmission.Park(stageadmission.VerificationLoopExhaustedReason, errors.New("repair exceeds remaining original budget or duration"))
			}
		}
		return lease.CheckProject(ctx, p)
	}
	writer := stageadmission.PlannerIntentWriter{Reader: r.APIReader, Status: r.Status(), Repository: repo, AuthorName: name, AuthorEmail: email, Check: check}
	prepared, err := writer.Ensure(ctx, scope, input, attempt, requested)
	if err != nil {
		return nil, err
	}
	loop, err := stageadmission.ReadVerificationLoop(ctx, repo, input.Namespace, input.Scope.ProjectRef, input.Stage, input.Repair.LoopID)
	if err != nil {
		return nil, err
	}
	event, err := loop.RepairPlannerEvent(prepared, input)
	if err != nil {
		return nil, err
	}
	ledger := stageadmission.VerificationLoopWriter{Reader: r.APIReader, Repository: repo, AuthorName: name, AuthorEmail: email, Check: func(ctx context.Context, current *tidev1.Stage, _ *stageadmission.VerificationLoopEvent) error {
		return check(ctx, current, input)
	}}
	if _, err = ledger.Append(ctx, prepared, event); err != nil {
		return nil, err
	}
	return prepared, nil
}

func (r *StageReconciler) checkStageRepairAdmission(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.PlannerInput, lease *stageadmission.AdmissionLease) error {
	estimate := r.Deps.ReserveEstimateCents
	if endpoint := input.Provider.Endpoint; endpoint != nil {
		estimate = max(estimate, endpoint.ReserveCents)
	}
	if err := r.repairAccounting(repo, lease).CheckAdmission(ctx, scope, input.Repair.LoopID, scope.Status.PlannerExecution.ID, estimate); err != nil {
		return err
	}
	return lease.CheckProject(ctx, project)
}

func stageOutcomeCharges(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, input *stageadmission.OutcomeCheckInput) (int64, string, error) {
	e := scope.Status.VerificationExecution
	if e == nil || !e.Settled || e.SettledCostCents == nil {
		return 0, "", fmt.Errorf("outcome charge missing")
	}
	if e.Attempt == 1 {
		return *e.SettledCostCents, e.ID, nil
	}
	loop, err := stageadmission.ReadOutcomeLoop(ctx, repo, scope, input)
	if err != nil {
		return 0, "", err
	}
	total, err := loop.SettledCost(ctx, repo)
	return total, loop.Members()[0].ID, err
}

// Each repaired Task is charged to the original Stage window as well as its
// own executor/check limits. Publish membership before the first reservation.
// Subsequent dispatch fences only re-read it and never grant missing authority.
func (r *TaskReconciler) stageTaskRepairAdmission(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease, plan *tidev1.StagePlanBinding, check, appendIntent bool, estimate int64) error {
	if plan == nil || plan.Revision < 2 || plan.Artifact.ExecutionID == "" {
		return nil
	}
	ref := task.Spec.StageRef
	if ref == nil || ref.Revision != plan.Revision || ref.UID != plan.Artifact.SourceUID {
		return fmt.Errorf("repair Task has no matching parent")
	}
	var parent tidev1.Stage
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: ref.Name}, &parent); err != nil {
		return err
	}
	if string(parent.UID) != ref.UID || !reflect.DeepEqual(parent.Spec.Plan, plan) {
		return fmt.Errorf("repair Task parent changed")
	}
	planner, err := stageadmission.PlanRepairInput(ctx, repo, &parent)
	if err != nil {
		return err
	}
	if planner == nil {
		return nil
	}
	if parent.Status.PlannerExecution == nil || parent.Status.PlannerExecution.ID != plan.Artifact.ExecutionID {
		return fmt.Errorf("repair Task parent changed")
	}
	event, err := stageadmission.RepairTaskEvent(ctx, repo, &parent, task, check)
	if err != nil {
		return err
	}
	if appendIntent {
		name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
		writer := stageadmission.VerificationLoopWriter{Reader: r.Deps.CompletionReader, Repository: repo, AuthorName: name, AuthorEmail: email, Check: func(ctx context.Context, current *tidev1.Stage, _ *stageadmission.VerificationLoopEvent) error {
			if err := stageadmission.VerifyTaskExecutionHolds(ctx, r.Deps.CompletionReader, task); err != nil {
				return err
			}
			return lease.CheckProject(ctx, project)
		}}
		_, err = writer.Append(ctx, &parent, event)
		return err
	}
	reserved := task.Status.StageExecution.Reservation
	if check {
		reserved = task.Status.StageCheckExecution.Reservation
	}
	if reserved != nil {
		estimate = reserved.Cents
	}
	accounting := budget.StageVerificationLoopAccounting{Reader: r.Deps.CompletionReader, Repository: repo, Store: r.Deps.Reservations, Now: r.stageTaskCheckNow, WorkerGraceSeconds: new(int64(podjob.DefaultWallClockGraceSeconds)), Check: func(ctx context.Context, p *tidev1.Project, _ *tidev1.Stage) error { return lease.CheckProject(ctx, p) }}
	return accounting.CheckAdmission(ctx, &parent, event.LoopID, event.Member.ID, estimate)
}

// Repair costs are projected from the native sequence after settlement, even
// when the final verdict is blocked or exhausted. Lost status writes replay
// from the same immutable charges without incrementing the Project tally.
func (r *StageReconciler) refreshStageRepairCost(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) error {
	status := scope.Status.LoopStatus
	if status == nil || scope.Status.VerificationExecution.Attempt == 1 || isStageRepairPlanner(scope) {
		return nil
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope)
	if err != nil {
		return err
	}
	total, id, err := stageOutcomeCharges(ctx, repo, scope, input)
	if err != nil {
		return err
	}
	if status.CostCents == total && status.ParentRunID == id {
		return nil
	}
	before := scope.DeepCopy()
	status.CostCents = total
	status.ParentRunID = id
	return r.Status().Patch(ctx, scope, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}

// An unbounded findings block must never reach a repair prompt.
// repairFindingsMaxSummaryBytes caps each finding of a Stage repair prompt.
const repairFindingsMaxSummaryBytes = 300
