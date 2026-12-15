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
	"reflect"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// This writes only a replacement check intent. The ordinary dispatch path must
// independently recover admission, reserve, bind and activate its new Job.
func (r *TaskReconciler) prepareStageTaskIntegrationRecheck(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease) (*tidev1.Task, error) {
	if !r.StageTaskDispatchEnabled || !r.stageTaskCheckDispatchConfigured() || task.Status.StageCheckExecution == nil {
		return nil, fmt.Errorf("task integration recheck requires configured development admission")
	}
	previous := task.Status.StageCheckExecution.DeepCopy()
	if previous.State != stageExecutionCompleted || !previous.Settled || previous.FinishedAt == nil {
		return nil, fmt.Errorf("task integration recheck requires a paid completed predecessor")
	}
	requested := metav1.NewTime(r.stageTaskCheckNow().UTC().Truncate(time.Second))
	if requested.Before(previous.FinishedAt) {
		return nil, fmt.Errorf("task integration recheck clock precedes completed predecessor")
	}
	input, project, err := r.stageTaskCheckPreparationInputForBase(ctx, repo, task, lease, true, requested.Time)
	if err != nil {
		return nil, err
	}
	check := func(ctx context.Context, current *tidev1.Task, expected *stageadmission.TaskCheckInput) error {
		e := current.Status.StageCheckExecution
		if e == nil || e.Attempt != previous.Attempt && e.Attempt != previous.Attempt+1 {
			return fmt.Errorf("task integration recheck predecessor changed")
		}
		replacing := e.Attempt == previous.Attempt
		if replacing && !reflect.DeepEqual(e, previous) {
			return fmt.Errorf("task integration recheck paid predecessor changed")
		}
		actual, owner, err := r.stageTaskCheckPreparationInputForBase(ctx, repo, current, lease, replacing, requested.Time)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(actual, expected) {
			return fmt.Errorf("task integration recheck base or authority changed")
		}
		window, err := readStageTaskCheckWindow(ctx, repo, current)
		if err != nil {
			return err
		}
		estimate := r.Deps.ReserveEstimateCents
		if endpoint := expected.Provider.Endpoint; endpoint != nil {
			estimate = max(estimate, endpoint.ReserveCents)
		}
		if window.settled > owner.Status.Budget.CostSpentCents {
			return fmt.Errorf("task integration recheck charges exceed acknowledged Project usage")
		}
		if err := window.checkAdmission(r.stageTaskCheckNow(), expected.Caps, estimate, replacing); err != nil {
			return err
		}
		return lease.CheckProject(ctx, owner)
	}
	if err := check(ctx, task, input); err != nil {
		return nil, err
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	return (stageadmission.TaskCheckIntentWriter{Reader: r.Deps.CompletionReader, Status: r.Status(), Repository: repo, AuthorName: name, AuthorEmail: email, Check: check}).Ensure(ctx, task, input, previous.Attempt+1, requested)
}
