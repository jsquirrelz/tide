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
	"slices"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Recover retained output before absence can imply unknown usage. A repository
// read failure cannot establish absence of a previously committed receipt.
func (r *StageReconciler) recoverStagePlannerOutput(ctx context.Context, expected *tidev1.Stage) (bool, error) {
	e := expected.Status.PlannerExecution
	if e == nil || e.JobUID == "" || e.Reservation == nil || e.DispatchStartedAt == nil || e.State == stageExecutionUnknown && e.Output == nil {
		return false, nil
	}
	repo, err := r.stageRepository(expected)
	if err != nil {
		return true, err
	}
	ref, out, err := stageadmission.RecoverPlannerOutput(ctx, repo, expected)
	if errors.Is(err, stageadmission.ErrPlannerOutputMissing) && e.Output == nil {
		return r.captureStagePlannerOutput(ctx, expected)
	}
	if err != nil {
		return true, err
	}
	if e.Output != nil && !reflect.DeepEqual(e.Output, ref) {
		return true, fmt.Errorf("retained Stage output differs from published receipt")
	}
	if !out.TerminalReason.Valid() || out.ExitCode == 0 && out.TerminalReason != dispatch.TerminalReasonCompleted {
		return true, fmt.Errorf("retained Stage output has inconsistent terminal reason")
	}
	if r.Deps.Reservations == nil {
		return true, fmt.Errorf("stage output recovery requires reservation storage")
	}
	var project tidev1.Project
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: expected.Namespace, Name: expected.Spec.ProjectRef.Name}, &project); err != nil {
		return true, err
	}
	if expected.Spec.ProjectRef != (tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}) || project.Spec.TopologyMode != tidev1.TopologyModeStages || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) {
		return true, fmt.Errorf("stage output Project identity or protection changed")
	}
	if r.stagePlannerSettlementCurrent(ctx, repo, expected, &project, out) {
		return true, nil
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client, Site: "planner-output-recovery"}).AcquireForCleanup(ctx, &project, string(uuid.NewUUID()))
	if err != nil {
		return true, err
	}
	err = lease.Run(ctx, func(workCtx context.Context) error {
		return r.settleStagePlannerOutput(workCtx, expected, &project, ref, out, lease)
	})
	return true, err
}

func (r *StageReconciler) settleStagePlannerOutput(ctx context.Context, expected *tidev1.Stage, project *tidev1.Project, ref *tidev1.StageArtifactRef, out dispatch.EnvelopeOut, lease *stageadmission.AdmissionLease) error {
	var current tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.UID != expected.UID || current.ResourceVersion != expected.ResourceVersion || current.Spec.ProjectRef != expected.Spec.ProjectRef || !slices.Contains(current.Finalizers, budget.StageAccountingFinalizer) {
		return fmt.Errorf("stage changed before output recovery")
	}
	check := func(ctx context.Context, scope *tidev1.Stage, _ *tidev1.StagePlannerExecution) error {
		if err := lease.Check(ctx); err != nil {
			return err
		}
		return r.checkStageOutputStopped(ctx, scope)
	}
	next := current.Status.PlannerExecution.DeepCopy()
	historicalAdmitted := historicalAdmittedStagePlanner(&current)
	next.Output = ref
	next.State = stageExecutionFailed
	if out.ExitCode == 0 {
		next.State = stageExecutionCompleted
	}
	stamp := metav1.NewTime(out.CompletedAt)
	next.FinishedAt = &stamp
	terminal, err := (stageadmission.PlannerExecutionStore{Reader: r.APIReader, Status: r.Status(), Check: check}).Write(ctx, &current, next)
	if err != nil {
		return err
	}
	if err := budget.FinishPendingUsage(ctx, r.Client, r.APIReader, project); err != nil {
		return err
	}
	if err := check(ctx, terminal, next); err != nil {
		return err
	}
	if err := haltProjectOnBillingExhaustion(ctx, r.APIReader, r.Status(), terminal.Namespace, terminal.Spec.ProjectRef, next.ID, next.DispatchStartedAt, out); err != nil {
		return err
	}
	if err := budget.RollUpPlannerUsage(ctx, r.Client, project, terminal, out.Usage, next.ID); err != nil {
		return err
	}
	if !historicalAdmitted {
		if err := r.archiveStagePlannerSettlement(ctx, terminal, project, lease); err != nil {
			return err
		}
	}
	if err := lease.Check(ctx); err != nil {
		return err
	}
	if err := budget.ReleaseStageBypassClaim(ctx, r.APIReader, r.Client, terminal); err != nil {
		return err
	}
	r.Deps.Reservations.Release(next.ID)
	return nil
}

// A settled planner whose exact receipt is archived, whose Project transaction
// and bypass claim are cleared and whose work has stopped needs no settlement
// authority. Rediscovering that must not contend with new work for the Project
// Lease. Anything else, including a historical producer or a failed read,
// takes the leased path, which repeats every check before writing.
func (r *StageReconciler) stagePlannerSettlementCurrent(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, out dispatch.EnvelopeOut) bool {
	e := scope.Status.PlannerExecution
	state := stageExecutionFailed
	if out.ExitCode == 0 {
		state = stageExecutionCompleted
	}
	if !e.Settled || e.State != state || e.Output == nil || e.FinishedAt == nil || historicalAdmittedStagePlanner(scope) || project.Status.Budget.PendingUsage != nil ||
		project.Annotations[budget.StageBypassClaimAnnotation] == string(project.UID)+"/"+string(scope.UID)+"/"+e.ID {
		return false
	}
	_, archive, err := stageadmission.ReadPlannerExecutionSettlement(ctx, repo, scope)
	if err != nil || !reflect.DeepEqual(archive.Execution, *e) || r.checkStageOutputStopped(ctx, scope) != nil {
		return false
	}
	r.Deps.Reservations.Release(e.ID)
	return true
}

// Already admitted historical producers can finish recovery without inventing
// their missing charge. This exception supplies neither an archive nor authority
// to publish a new plan; publication still verifies the admitted materialization.
func historicalAdmittedStagePlanner(scope *tidev1.Stage) bool {
	e := scope.Status.PlannerExecution
	plan := scope.Spec.Plan
	admitted := scope.Status.AdmittedRevision
	return e != nil && e.Settled && e.SettledCostCents == nil && plan != nil && admitted != nil &&
		plan.Revision == e.TargetRevision && plan.Revision == admitted.Key.Revision &&
		plan.Digest == admitted.Key.PlanDigest && plan.Artifact.ExecutionID == e.ID
}

// errStagePlannerExecutionActive holds planner recovery until the original Job
// and its Pods stop. The Stage's Owns(Job) watch normally ends the wait.
var errStagePlannerExecutionActive = stageadmission.Wait("ExecutionActive", stageBoundJobBackstop, errors.New("stage planner execution remains active"))

func (r *StageReconciler) checkStageOutputStopped(ctx context.Context, scope *tidev1.Stage) error {
	e := scope.Status.PlannerExecution
	var job batchv1.Job
	err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job)
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	if err == nil {
		owner := metav1.GetControllerOf(&job)
		if string(job.UID) != e.JobUID || owner == nil || owner.APIVersion != tidev1.GroupVersion.String() || owner.Kind != stageKind || owner.Name != scope.Name || owner.UID != scope.UID {
			return fmt.Errorf("stage output Job identity changed")
		}
		terminal := false
		for _, condition := range job.Status.Conditions {
			if condition.Status == corev1.ConditionTrue && (condition.Type == batchv1.JobComplete || condition.Type == batchv1.JobFailed) {
				terminal = true
			}
		}
		if !terminal || job.Status.Active != 0 {
			return fmt.Errorf("%w: stage output waits for terminal Job", errStagePlannerExecutionActive)
		}
		if _, err := budget.OutstandingObligations(ctx, r.APIReader, []batchv1.Job{job}); err != nil {
			return err
		}
	}
	return r.checkStagePlannerPodsStopped(ctx, scope)
}
