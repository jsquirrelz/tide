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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// stageTaskCheckJobStarter only activates an existing, durably UID-bound Job.
// Check must hold the renewable Project Lease and verify the actual Job/input,
// credential validity, current admission, holds, capacity and bypass handling.
// It never creates a Job or substitutes a replacement for a missing bound UID.
type stageTaskCheckJobStarter struct {
	Reader     client.Reader
	Writer     client.Writer
	FinalCheck func(context.Context, *tidev1.Task, *batchv1.Job) error
	Check      func(context.Context, *tidev1.Task, *tidev1.Project, *batchv1.Job) error
}

func (s stageTaskCheckJobStarter) Start(ctx context.Context, expected *tidev1.Task, expectedJob *batchv1.Job) (*batchv1.Job, error) {
	if s.Reader == nil || s.Writer == nil || s.Check == nil || expected == nil || expectedJob == nil || expected.UID == "" || expectedJob.UID == "" {
		return nil, fmt.Errorf("task check Job start requires observed identities and authority checks")
	}
	var scope tidev1.Task
	if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &scope); err != nil {
		return nil, err
	}
	if scope.Spec.ProjectRef == nil {
		return nil, fmt.Errorf("task check Job start requires original Project membership")
	}
	var project tidev1.Project
	if err := s.Reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
		return nil, err
	}
	var job batchv1.Job
	if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(expectedJob), &job); err != nil {
		return nil, err
	}
	if err := s.validate(ctx, expected, &scope, &project, expectedJob, &job); err != nil {
		return nil, err
	}
	// Recovery observes an already-started incarnation without issuing another
	// mutation. This does not grant authority for any subsequent dispatch.
	if job.Spec.Suspend != nil && !*job.Spec.Suspend && job.Annotations[stageJobActivatedAnnotation] == string(job.UID) {
		return &job, nil
	}
	if job.Annotations[stageJobActivatedAnnotation] != "" || job.Spec.Suspend != nil && !*job.Spec.Suspend {
		return nil, fmt.Errorf("task check Job activation receipt is inconsistent or already consumed")
	}
	if stageTaskCheckActivationExpired(scope.Status.StageCheckExecution, time.Now()) {
		return nil, fmt.Errorf("task check original Job activation window expired")
	}
	if job.Spec.Suspend == nil || scope.ResourceVersion != expected.ResourceVersion || job.ResourceVersion != expectedJob.ResourceVersion {
		return nil, fmt.Errorf("task check Job start snapshot changed or suspension is missing")
	}
	if err := s.Check(ctx, scope.DeepCopy(), project.DeepCopy(), job.DeepCopy()); err != nil {
		return nil, err
	}
	if err := (stagePlannerJobStarter{Reader: s.Reader}).fence(ctx, &scope, &project, &job); err != nil {
		return nil, err
	}
	if s.FinalCheck != nil {
		if err := s.FinalCheck(ctx, &scope, &job); err != nil {
			return nil, err
		}
	}
	if stageTaskCheckActivationExpired(scope.Status.StageCheckExecution, time.Now()) {
		return nil, fmt.Errorf("task check original Job activation window expired before activation")
	}
	return (stagePlannerJobStarter{Reader: s.Reader, Writer: s.Writer}).activate(ctx, &job)
}

func (s stageTaskCheckJobStarter) validate(ctx context.Context, expected, scope *tidev1.Task, project *tidev1.Project, expectedJob, job *batchv1.Job) error {
	e := scope.Status.StageCheckExecution
	if scope.UID != expected.UID || expected.Status.StageCheckExecution == nil || e == nil || e.ID != expected.Status.StageCheckExecution.ID || e.State != stageExecutionRunning || e.Settled || e.JobUID != string(job.UID) || e.JobName != job.Name || job.UID != expectedJob.UID || scope.Namespace != job.Namespace {
		return fmt.Errorf("task check Job start requires the current bound execution")
	}
	if err := checkStageTaskCheckBindingAttempt(expected, scope); err != nil {
		return err
	}
	if !scope.DeletionTimestamp.IsZero() || !project.DeletionTimestamp.IsZero() || !job.DeletionTimestamp.IsZero() || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) || project.Status.Budget.PendingUsage != nil {
		return fmt.Errorf("task check Job start requires active accounting protection")
	}
	for _, condition := range job.Status.Conditions {
		if (condition.Type == batchv1.JobComplete || condition.Type == batchv1.JobFailed) && condition.Status == corev1.ConditionTrue {
			return fmt.Errorf("terminal Task check Job cannot start")
		}
	}
	obligations, err := budget.OutstandingObligations(ctx, s.Reader, []batchv1.Job{*job})
	if err != nil {
		return err
	}
	if len(obligations) != 1 || obligations[0].DispatchID != e.ID || obligations[0].ProjectUID != string(project.UID) {
		return fmt.Errorf("task check Job start has no matching financial obligation")
	}
	return nil
}
