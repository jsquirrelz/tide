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
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *TaskReconciler) dispatchStageTaskCheck(ctx context.Context, expected *tidev1.Task) (_ *tidev1.Task, _ *batchv1.Job, resultErr error) {
	ctx = admissionTimingContext(ctx, admissionTimingCheckRole, expected)
	defer stageadmission.BeginAdmission(ctx, "dispatch")(&resultErr)

	if !r.stageTaskCheckDispatchConfigured() || expected == nil || expected.UID == "" {
		return nil, nil, fmt.Errorf("stage Task check dispatch requires recovered accounting and configured worker admission")
	}
	var current tidev1.Task
	if err := stageadmission.MeasureAdmissionError(ctx, "current-read", func() error { return r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(expected), &current) }); err != nil {
		return nil, nil, err
	}
	if current.UID != expected.UID || !current.DeletionTimestamp.IsZero() || !sameStageTaskCheckAttempt(expected, &current) {
		return nil, nil, fmt.Errorf("stage Task check dispatch identity changed")
	}
	ancestry, err := stageadmission.MeasureAdmission(ctx, "ancestry-read", func() (*stageadmission.Ancestry, error) {
		return stageadmission.ReadTaskAncestry(ctx, r.Deps.CompletionReader, &current)
	})
	if err != nil {
		return nil, nil, err
	}
	// An occupied verifier should not repeatedly acquire a Project writer
	// lease while siblings prepare work. Only a confirmed capacity wait can
	// short-circuit this read. Defer other observations (including an unsealed
	// revision) to the fenced path so a competing writer keeps its usual hold.
	// The normal path repeats the proof before writing the intent.
	if stageadmission.CurrentTaskCheck(&current) == nil {
		if err := stageadmission.MeasureAdmissionError(ctx, "capacity-preview", func() error {
			return stageadmission.VerifyTaskCheckCapacity(ctx, r.Deps.CompletionReader, &current, defaultVerifierConcurrencyCap, r.stageTaskCheckNow())
		}); errors.Is(err, stageadmission.ErrVerifierCapacityFull) {
			return nil, nil, err
		}
	}
	lease, err := stageadmission.MeasureAdmission(ctx, "lease-acquire", func() (*stageadmission.AdmissionLease, error) {
		return acquireStageWork(ctx, "task-check-dispatch", r.Deps.CompletionReader, r.Client, ancestry.Project)
	})
	if err != nil {
		return nil, nil, err
	}
	var scope *tidev1.Task
	var job *batchv1.Job
	err = lease.Run(ctx, func(ctx context.Context) error {
		repo, err := stageadmission.MeasureAdmission(ctx, "repository-open", func() (*gogit.Repository, error) {
			return openStageRepository(r.StageWorkspaceRoot, string(ancestry.Project.UID))
		})
		if err != nil {
			return err
		}
		prepared, err := stageadmission.MeasureAdmission(ctx, "prepare", func() (*tidev1.Task, error) { return r.prepareStageTaskCheckWithLease(ctx, repo, &current, lease) })
		if err != nil {
			return err
		}
		input, err := stageadmission.MeasureAdmission(ctx, "input-read", func() (*stageadmission.TaskCheckInput, error) {
			return stageadmission.ReadTaskCheckExecutionInput(ctx, repo, prepared)
		})
		if err != nil {
			return err
		}
		if err := r.stageTaskRepairAdmission(ctx, repo, prepared, ancestry.Project, lease, input.Subject.ParentPlan, true, true, 0); err != nil {
			return err
		}
		estimate := r.Deps.ReserveEstimateCents
		if endpoint := input.Provider.Endpoint; endpoint != nil {
			estimate = max(estimate, endpoint.ReserveCents)
		}
		admission := budget.StageTaskCheckReservationAdmission{Reader: r.Deps.CompletionReader, Client: r.Client, Store: r.Deps.Reservations,
			Check: func(ctx context.Context, p *tidev1.Project, task *tidev1.Task) (timingErr error) {
				defer stageadmission.BeginAdmission(ctx, "reservation-check")(&timingErr)

				additional := estimate
				if task.Status.StageCheckExecution.Reservation != nil {
					additional = 0
				}
				_, err := stageadmission.MeasureAdmission(ctx, "verify-input", func() (*stageadmission.TaskCheckInput, error) {
					return r.verifyStageTaskCheckDispatchInput(ctx, repo, task, p, lease, additional)
				})
				return err
			},
		}
		reserved, err := stageadmission.MeasureAdmission(ctx, "reserve", func() (*tidev1.Task, error) { return admission.Reserve(ctx, prepared, estimate) })
		if err != nil {
			return err
		}
		if e := reserved.Status.StageCheckExecution; e.State == stageExecutionRequested && e.DispatchStartedAt == nil {
			if _, err := stageadmission.MeasureAdmission(ctx, "claim", func() (*tidev1.Project, error) { return admission.ClaimBypass(ctx, reserved) }); err != nil {
				return err
			}
		}
		check := func(ctx context.Context, task *tidev1.Task, p *tidev1.Project, job *batchv1.Job) (timingErr error) {
			defer stageadmission.BeginAdmission(ctx, "job-check")(&timingErr)

			input, err := stageadmission.MeasureAdmission(ctx, "verify-input", func() (*stageadmission.TaskCheckInput, error) {
				return r.verifyStageTaskCheckDispatchInput(ctx, repo, task, p, lease, 0)
			})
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
		binder := stageTaskCheckJobBinder{Reader: r.Deps.CompletionReader, Client: r.Client, Check: check, BindingLease: lease,
			Build: func(ctx context.Context, task *tidev1.Task, p *tidev1.Project) (_ *batchv1.Job, timingErr error) {
				defer stageadmission.BeginAdmission(ctx, "job-build")(&timingErr)

				input, err := stageadmission.MeasureAdmission(ctx, "verify-input", func() (*stageadmission.TaskCheckInput, error) {
					return r.verifyStageTaskCheckDispatchInput(ctx, repo, task, p, lease, 0)
				})
				if err != nil {
					return nil, err
				}
				return r.buildStageTaskCheckJobWithCredentials(ctx, task, p, input, r.sharedPVCName())
			},
			CreateWithIntent: r.createStageTaskJob,
			Finalize: func(ctx context.Context, job *batchv1.Job) (time.Time, error) {
				return r.sealPreparedTask(ctx, lease, ancestry.Project, prepared, job)
			},
		}
		scope, job, err = timedAdmissionPair(ctx, "job-bind", func() (*tidev1.Task, *batchv1.Job, error) { return binder.Ensure(ctx, reserved) })
		if err != nil {
			return err
		}
		job, err = stageadmission.MeasureAdmission(ctx, "activate", func() (*batchv1.Job, error) {
			return (stageTaskCheckJobStarter{Reader: r.Deps.CompletionReader, Writer: r.Client, Check: check, FinalCheck: func(ctx context.Context, task *tidev1.Task, job *batchv1.Job) error {
				return r.checkActivation(ctx, lease, ancestry.Project, task, job, repo)
			}}).Start(ctx, scope, job)
		})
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
