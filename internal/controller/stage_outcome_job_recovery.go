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
	"strconv"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// This original identity check remains available for late settled work. It
// authorizes cleanup only; the current financial classifier still gates usage.
func checkStageOutcomeAccountingJob(scope *tidev1.Stage, job *batchv1.Job) error {
	e := scope.Status.VerificationExecution
	owner := metav1.GetControllerOf(job)
	if job.UID == "" || job.ResourceVersion == "" || job.Namespace != scope.Namespace || job.Name != e.JobName || e.JobUID != "" && e.JobUID != string(job.UID) || owner == nil || owner.APIVersion != tidev1.GroupVersion.String() || owner.Kind != stageAccountingKind || owner.Name != scope.Name || owner.UID != scope.UID {
		return fmt.Errorf("outcome accounting Job ownership changed")
	}
	labels := job.Labels
	if labels["tideproject.k8s/project-uid"] != scope.Spec.ProjectRef.UID || labels["tideproject.k8s/task-uid"] != string(scope.UID) || labels["tideproject.k8s/stage-uid"] != string(scope.UID) || labels["tideproject.k8s/role"] != "verifier" || labels["tideproject.k8s/attempt"] != strconv.FormatInt(int64(e.Attempt), 10) || labels["tideproject.k8s/estimated-cost"] != strconv.FormatInt(e.Reservation.Cents, 10) || labels["tideproject.k8s/verify-seat"] != "" {
		return fmt.Errorf("outcome accounting Job provenance changed")
	}
	if activated := job.Annotations[stageJobActivatedAnnotation]; activated != "" && activated != string(job.UID) {
		return fmt.Errorf("outcome activation receipt changed")
	}
	return nil
}

func (r *StageReconciler) recoverStageOutcomeJobIdentity(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, lease *stageadmission.AdmissionLease) (bool, error) {
	e := scope.Status.VerificationExecution
	if e.JobUID != "" || e.State != stageExecutionRequested {
		return false, nil
	}
	var job batchv1.Job
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job); err != nil {
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return true, err
	}
	check := func(ctx context.Context, current *tidev1.Stage, _ *tidev1.StageOutcomeExecution) error {
		if _, err := r.stageOutcomeAccountingIdentity(ctx, current); err != nil {
			return err
		}
		owner, err := r.stageOutcomeCompletionProject(ctx, current)
		if err != nil {
			return err
		}
		if err := lease.CheckProject(ctx, owner); err != nil {
			return err
		}
		if _, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, current); err != nil {
			return err
		}
		if err := r.checkStageOutcomeJobIdentity(ctx, current, &job); err != nil {
			return err
		}
		return r.fenceStageOutcomeObject(ctx, &job)
	}
	next := e.DeepCopy()
	next.JobUID, next.State = string(job.UID), stageExecutionRunning
	_, err := (stageadmission.OutcomeExecutionStore{Reader: r.APIReader, Status: r.Status(), Check: check}).Write(ctx, scope, next)
	return true, err
}
