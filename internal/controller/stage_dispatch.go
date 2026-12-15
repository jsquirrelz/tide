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
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// dispatchStagePlanner composes admission through activation under one renewable
// Project Lease. Normal reconciliation remains gated pending runtime qualification.
func (r *StageReconciler) dispatchStagePlanner(ctx context.Context, expected *tidev1.Stage, pvc string) (_ *tidev1.Stage, _ *batchv1.Job, resultErr error) {
	ctx = admissionTimingContext(ctx, admissionTimingPlannerRole, expected)
	defer stageadmission.BeginAdmission(ctx, "dispatch")(&resultErr)

	if r.APIReader == nil || r.Client == nil || r.Deps.Reservations == nil || r.Deps.EndpointAdmission == nil || r.Deps.EndpointAdmission.ReadyForDispatch == nil || !r.Deps.EndpointAdmission.ReadyForDispatch() || expected == nil || expected.UID == "" || expected.Status.PlannerExecution == nil || pvc == "" {
		return nil, nil, fmt.Errorf("stage dispatch requires current identity, workspace and recovered admission dependencies")
	}
	var current tidev1.Stage
	if err := stageadmission.MeasureAdmissionError(ctx, "current-read", func() error { return r.APIReader.Get(ctx, client.ObjectKeyFromObject(expected), &current) }); err != nil {
		return nil, nil, err
	}
	if current.UID != expected.UID || current.Status.PlannerExecution == nil || current.Status.PlannerExecution.ID != expected.Status.PlannerExecution.ID {
		return nil, nil, fmt.Errorf("stage dispatch attempt changed")
	}
	ancestry, err := stageadmission.MeasureAdmission(ctx, "ancestry-read", func() (*stageadmission.Ancestry, error) {
		return stageadmission.ReadAncestry(ctx, r.APIReader, &current)
	})
	if err != nil {
		return nil, nil, err
	}
	lease, err := stageadmission.MeasureAdmission(ctx, "lease-acquire", func() (*stageadmission.AdmissionLease, error) {
		return (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, ancestry.Project, string(uuid.NewUUID()))
	})
	if err != nil {
		return nil, nil, err
	}
	var scope *tidev1.Stage
	var job *batchv1.Job
	err = lease.Run(ctx, func(workCtx context.Context) error {
		var dispatchErr error
		scope, job, dispatchErr = r.dispatchStagePlannerWithLease(workCtx, &current, pvc, lease)
		return dispatchErr
	})
	return scope, job, err
}

func (r *StageReconciler) dispatchStagePlannerWithLease(ctx context.Context, current *tidev1.Stage, pvc string, lease *stageadmission.AdmissionLease) (*tidev1.Stage, *batchv1.Job, error) {
	admission := budget.StageReservationAdmission{Reader: r.APIReader, Client: r.Client, Store: r.Deps.Reservations, Check: func(ctx context.Context, project *tidev1.Project, scope *tidev1.Stage) (timingErr error) {
		defer stageadmission.BeginAdmission(ctx, "reservation-check")(&timingErr)

		if _, err := stageadmission.MeasureAdmission(ctx, "verify-input", func() (*stageadmission.PlannerInput, error) {
			return r.verifyStageDispatchInput(ctx, scope, project, lease)
		}); err != nil {
			return err
		}
		_, err := r.jobAuthority().stageDispatchWorkspace(ctx, scope.Namespace, pvc)
		return err
	}}
	reserved, err := stageadmission.MeasureAdmission(ctx, "reserve", func() (*tidev1.Stage, error) { return admission.Reserve(ctx, current, r.Deps.ReserveEstimateCents) })
	if err != nil {
		return nil, nil, err
	}
	e := reserved.Status.PlannerExecution
	if e.State == stageExecutionRequested && e.DispatchStartedAt == nil {
		if _, err := stageadmission.MeasureAdmission(ctx, "claim", func() (*tidev1.Project, error) { return admission.ClaimBypass(ctx, reserved) }); err != nil {
			return nil, nil, err
		}
	}
	check := func(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, job *batchv1.Job) (timingErr error) {
		defer stageadmission.BeginAdmission(ctx, "job-check")(&timingErr)

		input, err := stageadmission.MeasureAdmission(ctx, "verify-input", func() (*stageadmission.PlannerInput, error) {
			return r.verifyStageDispatchInput(ctx, scope, project, lease)
		})
		if err != nil {
			return err
		}
		if err := r.checkStagePlannerJobSpec(ctx, scope, project, input, pvc, job); err != nil {
			return err
		}
		if job.UID != "" {
			if err := r.Deps.EndpointAdmission.CheckExisting(ctx, job); err != nil {
				return err
			}
		}
		return lease.Check(ctx)
	}
	binder := stagePlannerJobBinder{Reader: r.APIReader, Client: r.Client, Check: check,
		Build: func(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project) (_ *batchv1.Job, timingErr error) {
			defer stageadmission.BeginAdmission(ctx, "job-build")(&timingErr)

			input, err := stageadmission.MeasureAdmission(ctx, "verify-input", func() (*stageadmission.PlannerInput, error) {
				return r.verifyStageDispatchInput(ctx, scope, project, lease)
			})
			if err != nil {
				return nil, err
			}
			return r.buildStagePlannerJobWithCredentials(ctx, scope, project, input, pvc)
		}, Create: func(ctx context.Context, job *batchv1.Job) (timingErr error) {
			defer stageadmission.BeginAdmission(ctx, "job-create")(&timingErr)

			return r.Deps.EndpointAdmission.Create(ctx, r.Client, job)
		},
	}
	bound, job, err := timedAdmissionPair(ctx, "job-bind", func() (*tidev1.Stage, *batchv1.Job, error) { return binder.Ensure(ctx, reserved) })
	if err != nil {
		return nil, nil, err
	}
	started, err := stageadmission.MeasureAdmission(ctx, "activate", func() (*batchv1.Job, error) {
		return (stagePlannerJobStarter{Reader: r.APIReader, Writer: r.Client, Check: check}).Start(ctx, bound, job)
	})
	return bound, started, err
}
