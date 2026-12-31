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

// stageTaskJobBinder persists creation intent and binds the observed suspended
// Job UID. The caller owns the renewable admission Lease throughout Ensure.
// Check verifies actual retained input/Job contents, credentials, holds and
// capacity. Create must use the configured endpoint admission boundary.
// Lost responses escape to the caller; recovery reads before building or creating.
// Existing activated Jobs are recovered observationally without new admission.
type stageTaskJobBinder struct {
	Reader           client.Reader
	BindingLease     *stageadmission.AdmissionLease
	Client           client.Client
	Build            func(context.Context, *tidev1.Task, *tidev1.Project) (*batchv1.Job, error)
	Create           func(context.Context, *batchv1.Job) error
	CreateWithIntent func(context.Context, *batchv1.Job, func(context.Context, *batchv1.Job) error) error
	Finalize         func(context.Context, *batchv1.Job) (time.Time, error)
	Check            func(context.Context, *tidev1.Task, *tidev1.Project, *batchv1.Job) error
}

func (b stageTaskJobBinder) Ensure(ctx context.Context, expected *tidev1.Task) (*tidev1.Task, *batchv1.Job, error) {
	if b.Reader == nil || b.Client == nil || b.Build == nil || b.Create == nil && b.CreateWithIntent == nil || b.Check == nil || expected == nil || expected.UID == "" || expected.Status.StageExecution == nil {
		return nil, nil, fmt.Errorf("task Job binding requires observed identity and admission dependencies")
	}
	scope, project, err := b.readScope(ctx, expected)
	if err != nil {
		return nil, nil, err
	}
	var job batchv1.Job
	err = b.Reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Status.StageExecution.JobName}, &job)
	if err == nil {
		return b.bind(ctx, scope, project, &job)
	}
	if !apierrors.IsNotFound(err) {
		return nil, nil, err
	}
	if scope.Status.StageExecution.JobUID != "" || scope.Status.StageExecution.DispatchStartedAt != nil {
		return nil, nil, fmt.Errorf("started Task Job is missing; execution recovery is required")
	}
	candidate, err := b.Build(ctx, scope.DeepCopy(), project.DeepCopy())
	if err != nil {
		return nil, nil, err
	}
	if candidate == nil || candidate.UID != "" || candidate.ResourceVersion != "" {
		return nil, nil, fmt.Errorf("task Job builder returned an existing or absent Job")
	}
	if err := b.check(ctx, scope, project, candidate); err != nil {
		return nil, nil, err
	}
	intent := func(ctx context.Context, prepared *batchv1.Job) error {
		scope, err = b.publishCreationIntent(ctx, scope, project, candidate, prepared)
		return err
	}
	if b.CreateWithIntent != nil {
		err = b.CreateWithIntent(ctx, candidate.DeepCopy(), intent)
	} else if err = intent(ctx, candidate); err == nil {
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

// publishCreationIntent records the dispatch start as the commit point
// immediately before Create; see stagePlannerJobBinder.Ensure. A failed check
// leaves the attempt unstarted for the next reconciliation to retry whole.
func (b stageTaskJobBinder) publishCreationIntent(ctx context.Context, scope *tidev1.Task, project *tidev1.Project, candidate, prepared *batchv1.Job) (*tidev1.Task, error) {
	next := scope.Status.StageExecution.DeepCopy()
	if next.DispatchStartedAt == nil {
		stamp := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
		for _, lower := range []*metav1.Time{&next.RequestedAt, &next.Reservation.ReservedAt} {
			if stamp.Before(lower) {
				stamp = *lower
			}
		}
		next.DispatchStartedAt = &stamp
	}
	store := b.executionStore(project, candidate)
	store.Commit = true
	if b.Finalize != nil {
		store.CommitClock = func() (time.Time, error) { return b.Finalize(ctx, prepared) }
	}
	return store.Write(ctx, scope, next)
}

// A combined failure must retain every cause; a transient reference change
// cannot hide an independent API, accounting or authority failure.
func onlyNativeReferencesChanged(err error) bool {
	for err != nil {
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			causes := joined.Unwrap()
			if len(causes) != 1 {
				return false
			}
			err = causes[0]
			continue
		}
		if err == stageadmission.ErrNativeReferencesChanged {
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}

func (b stageTaskJobBinder) readScope(ctx context.Context, expected *tidev1.Task) (*tidev1.Task, *tidev1.Project, error) {
	var scope tidev1.Task
	if err := b.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &scope); err != nil {
		return nil, nil, err
	}
	if err := checkStageTaskBindingAttempt(expected, &scope); err != nil {
		return nil, nil, err
	}
	var project tidev1.Project
	if err := b.Reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
		return nil, nil, err
	}
	if *scope.Spec.ProjectRef != (tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}) || project.Spec.TopologyMode != tidev1.TopologyModeStages || !project.DeletionTimestamp.IsZero() || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) || project.Status.Budget.PendingUsage != nil {
		return nil, nil, fmt.Errorf("task Job binding requires the active original Project")
	}
	return &scope, &project, nil
}

func checkStageTaskBindingAttempt(expected, scope *tidev1.Task) error {
	e := scope.Status.StageExecution
	if scope.Spec.ProjectRef == nil || scope.Spec.StageRef == nil || scope.Spec.PlanRef != "" || scope.UID != expected.UID || e == nil || e.ID != expected.Status.StageExecution.ID || e.Settled || e.Reservation == nil || e.Reservation.Cents < 1 || e.State != stageExecutionRequested && e.State != stageExecutionRunning || !scope.DeletionTimestamp.IsZero() || !slices.Contains(scope.Finalizers, budget.StageTaskAccountingFinalizer) {
		return fmt.Errorf("task Job binding requires the protected current reserved attempt")
	}
	if e.Parent != *scope.Spec.StageRef || e.OwnerUID != string(scope.UID) || e.State == stageExecutionRunning && e.JobUID == "" || e.State == stageExecutionRequested && e.JobUID != "" {
		return fmt.Errorf("task Job binding has an inconsistent execution receipt")
	}
	canonical, err := stageadmission.NewTaskExecution(scope, e.Input, e.Attempt, e.RequestedAt)
	if err != nil {
		return err
	}
	if canonical.ID != e.ID || canonical.JobName != e.JobName {
		return fmt.Errorf("task Job binding has a noncanonical attempt identity")
	}
	return nil
}

func (b stageTaskJobBinder) check(ctx context.Context, scope *tidev1.Task, project *tidev1.Project, job *batchv1.Job) error {
	e := scope.Status.StageExecution
	owner := metav1.GetControllerOf(job)
	if owner == nil || owner.APIVersion != tidev1.GroupVersion.String() || owner.Kind != "Task" || owner.Name != scope.Name || owner.UID != scope.UID || job.Namespace != scope.Namespace || job.Name != e.ID || job.Name != e.JobName {
		return fmt.Errorf("task Job binding identity mismatch")
	}
	if job.Labels["tideproject.k8s/project-uid"] != string(project.UID) || job.Labels["tideproject.k8s/task-uid"] != string(scope.UID) || job.Labels["tideproject.k8s/role"] != "executor" || job.Labels["tideproject.k8s/attempt"] != strconv.FormatInt(int64(e.Attempt), 10) || job.Labels["tideproject.k8s/estimated-cost"] != strconv.FormatInt(e.Reservation.Cents, 10) {
		return fmt.Errorf("task Job binding accounting mismatch")
	}
	if !job.DeletionTimestamp.IsZero() || job.Spec.Suspend == nil || !*job.Spec.Suspend || job.Annotations[stageJobActivatedAnnotation] != "" {
		return fmt.Errorf("task Job binding requires an unactivated suspended Job")
	}
	return b.Check(ctx, scope.DeepCopy(), project.DeepCopy(), job.DeepCopy())
}

func (b stageTaskJobBinder) executionStore(project *tidev1.Project, job *batchv1.Job) stageadmission.TaskExecutionStore {
	return stageadmission.TaskExecutionStore{Reader: b.Reader, Status: b.Client.Status(), Check: func(ctx context.Context, scope *tidev1.Task, _ *tidev1.StageTaskExecution) error {
		if err := b.check(ctx, scope, project, job); err != nil {
			return err
		}
		objects := []client.Object{project}
		if job.UID != "" {
			objects = append(objects, job)
		}
		return (stagePlannerJobStarter{Reader: b.Reader}).fence(ctx, objects...)
	}}
}

func (b stageTaskJobBinder) bind(ctx context.Context, scope *tidev1.Task, project *tidev1.Project, job *batchv1.Job) (*tidev1.Task, *batchv1.Job, error) {
	e := scope.Status.StageExecution
	if job.UID == "" || e.DispatchStartedAt == nil || e.JobUID != "" && e.JobUID != string(job.UID) {
		return nil, nil, fmt.Errorf("task Job binding has no creation receipt or changed UID")
	}
	if e.JobUID != "" && job.Spec.Suspend != nil && !*job.Spec.Suspend {
		if err := (stageTaskJobStarter{Reader: b.Reader}).validate(ctx, scope, scope, project, job, job); err != nil {
			return nil, nil, err
		}
		if job.Annotations[stageJobActivatedAnnotation] != string(job.UID) {
			return nil, nil, fmt.Errorf("bound Task Job activation receipt is missing")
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
		return nil, nil, fmt.Errorf("task Job binding has no matching financial obligation")
	}
	next := e.DeepCopy()
	next.JobUID = string(job.UID)
	next.State = stageExecutionRunning
	// The full check above covers this exact suspended Job. Only commit
	// its UID here. Start re-reads the resulting Task and performs a full
	// authorization again, including when resuming a lost response.
	store := b.executionStore(project, job)
	store.Commit = true
	store.Check = func(ctx context.Context, current *tidev1.Task, _ *tidev1.StageTaskExecution) error {
		return fenceTaskBinding(ctx, b.Reader, b.BindingLease, scope, current, project, job)
	}
	observed, err := store.Write(ctx, scope, next)
	if err != nil {
		return nil, nil, err
	}
	return observed, job, nil
}

// createStageTaskJob is the executor and check lanes' admission boundary:
// intent is written inside it, after recovery and capacity admit the Job.
func (r *TaskReconciler) createStageTaskJob(ctx context.Context, job *batchv1.Job, intent func(context.Context, *batchv1.Job) error) (timingErr error) {
	defer stageadmission.BeginAdmission(ctx, "job-create")(&timingErr)

	return r.Deps.EndpointAdmission.CreateWithPreparedIntent(ctx, r.Client, job, intent)
}

// Binding is an identity receipt, never permission to run. The store calls
// this on both fresh reads before the resourceVersion-conditional update.
// A changed object requires another full validation, even for status churn.
func fenceTaskBinding(ctx context.Context, reader client.Reader, lease *stageadmission.AdmissionLease, checked, current *tidev1.Task, project *tidev1.Project, job *batchv1.Job) error {
	if current.UID != checked.UID || current.ResourceVersion != checked.ResourceVersion || current.ResourceVersion == "" || !current.DeletionTimestamp.IsZero() || job.UID == "" || job.Spec.Suspend == nil || !*job.Spec.Suspend {
		return fmt.Errorf("suspended Job binding observation changed")
	}
	if err := stageadmission.FenceAdmissionReads(ctx); err != nil {
		return err
	}
	if err := (stagePlannerJobStarter{Reader: reader}).fence(ctx, project, job); err != nil {
		return err
	}
	if lease != nil {
		return lease.CheckProject(ctx, project)
	}
	return ctx.Err()
}
