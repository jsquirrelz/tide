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
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Cull withdraws dispatch authority immediately. Only active Jobs are stopped.
// Normal completion retains terminal outputs, settles missing work and owns
// the crossing from a reservation to a charge. Never delete a Stage or Task.
func (r *StageReconciler) reconcileStageCull(ctx context.Context, scope *tidev1.Stage) (ctrl.Result, error) {
	if r.Deps.Reservations == nil {
		return ctrl.Result{}, fmt.Errorf("stage cull requires reservation accounting")
	}
	wait := ctrl.Result{RequeueAfter: time.Second}
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err != nil {
		return ctrl.Result{}, err
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client, Site: "stage-cull"}).AcquireForCleanup(ctx, ancestry.Project, string(uuid.NewUUID()))
	if stageadmission.AdmissionContended(ancestry.Project, err) {
		return wait, nil
	}
	if err != nil {
		return ctrl.Result{}, err
	}

	var pending bool
	err = lease.Run(ctx, func(work context.Context) error {
		req := scope.Spec.Rescope
		replacing := rescopePending(scope)
		target := scope.Spec.Cull
		if replacing {
			if err := lease.CheckProject(work, ancestry.Project); err != nil {
				return err
			}
			if !stageadmission.RescopeMatches(scope.Status.Rescope, req) {
				return r.recordRescope(work, scope, "Holding")
			}
			switch scope.Status.Rescope.State {
			case "Superseding", rescopePlanning:
				return r.advanceRescope(work, lease, ancestry, scope)
			case "Holding", "Draining":
			default:
				return fmt.Errorf("unknown Stage rescope state")
			}
			target = stageadmission.RescopeTermination(req)
		}
		targets, err := stageadmission.CullTargets(work, r.APIReader, scope, target)
		if err != nil {
			return err
		}
		repo, err := r.stageRepository(scope)
		if err != nil {
			return err
		}
		if err := stageadmission.VerifyContainingAdmission(work, r.APIReader, repo, scope); err != nil {
			return err
		}
		batch := stageCullBatch{scope: scope, project: targets.Project, lease: lease, repo: repo, drain: replacing && req.Mode == "drain"}
		for i := range targets.Stages {
			changed, err := r.cullStageAttempts(work, &batch, &targets.Stages[i])
			if changed || err != nil {
				// A status write changes the observed version. Start a fresh
				// selection before publishing conditions or settling another Stage.
				pending = true
				return err
			}
		}
		for i := range targets.Tasks {
			if err := r.cullTaskAttempts(work, &batch, &targets.Tasks[i]); err != nil {
				return err
			}
		}
		pending = batch.pending || targets.Project.Status.Budget.PendingUsage != nil
		if err := lease.CheckProject(work, targets.Project); err != nil {
			return err
		}
		if replacing {
			if pending {
				return r.recordRescope(work, scope, "Draining")
			}
			return r.recordRescope(work, scope, "Superseding")
		}
		return r.publishCullCondition(work, scope, pending)
	})
	if err != nil || !pending {
		return ctrl.Result{}, err
	}
	return r.recoverWithdrawingStage(ctx, scope, wait)
}

func (r *StageReconciler) recoverWithdrawingStage(ctx context.Context, scope *tidev1.Stage, wait ctrl.Result) (ctrl.Result, error) {
	// A verifier or planner of the selected Stage itself must also be
	// allowed to settle. Descendant controllers continue independently.
	if e := scope.Status.VerificationExecution; e != nil && e.DispatchStartedAt != nil && !e.Settled {
		if handled, result, err := r.reconcileStageOutcomeCompletion(ctx, scope); handled || err != nil {
			if result.RequeueAfter == 0 {
				result = wait
			}
			return result, err
		}
	}
	if e := scope.Status.PlannerExecution; e != nil && e.DispatchStartedAt != nil && !e.Settled {
		// A finished repair planner keeps its Job. Charge its own receipt,
		// since missing Job recovery would wait for that Job to disappear.
		var job batchv1.Job
		err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job)
		if client.IgnoreNotFound(err) != nil {
			return wait, err
		}
		if err == nil && (isJobSucceeded(&job) || isJobFailed(&job)) {
			if handled, err := r.recoverStagePlannerOutput(ctx, scope); handled || err != nil {
				if err == stageadmission.ErrAdmissionLeaseBusy { //nolint:errorlint // joined cleanup failures must remain errors
					err = nil
				}
				return wait, err
			}
		}
	}
	_, err := r.recoverMissingStageJob(ctx, scope)
	return wait, err
}

type stageCullBatch struct {
	scope   *tidev1.Stage
	project *tidev1.Project
	lease   *stageadmission.AdmissionLease
	repo    *gogit.Repository
	pending bool
	drain   bool
	stopped int
}

func (r *StageReconciler) cullStageJob(ctx context.Context, b *stageCullBatch, owner client.Object, id, name, uid string) error {
	b.pending = true
	if b.drain || b.stopped >= 16 {
		return nil
	}
	var job batchv1.Job
	err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: owner.GetNamespace(), Name: name}, &job)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if name == "" || id != name || job.UID == "" || job.ResourceVersion == "" || uid != "" && string(job.UID) != uid || !metav1.IsControlledBy(&job, owner) {
		return fmt.Errorf("stage cull Job identity changed")
	}
	if !job.DeletionTimestamp.IsZero() || isJobSucceeded(&job) || isJobFailed(&job) {
		return nil
	}
	switch o := owner.(type) {
	case *tidev1.Stage:
		err = stageadmission.VerifyContainingAdmission(ctx, r.APIReader, b.repo, o)
	case *tidev1.Task:
		err = stageadmission.VerifyTaskContainingAdmission(ctx, r.APIReader, b.repo, o)
	default:
		return fmt.Errorf("invalid Stage cull owner")
	}
	if err != nil {
		return err
	}
	charges, err := budget.OutstandingObligations(ctx, r.APIReader, []batchv1.Job{job})
	if err != nil {
		return err
	}
	if len(charges) != 1 || charges[0].SourceUID != string(owner.GetUID()) || charges[0].DispatchID != id || charges[0].ProjectUID != string(b.project.UID) {
		return fmt.Errorf("stage cull Job lacks matching accounting provenance")
	}
	if err := r.checkCullRequest(ctx, b); err != nil {
		return err
	}
	b.stopped++
	return client.IgnoreNotFound(r.Delete(ctx, &job, client.Preconditions{UID: &job.UID, ResourceVersion: &job.ResourceVersion}, client.PropagationPolicy(metav1.DeletePropagationBackground)))
}

func (r *StageReconciler) checkCullRequest(ctx context.Context, b *stageCullBatch) error {
	var current tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(b.scope), &current); err != nil {
		return err
	}
	if current.UID != b.scope.UID || current.ResourceVersion != b.scope.ResourceVersion || !current.DeletionTimestamp.IsZero() {
		return fmt.Errorf("stage cull request changed")
	}
	return b.lease.CheckProject(ctx, b.project)
}

func (r *StageReconciler) publishCullCondition(ctx context.Context, scope *tidev1.Stage, pending bool) error {
	before := scope.DeepCopy()
	state, reason, message := metav1.ConditionTrue, "Culled", "Stage revision ended. Independent acceptance remains required."
	if pending {
		state, reason, message = metav1.ConditionFalse, "Culling", "Stopping this revision and waiting for settlement."
	}
	changed := meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: tidev1.ConditionCulled, Status: state, Reason: reason, Message: message, ObservedGeneration: scope.Generation})
	ready := meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: reason, Message: message, ObservedGeneration: scope.Generation})
	if !changed && !ready {
		return nil
	}
	return r.Status().Patch(ctx, scope, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}

func (r *StageReconciler) cullTaskAttempts(ctx context.Context, batch *stageCullBatch, t *tidev1.Task) error {
	if e := t.Status.StageExecution; e != nil && e.DispatchStartedAt == nil {
		if err := r.cullUnstartedTask(ctx, batch, t); err != nil {
			return err
		}
	} else if e != nil && e.Reservation != nil && !e.Settled {
		if err := r.cullStageJob(ctx, batch, t, e.ID, e.JobName, e.JobUID); err != nil {
			return err
		}
	}
	if e := t.Status.StageCheckExecution; e != nil && e.DispatchStartedAt == nil {
		if err := r.cullUnstartedCheck(ctx, batch, t); err != nil {
			return err
		}
	} else if e != nil && e.Reservation != nil && !e.Settled {
		if err := r.cullStageJob(ctx, batch, t, e.ID, e.JobName, e.JobUID); err != nil {
			return err
		}
	}

	return nil
}
