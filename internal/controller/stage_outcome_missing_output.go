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
	"strconv"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Unknown records uncertainty without inventing output, provider billing or a
// Job UID. The reserved estimate remains charged under the original ancestry.
func (r *StageReconciler) settleMissingStageOutcomeOutput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope)
	if err != nil {
		return err
	}
	e := scope.Status.VerificationExecution
	wasUnknown := e.State == stageExecutionUnknown
	check := func(ctx context.Context, current *tidev1.Stage, _ *tidev1.StageOutcomeExecution) error {
		owner, err := r.stageOutcomeCompletionProject(ctx, current)
		if err != nil {
			return err
		}
		if err := lease.CheckProject(ctx, owner); err != nil {
			return err
		}
		if current.Status.VerificationExecution.Output != nil {
			return fmt.Errorf("unknown outcome cannot replace published output")
		}
		if _, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, current); err != nil {
			return err
		}
		if !wasUnknown {
			if _, _, err := stageadmission.RecoverOutcomeOutput(ctx, repo, current); !errors.Is(err, stageadmission.ErrOutcomeOutputMissing) {
				if err != nil {
					return err
				}
				return fmt.Errorf("outcome output appeared during missing recovery")
			}
		} else {
			return r.checkStageOutcomeSettlementStopped(ctx, current)
		}
		return r.checkStageOutcomeJobAbsent(ctx, current)
	}
	next := e.DeepCopy()
	if !wasUnknown {
		next.State = stageExecutionUnknown
		finished := outcomeCompletionTime(e)
		next.FinishedAt = &finished
	}
	terminal, err := (stageadmission.OutcomeExecutionStore{Reader: r.APIReader, Status: r.Status(), Check: check}).Write(ctx, scope, next)
	if err != nil {
		return err
	}
	if err := check(ctx, terminal, next); err != nil {
		return err
	}
	usage := dispatch.Usage{CostUnknown: true, CostSource: "reservation-unsettled", EstimatedCostCents: e.Reservation.Cents}
	if endpoint := input.Provider.Endpoint; endpoint != nil {
		usage.EndpointName, usage.EndpointDigest = endpoint.Name, endpoint.Digest
		usage.EstimatedCostCents = max(usage.EstimatedCostCents, endpoint.ReserveCents)
	}
	if err := budget.RollUpVerifierUsage(ctx, r.Client, project, terminal, usage, e.ID); err != nil {
		return err
	}
	return r.archiveStageOutcomeSettlement(ctx, repo, terminal, project, lease)
}

func (r *StageReconciler) checkStageOutcomeJobAbsent(ctx context.Context, scope *tidev1.Stage) error {
	if scope.Status.VerificationExecution.JobUID != "" {
		if err := r.checkStageOutcomeOutputStopped(ctx, scope); err != nil {
			return err
		}
	} else {
		if err := r.checkUnboundStageOutcomeAbsent(ctx, scope); err != nil {
			return err
		}
	}
	var job batchv1.Job
	err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Status.VerificationExecution.JobName}, &job)
	if apierrors.IsNotFound(err) {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("outcome Job requires identity recovery before absence settlement")
}

func (r *StageReconciler) checkUnboundStageOutcomeAbsent(ctx context.Context, expected *tidev1.Stage) error {
	scope, err := r.stageOutcomeAccountingIdentity(ctx, expected)
	if err != nil {
		return err
	}
	e := scope.Status.VerificationExecution
	if e.JobUID != "" || e.Output != nil || e.State != stageExecutionRequested && e.State != stageExecutionUnknown {
		return fmt.Errorf("unbound outcome absence requires uncertain original dispatch")
	}
	var job batchv1.Job
	key := client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}
	if err := r.APIReader.Get(ctx, key, &job); !apierrors.IsNotFound(err) {
		if err != nil {
			return err
		}
		return fmt.Errorf("unbound outcome Job requires original identity recovery")
	}
	var pods corev1.PodList
	if err := r.APIReader.List(ctx, &pods, client.InNamespace(scope.Namespace), client.Limit(4097)); err != nil {
		return err
	}
	if pods.ResourceVersion == "" || pods.Continue != "" || len(pods.Items) > 4096 {
		return fmt.Errorf("unbound outcome Pod inventory is incomplete or exceeds bound")
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		owner := metav1.GetControllerOf(pod)
		named := owner != nil && owner.Name == e.JobName || pod.Labels["batch.kubernetes.io/job-name"] == e.JobName || pod.Labels["job-name"] == e.JobName
		attempt := pod.Labels["tideproject.k8s/stage-uid"] == string(scope.UID) && pod.Labels["tideproject.k8s/role"] != "planner" && (pod.Labels["tideproject.k8s/attempt"] == "" || pod.Labels["tideproject.k8s/attempt"] == strconv.FormatInt(int64(e.Attempt), 10))
		if named || attempt {
			return errStageOutcomeExecutionActive
		}
	}
	if err := r.fenceStageOutcomeObject(ctx, scope); err != nil {
		return err
	}
	if err := r.fenceStageOutcomePodInventory(ctx, scope, &pods, ""); err != nil {
		return err
	}
	if err := r.APIReader.Get(ctx, key, &job); !apierrors.IsNotFound(err) {
		if err != nil {
			return err
		}
		return fmt.Errorf("unbound outcome Job appeared during absence proof")
	}
	return ctx.Err()
}
