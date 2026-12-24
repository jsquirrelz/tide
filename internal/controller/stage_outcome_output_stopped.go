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
	"reflect"
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var errStageOutcomeExecutionActive = stageadmission.Wait("ExecutionActive", stageBoundJobBackstop, errors.New("stage outcome execution remains active"))

// Cleanup authenticates the original receipt, including a deleting owner.
// Current admission, credentials and endpoint availability confer no authority.
func (r *StageReconciler) stageOutcomeAccountingIdentity(ctx context.Context, expected *tidev1.Stage) (*tidev1.Stage, error) {
	current, err := r.stageOutcomeObservedIdentity(ctx, expected)
	if err != nil {
		return nil, err
	}
	e := current.Status.VerificationExecution
	if e.DispatchStartedAt == nil || e.Reservation == nil || e.Reservation.Cents < 1 {
		return nil, fmt.Errorf("outcome accounting requires protected dispatch")
	}
	return current, nil
}

func (r *StageReconciler) stageOutcomeObservedIdentity(ctx context.Context, expected *tidev1.Stage) (*tidev1.Stage, error) {
	if r.APIReader == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("outcome accounting requires observed original identity")
	}
	var current tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, err
	}
	if current.UID != expected.UID || current.ResourceVersion != expected.ResourceVersion || current.Spec.ProjectRef != expected.Spec.ProjectRef || current.Spec.ParentRef != expected.Spec.ParentRef || current.Spec.ParentAdmission != expected.Spec.ParentAdmission || !reflect.DeepEqual(current.Status.VerificationExecution, expected.Status.VerificationExecution) || !slices.Contains(current.Finalizers, budget.StageAccountingFinalizer) {
		return nil, fmt.Errorf("stage changed before outcome accounting observation")
	}
	e := current.Status.VerificationExecution
	if err := stageadmission.ValidateOutcomeExecutionReceipt(&current, e); err != nil {
		return nil, err
	}
	return &current, ctx.Err()
}

func (r *StageReconciler) fenceStageOutcomeObject(ctx context.Context, expected client.Object) error {
	fresh := expected.DeepCopyObject().(client.Object)
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(expected), fresh); err != nil {
		return err
	}
	if expected.GetUID() == "" || expected.GetResourceVersion() == "" {
		return fmt.Errorf("outcome accounting object changed during observation")
	}
	if err := stageadmission.FenceVersion("outcome accounting object changed during observation", expected, fresh, true); err != nil {
		return err
	}
	return ctx.Err()
}

func (r *StageReconciler) checkStageOutcomeJobIdentity(ctx context.Context, scope *tidev1.Stage, job *batchv1.Job) error {
	e := scope.Status.VerificationExecution
	if err := checkStageOutcomeAccountingJob(scope, job); err != nil {
		return err
	}
	obligations, err := budget.OutstandingObligations(ctx, r.APIReader, []batchv1.Job{*job})
	if err != nil {
		return err
	}
	if !e.Settled && (len(obligations) != 1 || obligations[0].DispatchID != e.ID || obligations[0].ProjectUID != scope.Spec.ProjectRef.UID) {
		return fmt.Errorf("outcome Job lacks original financial provenance")
	}
	return nil
}

type stageStoppedProofsKey struct{}

// A settled attempt's stopped proof is monotonic: its terminal Job never runs
// again and gains no Pods. Completion proves it before acceptance revalidation
// reads it in the same reconcile; withStageStoppedProofs records each success
// by the exact Stage version, attempt and Job it covered.
func withStageStoppedProofs(ctx context.Context) context.Context {
	return context.WithValue(ctx, stageStoppedProofsKey{}, map[string]bool{})
}

func stageStoppedProofKey(scope *tidev1.Stage) (string, bool) {
	e := scope.Status.VerificationExecution
	if e == nil || !e.Settled || e.JobUID == "" || scope.UID == "" || scope.ResourceVersion == "" {
		return "", false
	}
	return string(scope.UID) + "/" + scope.ResourceVersion + "/" + e.ID + "/" + e.JobUID, true
}

// stageStoppedProven reports a stopped proof this reconcile completed for the
// exact observed version. Only a read-only observation may rely on it; work
// under the Project Lease proves it afresh.
func stageStoppedProven(ctx context.Context, scope *tidev1.Stage) bool {
	proofs, _ := ctx.Value(stageStoppedProofsKey{}).(map[string]bool)
	key, ok := stageStoppedProofKey(scope)
	return ok && proofs[key]
}

// A terminal condition alone cannot release money while active Pods remain.
// Missing Job storage still requires a bounded, fenced original Pod inventory.
func (r *StageReconciler) checkStageOutcomeOutputStopped(ctx context.Context, expected *tidev1.Stage) error {
	current, err := r.stageOutcomeAccountingIdentity(ctx, expected)
	if err != nil {
		return err
	}
	if err := r.proveStageOutcomeOutputStopped(ctx, current); err != nil {
		return err
	}
	if proofs, _ := ctx.Value(stageStoppedProofsKey{}).(map[string]bool); proofs != nil {
		if key, ok := stageStoppedProofKey(current); ok {
			proofs[key] = true
		}
	}
	return nil
}

func (r *StageReconciler) proveStageOutcomeOutputStopped(ctx context.Context, current *tidev1.Stage) error {
	e := current.Status.VerificationExecution
	if e.JobUID == "" || e.State == stageExecutionRequested {
		return fmt.Errorf("outcome stopped proof requires bound original Job")
	}
	var job batchv1.Job
	key := client.ObjectKey{Namespace: current.Namespace, Name: e.JobName}
	err := r.APIReader.Get(ctx, key, &job)
	missing := apierrors.IsNotFound(err)
	if err != nil && !missing {
		return err
	}
	if !missing {
		if err := r.checkStageOutcomeJobIdentity(ctx, current, &job); err != nil {
			return err
		}
		if !isJobTerminal(&job) || job.Status.Active != 0 {
			return errStageOutcomeExecutionActive
		}
	}
	if err := r.checkStageOutcomePodsStopped(ctx, current); err != nil {
		return err
	}
	if err := r.fenceStageOutcomeObject(ctx, current); err != nil {
		return err
	}
	if !missing {
		return r.fenceStageOutcomeObject(ctx, &job)
	}
	if err := r.APIReader.Get(ctx, key, &job); !apierrors.IsNotFound(err) {
		if err != nil {
			return err
		}
		return fmt.Errorf("outcome Job appeared during stopped proof")
	}
	return ctx.Err()
}

func (r *StageReconciler) checkStageOutcomePodsStopped(ctx context.Context, scope *tidev1.Stage) error {
	e := scope.Status.VerificationExecution
	var pods corev1.PodList
	if err := r.APIReader.List(ctx, &pods, client.InNamespace(scope.Namespace), client.Limit(4097)); err != nil {
		return err
	}
	if pods.ResourceVersion == "" || pods.Continue != "" || len(pods.Items) > 4096 {
		return fmt.Errorf("outcome Pod inventory is incomplete or exceeds bound")
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		_, matches, err := stageOutcomeAccountingPod(scope, pod, e.JobUID)
		if err != nil {
			return err
		}
		if !matches {
			continue
		}
		if pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed {
			return errStageOutcomeExecutionActive
		}
		if err := r.fenceStageOutcomeObject(ctx, pod); err != nil {
			return err
		}
	}
	return r.fenceStageOutcomePodInventory(ctx, scope, &pods, e.JobUID)
}
