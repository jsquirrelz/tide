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

func (r *TaskReconciler) dispatchStageTaskCheck(ctx context.Context, expected *tidev1.Task) (*tidev1.Task, *batchv1.Job, error) {
	if !r.stageTaskCheckDispatchConfigured() || expected == nil || expected.UID == "" {
		return nil, nil, fmt.Errorf("stage Task check dispatch requires recovered accounting and configured worker admission")
	}
	var current tidev1.Task
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, nil, err
	}
	if current.UID != expected.UID || !current.DeletionTimestamp.IsZero() || !sameStageTaskCheckAttempt(expected, &current) {
		return nil, nil, fmt.Errorf("stage Task check dispatch identity changed")
	}
	ancestry, err := stageadmission.ReadTaskAncestry(ctx, r.Deps.CompletionReader, &current)
	if err != nil {
		return nil, nil, err
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.Deps.CompletionReader, Writer: r.Client}).Acquire(ctx, ancestry.Project, string(uuid.NewUUID()))
	if err != nil {
		return nil, nil, err
	}
	var scope *tidev1.Task
	var job *batchv1.Job
	err = lease.Run(ctx, func(ctx context.Context) error {
		repo, err := openStageRepository(r.StageWorkspaceRoot, string(ancestry.Project.UID))
		if err != nil {
			return err
		}
		prepared, err := r.prepareStageTaskCheckWithLease(ctx, repo, &current, lease)
		if err != nil {
			return err
		}
		input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, prepared)
		if err != nil {
			return err
		}
		estimate := r.Deps.ReserveEstimateCents
		if endpoint := input.Provider.Endpoint; endpoint != nil {
			estimate = max(estimate, endpoint.ReserveCents)
		}
		admission := budget.StageTaskCheckReservationAdmission{Reader: r.Deps.CompletionReader, Client: r.Client, Store: r.Deps.Reservations,
			Check: func(ctx context.Context, p *tidev1.Project, task *tidev1.Task) error {
				additional := estimate
				if task.Status.StageCheckExecution.Reservation != nil {
					additional = 0
				}
				_, err := r.verifyStageTaskCheckDispatchInput(ctx, repo, task, p, lease, additional)
				return err
			},
		}
		reserved, err := admission.Reserve(ctx, prepared, estimate)
		if err != nil {
			return err
		}
		if e := reserved.Status.StageCheckExecution; e.State == stageExecutionRequested && e.DispatchStartedAt == nil {
			if _, err := admission.ClaimBypass(ctx, reserved); err != nil {
				return err
			}
		}
		check := func(ctx context.Context, task *tidev1.Task, p *tidev1.Project, job *batchv1.Job) error {
			input, err := r.verifyStageTaskCheckDispatchInput(ctx, repo, task, p, lease, 0)
			if err != nil {
				return err
			}
			if err := r.checkStageTaskCheckJobSpec(ctx, task, p, input, r.sharedPVCName(), job); err != nil {
				return err
			}
			if job.UID != "" {
				if err := r.Deps.EndpointAdmission.CheckExisting(ctx, job); err != nil {
					return err
				}
			}
			return lease.Check(ctx)
		}
		binder := stageTaskCheckJobBinder{Reader: r.Deps.CompletionReader, Client: r.Client, Check: check,
			Build: func(ctx context.Context, task *tidev1.Task, p *tidev1.Project) (*batchv1.Job, error) {
				input, err := r.verifyStageTaskCheckDispatchInput(ctx, repo, task, p, lease, 0)
				if err != nil {
					return nil, err
				}
				return r.buildStageTaskCheckJobWithCredentials(ctx, task, p, input, r.sharedPVCName())
			},
			Create: func(ctx context.Context, job *batchv1.Job) error {
				return r.Deps.EndpointAdmission.Create(ctx, r.Client, job)
			},
		}
		scope, job, err = binder.Ensure(ctx, reserved)
		if err != nil {
			return err
		}
		job, err = (stageTaskCheckJobStarter{Reader: r.Deps.CompletionReader, Writer: r.Client, Check: check}).Start(ctx, scope, job)
		return err
	})
	return scope, job, err
}

func (r *TaskReconciler) stageTaskCheckDispatchConfigured() bool {
	return r.Client != nil && r.Deps.CompletionReader != nil && r.Deps.Reservations != nil && r.Deps.ReserveEstimateCents > 0 && r.Deps.EndpointAdmission != nil && r.Deps.EndpointAdmission.ExecutorCapacity > 0 && r.Deps.EndpointAdmission.ReadyForDispatch != nil && r.Deps.EndpointAdmission.ReadyForDispatch()
}

func sameStageTaskCheckAttempt(expected, current *tidev1.Task) bool {
	if expected.Status.StageCheckExecution == nil {
		return current.Status.StageCheckExecution == nil
	}
	return current.Status.StageCheckExecution != nil && current.Status.StageCheckExecution.ID == expected.Status.StageCheckExecution.ID
}
