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
func (r *StageReconciler) dispatchStagePlanner(ctx context.Context, expected *tidev1.Stage, pvc string) (*tidev1.Stage, *batchv1.Job, error) {
	if r.APIReader == nil || r.Client == nil || r.Deps.Reservations == nil || r.Deps.EndpointAdmission == nil || r.Deps.EndpointAdmission.ReadyForDispatch == nil || !r.Deps.EndpointAdmission.ReadyForDispatch() || expected == nil || expected.UID == "" || expected.Status.PlannerExecution == nil || pvc == "" {
		return nil, nil, fmt.Errorf("stage dispatch requires current identity, workspace and recovered admission dependencies")
	}
	var current tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, nil, err
	}
	if current.UID != expected.UID || current.Status.PlannerExecution == nil || current.Status.PlannerExecution.ID != expected.Status.PlannerExecution.ID {
		return nil, nil, fmt.Errorf("stage dispatch attempt changed")
	}
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, &current)
	if err != nil {
		return nil, nil, err
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, ancestry.Project, string(uuid.NewUUID()))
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
	admission := budget.StageReservationAdmission{Reader: r.APIReader, Client: r.Client, Store: r.Deps.Reservations, Check: func(ctx context.Context, project *tidev1.Project, scope *tidev1.Stage) error {
		if _, err := r.verifyStageDispatchInput(ctx, scope, project, lease); err != nil {
			return err
		}
		_, err := r.jobAuthority().stageDispatchWorkspace(ctx, scope.Namespace, pvc)
		return err
	}}
	reserved, err := admission.Reserve(ctx, current, r.Deps.ReserveEstimateCents)
	if err != nil {
		return nil, nil, err
	}
	e := reserved.Status.PlannerExecution
	if e.State == stageExecutionRequested && e.DispatchStartedAt == nil {
		if _, err := admission.ClaimBypass(ctx, reserved); err != nil {
			return nil, nil, err
		}
	}
	check := func(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project, job *batchv1.Job) error {
		input, err := r.verifyStageDispatchInput(ctx, scope, project, lease)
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
		Build: func(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project) (*batchv1.Job, error) {
			input, err := r.verifyStageDispatchInput(ctx, scope, project, lease)
			if err != nil {
				return nil, err
			}
			return r.buildStagePlannerJobWithCredentials(ctx, scope, project, input, pvc)
		}, Create: func(ctx context.Context, job *batchv1.Job) error {
			return r.Deps.EndpointAdmission.Create(ctx, r.Client, job)
		},
	}
	bound, job, err := binder.Ensure(ctx, reserved)
	if err != nil {
		return nil, nil, err
	}
	started, err := (stagePlannerJobStarter{Reader: r.APIReader, Writer: r.Client, Check: check}).Start(ctx, bound, job)
	return bound, started, err
}
