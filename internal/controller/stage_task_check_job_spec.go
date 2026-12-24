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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
)

// checkStageTaskCheckJobSpec reconstructs suspended transport with the retained token
// and current verified Secret/PVC identities. It never writes or renews the Job.
// The caller still owns admission authority and Task/Project/Job version fences.
func (r *TaskReconciler) checkStageTaskCheckJobSpec(ctx context.Context, task *tidev1.Task, project *tidev1.Project, input *stageadmission.TaskCheckInput, pvc string, job *batchv1.Job) error {
	if err := r.checkStageTaskCheckJobToken(task, input, job); err != nil {
		return err
	}
	e := task.Status.StageCheckExecution
	if e.JobUID != "" && e.JobUID != string(job.UID) {
		return fmt.Errorf("task check Job incarnation differs from bound execution")
	}
	if err := r.checkStageTaskCheckJobCredentials(ctx, project, job, pvc); err != nil {
		return err
	}
	envelope, err := stageJobEnvelope(job)
	if err != nil {
		return err
	}
	authority := r.jobAuthority()
	refs, err := authority.stageCredentialRefsForProvider(ctx, project, input.Provider)
	if err != nil {
		return err
	}
	expectedTask := task.DeepCopy()
	expectedTask.Status.StageCheckExecution.State = stageExecutionRequested
	expectedTask.Status.StageCheckExecution.JobUID = ""
	expected, err := r.stageTaskCheckJobWithToken(expectedTask, project, input, refs[1].UID, pvc, envelope.SignedToken)
	if err != nil {
		return err
	}
	if err := authority.bindCredentials(ctx, string(task.UID), e.ID, project, expected); err != nil {
		return err
	}
	if err := authority.bindStageJobWorkspace(ctx, expected, pvc); err != nil {
		return err
	}
	actualSpec, err := normalizedStageJobSpec(job)
	if err != nil {
		return err
	}
	if job.Name != expected.Name || job.Namespace != expected.Namespace || !apiequality.Semantic.DeepEqual(job.OwnerReferences, expected.OwnerReferences) || !apiequality.Semantic.DeepEqual(job.Labels, expected.Labels) || !apiequality.Semantic.DeepEqual(job.Annotations, expected.Annotations) || !apiequality.Semantic.DeepEqual(actualSpec, &expected.Spec) {
		return fmt.Errorf("task check Job differs from authorized execution specification")
	}
	return nil
}
