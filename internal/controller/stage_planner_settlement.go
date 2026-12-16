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
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *StageReconciler) archiveStagePlannerSettlement(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	return r.persistStagePlannerSettlement(ctx, scope, project, lease, r.checkStagePlannerSettlementStopped)
}

func (r *StageReconciler) persistStagePlannerSettlement(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease, stopped func(context.Context, *tidev1.Stage) error) error {
	repo, err := r.stageRepository(scope)
	if err != nil {
		return err
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	_, err = (stageadmission.PlannerSettlementWriter{Reader: r.APIReader, Repository: repo, AuthorName: name, AuthorEmail: email, Check: func(ctx context.Context, current *tidev1.Stage) error {
		owner, err := r.stageOutcomeCompletionProject(ctx, current)
		if err != nil {
			return err
		}
		if owner.Status.Budget.PendingUsage != nil {
			return fmt.Errorf("planner archive requires cleared Project transaction")
		}
		if err := lease.CheckProject(ctx, owner); err != nil {
			return err
		}
		return stopped(ctx, current)
	}}).Persist(ctx, scope)
	return err
}

func (r *StageReconciler) checkStagePlannerSettlementStopped(ctx context.Context, scope *tidev1.Stage) error {
	e := scope.Status.PlannerExecution
	if e == nil || !e.Settled || e.SettledCostCents == nil || e.DispatchStartedAt == nil {
		return fmt.Errorf("planner archive requires its original settled dispatch")
	}
	if err := r.checkStageOutputStopped(ctx, scope); err != nil {
		return err
	}
	var job batchv1.Job
	key := client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}
	err := r.APIReader.Get(ctx, key, &job)
	missing := apierrors.IsNotFound(err)
	if err != nil && !missing {
		return err
	}
	if !missing && (!isJobTerminal(&job) || job.Status.Active != 0 || string(job.UID) != e.JobUID) {
		return fmt.Errorf("planner archive waits for the original terminal Job")
	}
	var pods corev1.PodList
	if err := r.APIReader.List(ctx, &pods, client.InNamespace(scope.Namespace), client.Limit(4097)); err != nil {
		return err
	}
	if pods.ResourceVersion == "" || pods.Continue != "" || len(pods.Items) > 4096 {
		return fmt.Errorf("planner archive Pod inventory is incomplete or exceeds bound")
	}
	uid := e.JobUID
	for i := range pods.Items {
		pod := &pods.Items[i]
		nextUID, candidate, err := stageAccountingPod(scope, e, pod, uid, "verifier")
		if err != nil {
			return err
		}
		if !candidate {
			continue
		}
		uid = nextUID
		if pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed {
			return fmt.Errorf("planner archive waits for the original stopped Pods")
		}
		if err := r.fenceStageOutcomeObject(ctx, pod); err != nil {
			return err
		}
	}
	if err := r.fenceStageOutcomeObject(ctx, scope); err != nil {
		return err
	}
	if err := r.fenceStageAccountingPodInventory(ctx, scope, e, &pods, uid, "verifier"); err != nil {
		return err
	}
	if !missing {
		return r.fenceStageOutcomeObject(ctx, &job)
	}
	if err := r.APIReader.Get(ctx, key, &job); !apierrors.IsNotFound(err) {
		if err != nil {
			return err
		}
		return fmt.Errorf("planner Job appeared during archive observation")
	}
	return ctx.Err()
}
