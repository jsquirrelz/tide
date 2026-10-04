package controller

import (
	"context"
	"fmt"
	"reflect"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *TaskReconciler) recordStageTaskAcceptance(ctx context.Context, expected *tidev1.Task, lease *stageadmission.AdmissionLease) error {
	var current tidev1.Task
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.UID != expected.UID || current.ResourceVersion != expected.ResourceVersion || !current.DeletionTimestamp.IsZero() {
		return fmt.Errorf("task changed before accepted condition publication")
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, current.Spec.ProjectRef.UID)
	if err != nil {
		return err
	}
	if _, _, err := stageadmission.VerifyAcceptedTask(ctx, r.Deps.CompletionReader, repo, &current); err != nil {
		return err
	}
	if err := lease.Check(ctx); err != nil {
		return err
	}
	before := current.DeepCopy()
	meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: "TaskAccepted", Message: "Current Task integration, complete independent checks, artifacts and exact settlement are accepted", ObservedGeneration: current.Generation})
	if reflect.DeepEqual(before.Status, current.Status) {
		return nil
	}
	return r.Status().Patch(ctx, &current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}
