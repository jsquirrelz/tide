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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Compose only the initial independent attempt under its original Project Lease.
// Normal production dispatch remains disabled. Completion, missing/deleting Job
// recovery, replacements and acceptance have separate qualification boundaries.
func (r *StageReconciler) dispatchStageOutcome(ctx context.Context, expected *tidev1.Stage) (*tidev1.Stage, *batchv1.Job, error) {
	_, scope, job, err := r.prepareAndDispatchStageOutcome(ctx, expected)
	return scope, job, err
}

// Normal reconciliation keeps initial preparation and dispatch under one Lease.
// The prepared result remains available after a later dispatch interruption;
// callers must observe durable status without undoing protected work.
func (r *StageReconciler) prepareAndDispatchStageOutcome(ctx context.Context, expected *tidev1.Stage) (_ *tidev1.Stage, _ *tidev1.Stage, _ *batchv1.Job, resultErr error) {
	ctx = admissionTimingContext(ctx, admissionTimingOutcomeRole, expected)
	defer stageadmission.BeginAdmission(ctx, "dispatch")(&resultErr)

	if !r.stageOutcomeDispatchConfigured() || expected == nil || expected.UID == "" {
		return nil, nil, nil, fmt.Errorf("stage outcome dispatch requires recovered accounting and configured worker admission")
	}
	var current tidev1.Stage
	if err := stageadmission.MeasureAdmissionError(ctx, "current-read", func() error { return r.APIReader.Get(ctx, client.ObjectKeyFromObject(expected), &current) }); err != nil {
		return nil, nil, nil, err
	}
	if current.UID != expected.UID || !current.DeletionTimestamp.IsZero() || !sameStageOutcomeAttempt(expected, &current) {
		return nil, nil, nil, fmt.Errorf("stage outcome dispatch identity changed")
	}
	ancestry, err := stageadmission.MeasureAdmission(ctx, "ancestry-read", func() (*stageadmission.Ancestry, error) {
		return stageadmission.ReadAncestry(ctx, r.APIReader, &current)
	})
	if err != nil {
		return nil, nil, nil, err
	}
	if current.Status.VerificationExecution == nil && current.Status.AdmittedRevision != nil {
		if err := r.checkPendingOutcomeChildren(ctx, ancestry.Project, &current); err != nil {
			return nil, nil, nil, err
		}
	}
	lease, err := stageadmission.MeasureAdmission(ctx, "lease-acquire", func() (*stageadmission.AdmissionLease, error) {
		return acquireStageWork(ctx, "outcome-dispatch", r.APIReader, r.Client, ancestry.Project)
	})
	if err != nil {
		return nil, nil, nil, err
	}
	var prepared *tidev1.Stage
	var scope *tidev1.Stage
	var job *batchv1.Job
	err = lease.Run(ctx, func(ctx context.Context) error {
		repo, err := stageadmission.MeasureAdmission(ctx, "repository-open", func() (*gogit.Repository, error) { return r.stageRepository(&current) })
		if err != nil {
			return err
		}
		prepared, scope, job, err = r.dispatchStageOutcomeWithLease(ctx, repo, &current, lease)
		return err
	})
	return prepared, scope, job, err
}

// Avoid competing with the workers needed to make this parent eligible: a
// child's acceptance publication takes the same Project Lease. Only absence
// can hold initial work here. Admission still authenticates the complete
// sealed batch and every acceptance under the original Project Lease.
func (r *StageReconciler) checkPendingOutcomeChildren(ctx context.Context, project *tidev1.Project, parent *tidev1.Stage) error {
	inventory, err := stageadmission.ReadProjectInventory(ctx, r.APIReader, project)
	if err != nil {
		return err
	}
	record := parent.Status.AdmittedRevision
	switch record.ChildMode {
	case "tasks":
		var pending error
		var repo *gogit.Repository
		for i := range inventory.Tasks {
			task := &inventory.Tasks[i]
			ref := task.Spec.StageRef
			if ref == nil || ref.Name != parent.Name || ref.UID != string(parent.UID) || ref.Revision != record.Key.Revision ||
				ref.PlanDigest != record.Key.PlanDigest {
				continue
			}
			// Stopped work never becomes eligible, so report it before siblings
			// that can still finish.
			if stageadmission.CurrentTaskCheck(task) != nil {
				stopped := stoppedTaskCheck(task)
				if (pending == nil || stopped != "") && r.outcomeChildReceiptAbsent(ctx, &repo, parent, task) {
					if stopped != "" {
						return fmt.Errorf("stage outcome child %s UID %s: %s: %w", task.Name, task.UID, stopped, stageadmission.ErrTaskAcceptanceMissing)
					}
					pending = fmt.Errorf("stage outcome child %s UID %s revision %d: %w", task.Name, task.UID, ref.Revision, stageadmission.ErrTaskAcceptanceMissing)
				}
				continue
			}
			if e := task.Status.StageExecution; e != nil && e.Settled && (e.State == stageExecutionFailed || e.State == stageExecutionUnknown) {
				return fmt.Errorf("stage outcome child %s UID %s executor %s is %s. %s: %w", task.Name, task.UID, e.ID, e.State, stageTaskReplacement(*ref), stageadmission.ErrTaskAcceptancePending)
			}
			if pending == nil {
				pending = fmt.Errorf("stage outcome child %s UID %s revision %d: %w", task.Name, task.UID, ref.Revision, stageadmission.ErrTaskAcceptancePending)
			}
		}
		return pending
	case "stages":
		target := tidev1.ScopeRef{Kind: stageKind, Name: parent.Name, UID: string(parent.UID)}
		for i := range inventory.Stages {
			child := &inventory.Stages[i]
			ref := child.Spec.ParentAdmission
			if child.Spec.ParentRef == target && ref.Revision == record.Key.Revision && ref.PlanDigest == record.Key.PlanDigest &&
				child.Status.VerificationExecution == nil {
				return fmt.Errorf("stage outcome child %s UID %s revision %d: %w", child.Name, child.UID, ref.Revision, stageadmission.ErrStageAcceptancePending)
			}
		}
	}
	return nil
}

// outcomeChildReceiptAbsent reports a checked child whose current attempt has
// no acceptance receipt and whose Task did not change across that read. A
// Tidepool member, a read failure or a change reports false and leaves the
// decision to admission under the Lease.
func (r *StageReconciler) outcomeChildReceiptAbsent(ctx context.Context, repo **gogit.Repository, parent *tidev1.Stage, task *tidev1.Task) bool {
	e := task.Status.StageExecution
	if e == nil || task.Spec.Tidepool != nil || task.Labels[owner.LabelTidepoolRole] != "" {
		return false
	}
	if *repo == nil {
		opened, err := r.stageRepository(parent)
		if err != nil {
			return false
		}
		*repo = opened
	}
	if recorded, err := stageadmission.TaskAcceptanceRecorded(*repo, string(task.UID), e.ID); err != nil || recorded {
		return false
	}
	var fresh tidev1.Task
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(task), &fresh); err != nil {
		return false
	}
	return fresh.UID == task.UID && fresh.ResourceVersion == task.ResourceVersion
}

func (r *StageReconciler) stageOutcomeDispatchConfigured() bool {
	return r.OutcomeDispatchEnabled && r.Client != nil && r.APIReader != nil && r.Scheme != nil && r.SharedPVCName != "" && r.Deps.CredproxyImage != "" && r.Deps.TidePushImage != "" && r.Deps.Reservations != nil && r.Deps.Reservations.RecoveryReady() && r.Deps.ReserveEstimateCents > 0 && r.Deps.EndpointAdmission != nil && r.Deps.EndpointAdmission.Reader != nil && r.Deps.EndpointAdmission.ReadyForDispatch != nil && r.Deps.EndpointAdmission.ReadyForDispatch()
}
func sameStageOutcomeAttempt(expected, current *tidev1.Stage) bool {
	if expected.Status.VerificationExecution == nil {
		return current.Status.VerificationExecution == nil
	}
	return current.Status.VerificationExecution != nil && current.Status.VerificationExecution.ID == expected.Status.VerificationExecution.ID
}

func (r *StageReconciler) dispatchStageOutcomeWithLease(ctx context.Context, repo *gogit.Repository, current *tidev1.Stage, lease *stageadmission.AdmissionLease) (*tidev1.Stage, *tidev1.Stage, *batchv1.Job, error) {
	prepared, err := stageadmission.MeasureAdmission(ctx, "prepare", func() (*tidev1.Stage, error) { return r.prepareStageOutcomeWithLease(ctx, repo, current, lease) })
	if err != nil {
		return nil, nil, nil, err
	}
	input, err := stageadmission.MeasureAdmission(ctx, "input-read", func() (*stageadmission.OutcomeCheckInput, error) {
		return stageadmission.ReadOutcomeExecutionInput(ctx, repo, prepared)
	})
	if err != nil {
		return prepared, nil, nil, err
	}
	estimate := r.Deps.ReserveEstimateCents
	if endpoint := input.Provider.Endpoint; endpoint != nil {
		estimate = max(estimate, endpoint.ReserveCents)
	}
	admission := budget.StageOutcomeReservationAdmission{Reader: r.APIReader, Client: r.Client, Store: r.Deps.Reservations, Check: func(ctx context.Context, p *tidev1.Project, s *tidev1.Stage) (timingErr error) {
		defer stageadmission.BeginAdmission(ctx, "reservation-check")(&timingErr)

		_, err := stageadmission.MeasureAdmission(ctx, "verify-input", func() (*stageadmission.OutcomeCheckInput, error) {
			return r.verifyStageOutcomeDispatchInput(ctx, repo, s, p, lease, false)
		})
		return err
	}}
	reserved, err := stageadmission.MeasureAdmission(ctx, "reserve", func() (*tidev1.Stage, error) { return admission.Reserve(ctx, prepared, estimate) })
	if err != nil {
		return prepared, nil, nil, err
	}
	if e := reserved.Status.VerificationExecution; e.State == stageExecutionRequested && e.DispatchStartedAt == nil {
		if _, err := stageadmission.MeasureAdmission(ctx, "claim", func() (*tidev1.Project, error) { return admission.ClaimBypass(ctx, reserved) }); err != nil {
			return prepared, nil, nil, err
		}
	}
	check := func(ctx context.Context, s *tidev1.Stage, p *tidev1.Project, j *batchv1.Job) (timingErr error) {
		defer stageadmission.BeginAdmission(ctx, "job-check")(&timingErr)

		input, err := stageadmission.MeasureAdmission(ctx, "verify-input", func() (*stageadmission.OutcomeCheckInput, error) {
			return r.verifyStageOutcomeDispatchInput(ctx, repo, s, p, lease, true)
		})
		if err != nil {
			return err
		}
		if err := r.checkStageOutcomeJobSpec(ctx, s, p, input, r.SharedPVCName, j); err != nil {
			return err
		}
		if j.UID != "" {
			if err := r.Deps.EndpointAdmission.CheckExisting(ctx, j); err != nil {
				return err
			}
		}
		return lease.Check(ctx)
	}
	binder := stageOutcomeJobBinder{Reader: r.APIReader, Client: r.Client, Check: check,
		Build: func(ctx context.Context, s *tidev1.Stage, p *tidev1.Project) (_ *batchv1.Job, timingErr error) {
			defer stageadmission.BeginAdmission(ctx, "job-build")(&timingErr)

			input, err := stageadmission.MeasureAdmission(ctx, "verify-input", func() (*stageadmission.OutcomeCheckInput, error) {
				return r.verifyStageOutcomeDispatchInput(ctx, repo, s, p, lease, true)
			})
			if err != nil {
				return nil, err
			}
			return r.buildStageOutcomeJobWithCredentials(ctx, s, p, input, r.SharedPVCName)
		}, CreateWithIntent: r.createStageJob}
	bound, job, err := timedAdmissionPair(ctx, "job-bind", func() (*tidev1.Stage, *batchv1.Job, error) { return binder.Ensure(ctx, reserved) })
	if err != nil {
		return prepared, nil, nil, err
	}
	started, err := stageadmission.MeasureAdmission(ctx, "activate", func() (*batchv1.Job, error) {
		return (stageOutcomeJobStarter{Reader: r.APIReader, Writer: r.Client, Check: check}).Start(ctx, bound, job)
	})
	return prepared, bound, started, err
}

// Financial admission owns Reserve/ClaimBypass. All subsequent mutation checks
// authenticate the original current input and merged reserved headroom again.
func (r *StageReconciler) verifyStageOutcomeDispatchInput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease, reserved bool) (*stageadmission.OutcomeCheckInput, error) {
	if project == nil || lease == nil {
		return nil, fmt.Errorf("stage outcome dispatch requires original Project")
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return nil, err
	}
	// Guards between two writes of one admission share a full verification.
	fence := func() error { return (stagePlannerJobStarter{Reader: r.APIReader}).fence(ctx, scope, project) }
	return stageadmission.ReuseVerifiedInput(ctx, repo, "outcome", []any{scope, project, reserved, r.Deps.Reservations.Version(), r.Deps.Reservations.RecoveryReady()}, fence, func() (*stageadmission.OutcomeCheckInput, error) {
		return r.verifyStageOutcomeDispatchInputOnce(ctx, repo, scope, project, lease, reserved)
	})
}

func (r *StageReconciler) verifyStageOutcomeDispatchInputOnce(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease, reserved bool) (*stageadmission.OutcomeCheckInput, error) {
	read, err := r.readStageOutcomeDispatchInput(ctx, repo, scope, project, lease)
	if err != nil {
		return nil, err
	}
	stored, loop := read.input, read.loop
	estimate := r.Deps.ReserveEstimateCents
	if endpoint := stored.Provider.Endpoint; endpoint != nil {
		estimate = max(estimate, endpoint.ReserveCents)
	}
	accounting := budget.StageVerificationLoopAccounting{Reader: r.APIReader, Repository: repo, Store: r.Deps.Reservations,
		Now: r.stageOutcomeNow, WorkerGraceSeconds: new(int64(podjob.DefaultWallClockGraceSeconds)),
		Check: func(ctx context.Context, original *tidev1.Project, _ *tidev1.Stage) (timingErr error) {
			defer stageadmission.BeginAdmission(ctx, "reservation-check")(&timingErr)

			if err := stageadmission.FenceVersion("stage outcome loop Project changed during financial admission", project, original, true); err != nil {
				return err
			}
			return lease.CheckProject(ctx, original)
		}}
	if err := accounting.CheckAdmission(ctx, scope, loop.Members()[0].ID, scope.Status.VerificationExecution.ID, estimate); err != nil {
		return nil, err
	}
	if reserved {
		if err := (budget.StageOutcomeReservationAdmission{Reader: r.APIReader, Store: r.Deps.Reservations}).CheckReservedHeadroom(ctx, scope, project); err != nil {
			return nil, err
		}
	}
	if err := loop.Check(ctx, repo); err != nil {
		return nil, err
	}
	return stored, lease.CheckProject(ctx, project)
}

type stageOutcomeDispatchRead struct {
	input *stageadmission.OutcomeCheckInput
	loop  *stageadmission.VerificationLoop
}

// Only this synchronous read-only validation shares a bounded native proof.
// Its final object/reference fence precedes the two independent financial
// observations; no proof survives a mutation. Another guard of the same read
// session reuses the whole validation only through ReuseVerifiedInput.
func (r *StageReconciler) readStageOutcomeDispatchInput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) (*stageOutcomeDispatchRead, error) {
	return stageadmission.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (*stageOutcomeDispatchRead, error) {
		stored, err := stageadmission.MeasureAdmission(ctx, "input-read", func() (*stageadmission.OutcomeCheckInput, error) {
			return stageadmission.ReadOutcomeExecutionInput(ctx, observed, scope)
		})
		if err != nil {
			return nil, err
		}
		fresh, owner, err := r.stageOutcomePreparationInput(ctx, observed, scope, lease)
		if err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(stored, fresh) || owner.UID != project.UID || owner.ResourceVersion != project.ResourceVersion {
			return nil, fmt.Errorf("stage outcome current input or Project differs from retained admission")
		}
		loop, err := stageadmission.ReadOutcomeLoop(ctx, observed, scope, stored)
		if err != nil {
			return nil, err
		}
		return &stageOutcomeDispatchRead{input: stored, loop: loop}, nil
	})
}
