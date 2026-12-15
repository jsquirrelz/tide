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
	"fmt"
	"maps"
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageJobActivatedAnnotation = "tideproject.k8s/stage-activated-job"

// stagePlannerJobStarter only activates an existing, durably UID-bound Job.
// Check must hold the renewable Project Lease and verify the actual Job/input,
// credential validity, current admission, holds, capacity and bypass handling.
// It never creates a Job or substitutes a replacement for a missing bound UID.
type stagePlannerJobStarter struct {
	lane   stageNativeJobLane
	Reader client.Reader
	Writer client.Writer
	Check  func(context.Context, *tidev1.Stage, *tidev1.Project, *batchv1.Job) error
}

func (s stagePlannerJobStarter) Start(ctx context.Context, expected *tidev1.Stage, expectedJob *batchv1.Job) (*batchv1.Job, error) {
	if s.Reader == nil || s.Writer == nil || s.Check == nil || expected == nil || expectedJob == nil || expected.UID == "" || expectedJob.UID == "" {
		return nil, fmt.Errorf("stage Job start requires observed identities and authority checks")
	}
	var scope tidev1.Stage
	if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(expected), &scope); err != nil {
		return nil, err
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
		return nil, fmt.Errorf("stage Job activation receipt is inconsistent or already consumed")
	}
	if job.Spec.Suspend == nil || scope.ResourceVersion != expected.ResourceVersion || job.ResourceVersion != expectedJob.ResourceVersion {
		return nil, fmt.Errorf("stage Job start snapshot changed or suspension is missing")
	}
	if err := s.Check(ctx, scope.DeepCopy(), project.DeepCopy(), job.DeepCopy()); err != nil {
		return nil, err
	}
	if err := s.fence(ctx, &scope, &project, &job); err != nil {
		return nil, err
	}
	return s.activate(ctx, &job)
}

func (s stagePlannerJobStarter) fence(ctx context.Context, objects ...client.Object) error {
	for _, observed := range objects {
		fresh := observed.DeepCopyObject().(client.Object)
		if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(observed), fresh); err != nil {
			return err
		}
		if fresh.GetUID() != observed.GetUID() || fresh.GetResourceVersion() != observed.GetResourceVersion() || !fresh.GetDeletionTimestamp().IsZero() {
			return fmt.Errorf("stage Job start fence changed")
		}
	}
	return nil
}

func (s stagePlannerJobStarter) activate(ctx context.Context, job *batchv1.Job) (*batchv1.Job, error) {
	const testOperation = "test"
	annotations := maps.Clone(job.Annotations)
	if annotations == nil {
		annotations = make(map[string]string)
	}
	annotations[stageJobActivatedAnnotation] = string(job.UID)
	patch, err := json.Marshal([]map[string]any{
		{"op": testOperation, "path": "/metadata/uid", "value": string(job.UID)},
		{"op": testOperation, "path": "/metadata/resourceVersion", "value": job.ResourceVersion},
		{"op": testOperation, "path": "/spec/suspend", "value": true},
		{"op": "replace", "path": "/spec/suspend", "value": false},
		{"op": "add", "path": "/metadata/annotations", "value": annotations},
	})
	if err != nil {
		return nil, err
	}
	if err := s.Writer.Patch(ctx, job, client.RawPatch(types.JSONPatchType, patch)); err != nil {
		return nil, err
	}
	var observed batchv1.Job
	if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(job), &observed); err != nil {
		return nil, err
	}
	if observed.UID != job.UID || observed.Spec.Suspend == nil || *observed.Spec.Suspend || observed.Annotations[stageJobActivatedAnnotation] != string(job.UID) {
		return nil, fmt.Errorf("stage Job start readback mismatch")
	}
	return &observed, nil
}

func (s stagePlannerJobStarter) validate(ctx context.Context, expected, scope *tidev1.Stage, project *tidev1.Project, expectedJob, job *batchv1.Job) error {
	e := s.lane.execution(scope)
	if scope.UID != expected.UID || s.lane.execution(expected) == nil || e == nil || e.ID != s.lane.execution(expected).ID || e.State != stageExecutionRunning || e.Settled || e.JobUID != string(job.UID) || e.JobName != job.Name || job.UID != expectedJob.UID || scope.Namespace != job.Namespace {
		return fmt.Errorf("stage Job start requires the current bound execution")
	}
	if !scope.DeletionTimestamp.IsZero() || !project.DeletionTimestamp.IsZero() || !job.DeletionTimestamp.IsZero() || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) || project.Status.Budget.PendingUsage != nil {
		return fmt.Errorf("stage Job start requires active accounting protection")
	}
	if s.lane == stageNativeOutcomeJob {
		if err := s.lane.checkBindingAttempt(expected, scope); err != nil {
			return err
		}
	}
	for _, condition := range job.Status.Conditions {
		if (condition.Type == batchv1.JobComplete || condition.Type == batchv1.JobFailed) && condition.Status == corev1.ConditionTrue {
			return fmt.Errorf("terminal Stage Job cannot start")
		}
	}
	obligations, err := budget.OutstandingObligations(ctx, s.Reader, []batchv1.Job{*job})
	if err != nil {
		return err
	}
	if len(obligations) != 1 || obligations[0].DispatchID != e.ID || obligations[0].ProjectUID != string(project.UID) {
		return fmt.Errorf("stage Job start has no matching financial obligation")
	}
	return nil
}
