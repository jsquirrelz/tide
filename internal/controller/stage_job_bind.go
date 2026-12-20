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
	"slices"
	"strconv"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// stagePlannerJobBinder persists creation intent and binds the observed suspended
// Job UID. The caller owns the renewable admission Lease throughout Ensure.
// Check verifies actual retained input/Job contents, credentials, holds and
// capacity. Create must use the configured endpoint admission boundary.
// Lost responses escape to the caller; recovery reads before building or creating.
type stagePlannerJobBinder struct {
	lane   stageNativeJobLane
	Reader client.Reader
	Client client.Client
	Build  func(context.Context, *tidev1.Stage, *tidev1.Project) (*batchv1.Job, error)
	Create func(context.Context, *batchv1.Job) error
	// CreateWithIntent records creation intent only after endpoint admission
	// grants capacity, so a refused admission leaves the attempt unstarted.
	CreateWithIntent func(context.Context, *batchv1.Job, func(context.Context) error) error
	Check            func(context.Context, *tidev1.Stage, *tidev1.Project, *batchv1.Job) error
}

func (b stagePlannerJobBinder) Ensure(ctx context.Context, expected *tidev1.Stage) (*tidev1.Stage, *batchv1.Job, error) {
	if b.Reader == nil || b.Client == nil || b.Build == nil || b.Create == nil && b.CreateWithIntent == nil || b.Check == nil || expected == nil || expected.UID == "" || b.lane.execution(expected) == nil {
		return nil, nil, fmt.Errorf("stage Job binding requires observed identity and admission dependencies")
	}
	scope, project, err := b.readScope(ctx, expected)
	if err != nil {
		return nil, nil, err
	}
	var job batchv1.Job
	err = b.Reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: b.lane.execution(scope).JobName}, &job)
	if err == nil {
		return b.bind(ctx, scope, project, &job)
	}
	if !apierrors.IsNotFound(err) {
		return nil, nil, err
	}
	if b.lane.execution(scope).JobUID != "" || b.lane.execution(scope).DispatchStartedAt != nil {
		return nil, nil, fmt.Errorf("started Stage Job is missing; execution recovery is required")
	}
	candidate, err := b.Build(ctx, scope.DeepCopy(), project.DeepCopy())
	if err != nil {
		return nil, nil, err
	}
	if candidate == nil || candidate.UID != "" || candidate.ResourceVersion != "" {
		return nil, nil, fmt.Errorf("stage Job builder returned an existing or absent Job")
	}
	if err := b.check(ctx, scope, project, candidate); err != nil {
		return nil, nil, err
	}
	// The dispatch start is the commit point immediately before Create: the store
	// runs every check and the Project fence before its update, the update's
	// resource version fences the Stage, and nothing fallible follows it. A
	// failed check leaves the attempt unstarted; only a lost response after the
	// receipt is uncertain and settles without recreation. The update and Create
	// form one commit unit that a manager shutdown cannot split: cancellation is
	// honored up to the update and then ignored for a bounded grace
	// (stage.DispatchCommitContext), so the Job readback alone may fail and the
	// next reconcile binds the created Job.
	intent := func(ctx context.Context) error {
		next := b.lane.execution(scope).DeepCopy()
		if next.DispatchStartedAt == nil {
			stamp := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
			for _, lower := range []*metav1.Time{&next.RequestedAt, &next.Reservation.ReservedAt} {
				if stamp.Before(lower) {
					stamp = *lower
				}
			}
			next.DispatchStartedAt = &stamp
		}
		written, err := b.writeExecution(ctx, scope, project, candidate, next, true)
		if err != nil {
			return err
		}
		scope = written
		return nil
	}
	if b.CreateWithIntent != nil {
		err = b.CreateWithIntent(ctx, candidate.DeepCopy(), intent)
	} else if err = intent(ctx); err == nil {
		err = createCommittedStageJob(ctx, b.Create, candidate.DeepCopy())
	}
	if err != nil {
		return nil, nil, err
	}
	if err := b.Reader.Get(ctx, client.ObjectKeyFromObject(candidate), &job); err != nil {
		return nil, nil, err
	}
	return b.bind(ctx, scope, project, &job)
}

func (b stagePlannerJobBinder) readScope(ctx context.Context, expected *tidev1.Stage) (*tidev1.Stage, *tidev1.Project, error) {
	var scope tidev1.Stage
	if err := b.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &scope); err != nil {
		return nil, nil, err
	}
	if err := b.lane.checkBindingAttempt(expected, &scope); err != nil {
		return nil, nil, err
	}
	var project tidev1.Project
	if err := b.Reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
		return nil, nil, err
	}
	if scope.Spec.ProjectRef != (tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}) || project.Spec.TopologyMode != tidev1.TopologyModeStages || !project.DeletionTimestamp.IsZero() || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) || project.Status.Budget.PendingUsage != nil {
		return nil, nil, fmt.Errorf("stage Job binding requires the active original Project")
	}
	return &scope, &project, nil
}

func (b stagePlannerJobBinder) check(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, job *batchv1.Job) error {
	e := b.lane.execution(scope)
	owner := metav1.GetControllerOf(job)
	if owner == nil || owner.APIVersion != tidev1.GroupVersion.String() || owner.Kind != stageAccountingKind || owner.Name != scope.Name || owner.UID != scope.UID || job.Namespace != scope.Namespace || job.Name != e.ID || job.Name != e.JobName {
		return fmt.Errorf("stage Job binding identity mismatch")
	}
	if job.Labels["tideproject.k8s/project-uid"] != string(project.UID) || job.Labels["tideproject.k8s/task-uid"] != string(scope.UID) || job.Labels["tideproject.k8s/role"] != b.lane.role() || job.Labels["tideproject.k8s/attempt"] != strconv.FormatInt(int64(e.Attempt), 10) || job.Labels["tideproject.k8s/estimated-cost"] != strconv.FormatInt(e.Reservation.Cents, 10) {
		return fmt.Errorf("stage Job binding accounting mismatch")
	}
	if !job.DeletionTimestamp.IsZero() || job.Spec.Suspend == nil || !*job.Spec.Suspend || job.Annotations[stageJobActivatedAnnotation] != "" {
		return fmt.Errorf("stage Job binding requires an unactivated suspended Job")
	}
	return b.Check(ctx, scope.DeepCopy(), project.DeepCopy(), job.DeepCopy())
}

func (b stagePlannerJobBinder) writeExecution(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, job *batchv1.Job, next *tidev1.StagePlannerExecution, commit bool) (*tidev1.Stage, error) {
	check := func(ctx context.Context, scope *tidev1.Stage) error {
		if err := b.check(ctx, scope, project, job); err != nil {
			return err
		}
		objects := []client.Object{project}
		if job.UID != "" {
			objects = append(objects, job)
		}
		return (stagePlannerJobStarter{Reader: b.Reader}).fence(ctx, objects...)
	}
	if b.lane == stageNativeOutcomeJob {
		own := scope.Status.VerificationExecution.DeepCopy()
		own.StagePlannerExecution = *next.DeepCopy()
		return (stageadmission.OutcomeExecutionStore{Reader: b.Reader, Status: b.Client.Status(), Commit: commit, Check: func(ctx context.Context, s *tidev1.Stage, _ *tidev1.StageOutcomeExecution) error {
			return check(ctx, s)
		}}).Write(ctx, scope, own)
	}
	return (stageadmission.PlannerExecutionStore{Reader: b.Reader, Status: b.Client.Status(), Commit: commit, Check: func(ctx context.Context, s *tidev1.Stage, _ *tidev1.StagePlannerExecution) error {
		return check(ctx, s)
	}}).Write(ctx, scope, next)
}

func (b stagePlannerJobBinder) bind(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, job *batchv1.Job) (*tidev1.Stage, *batchv1.Job, error) {
	e := b.lane.execution(scope)
	if job.UID == "" || e.DispatchStartedAt == nil || e.JobUID != "" && e.JobUID != string(job.UID) {
		return nil, nil, fmt.Errorf("stage Job binding has no creation receipt or changed UID")
	}
	if e.JobUID != "" && job.Spec.Suspend != nil && !*job.Spec.Suspend {
		// Activation recovery is observational and never reissues a Job or credential.
		if err := b.observeActivated(ctx, scope, project, job); err != nil {
			return nil, nil, err
		}
		return scope, job, nil
	}
	job, err := checkStageBindingJob(ctx, b.Reader, scope, project, job, b.check)
	if err != nil {
		return nil, nil, err
	}
	obligations, err := budget.OutstandingObligations(ctx, b.Reader, []batchv1.Job{*job})
	if err != nil {
		return nil, nil, err
	}
	if len(obligations) != 1 || obligations[0].DispatchID != e.ID {
		return nil, nil, fmt.Errorf("stage Job binding has no matching financial obligation")
	}
	next := e.DeepCopy()
	next.JobUID = string(job.UID)
	next.State = stageExecutionRunning
	observed, err := b.writeExecution(ctx, scope, project, job, next, false)
	if err != nil {
		return nil, nil, err
	}
	return observed, job, nil
}

func (b stagePlannerJobBinder) observeActivated(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, job *batchv1.Job) error {
	if job.UID == "" || b.lane.execution(scope).DispatchStartedAt == nil || job.Annotations[stageJobActivatedAnnotation] != string(job.UID) {
		return fmt.Errorf("bound Stage Job activation receipt is missing")
	}
	return (stagePlannerJobStarter{Reader: b.Reader, lane: b.lane}).validate(ctx, scope, scope, project, job, job)
}

// The Job controller can publish suspension status after our first Get. Recheck
// that same incarnation once with current status, then repeat full authority.
// All specification/metadata changes and later write failures still escape.
func checkStageBindingJob[T any](ctx context.Context, reader client.Reader, scope *T, project *tidev1.Project, observed *batchv1.Job, check func(context.Context, *T, *tidev1.Project, *batchv1.Job) error) (*batchv1.Job, error) {
	originalErr := check(ctx, scope, project, observed)
	if originalErr == nil {
		return observed, nil
	}
	if ctx.Err() != nil {
		return nil, originalErr
	}
	var current batchv1.Job
	if err := reader.Get(ctx, client.ObjectKeyFromObject(observed), &current); err != nil {
		return nil, originalErr
	}
	if isJobSucceeded(&current) || isJobFailed(&current) || !workerStatusOnlyChanged(observed, &current) {
		return nil, originalErr
	}
	if err := check(ctx, scope, project, &current); err != nil {
		return nil, err
	}
	return &current, nil
}

// createCommittedStageJob issues a binder's Create seam after its dispatch
// start committed, under the same bounded detachment from cancellation as the
// admission boundary's create; see stage.DispatchCommitContext.
func createCommittedStageJob(ctx context.Context, create func(context.Context, *batchv1.Job) error, job *batchv1.Job) error {
	commitCtx, cancel := stageadmission.DispatchCommitContext(ctx)
	defer cancel()
	return create(commitCtx, job)
}

// createStageJob is the planner and outcome lanes' admission boundary: intent
// is written inside it, after recovery and capacity admit the Job.
func (r *StageReconciler) createStageJob(ctx context.Context, job *batchv1.Job, intent func(context.Context) error) (timingErr error) {
	defer stageadmission.BeginAdmission(ctx, "job-create")(&timingErr)

	return r.Deps.EndpointAdmission.CreateWithIntent(ctx, r.Client, job, intent)
}
