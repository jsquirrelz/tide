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
)

// Construction records only observed credential/PVC identities and a signed
// runtime binding. Recovery validates the retained Job instead of renewing it.
func (r *StageReconciler) buildStageOutcomeJobWithCredentials(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, input *stageadmission.OutcomeCheckInput, pvc string) (*batchv1.Job, error) {
	if scope == nil || project == nil || input == nil || input.Subject == nil {
		return nil, fmt.Errorf("stage outcome construction requires observed input")
	}
	authority := r.jobAuthority()
	refs, err := authority.stageCredentialRefsForProvider(ctx, project, input.Provider)
	if err != nil {
		return nil, err
	}
	job, err := r.buildStageOutcomeJob(scope, project, input, refs[1].UID, pvc)
	if err != nil {
		return nil, err
	}
	if err := authority.bindCredentials(ctx, string(scope.UID), scope.Status.VerificationExecution.ID, project, job); err != nil {
		return nil, err
	}
	if err := authority.bindStageJobWorkspace(ctx, job, pvc); err != nil {
		return nil, err
	}
	return job, nil
}

func (r *StageReconciler) checkStageOutcomeJobCredentials(ctx context.Context, project *tidev1.Project, job *batchv1.Job, pvc string) error {
	authority := r.jobAuthority()
	if err := authority.checkStageJobCredentials(ctx, project, job); err != nil {
		return err
	}
	observed, err := authority.stageDispatchWorkspace(ctx, job.Namespace, pvc)
	if err != nil {
		return err
	}
	if job.Annotations[stageJobWorkspaceAnnotation] != string(observed.UID) {
		return fmt.Errorf("stage outcome Job workspace identity changed")
	}
	return nil
}
