package controller

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *TaskReconciler) recordStageTaskCheckCondition(ctx context.Context, expected *tidev1.Task, workErr error) error {
	reader := r.Deps.CompletionReader
	if reader == nil {
		reader = r.Client
	}
	var current tidev1.Task
	if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.UID != expected.UID || current.Generation != expected.Generation || !current.DeletionTimestamp.IsZero() {
		return fmt.Errorf("task changed before independent check observation")
	}
	before := current.DeepCopy()
	condition := metav1.Condition{Type: "StageCheckReady", Status: metav1.ConditionFalse, Reason: "StageCheckHeld", ObservedGeneration: current.Generation}
	if workErr != nil {
		condition.Message = workErr.Error()
		if errors.Is(workErr, errStageTaskCheckWindowExhausted) {
			condition.Reason = "TaskIntegrationRecheckExhausted"
		}
	} else {
		condition.Status, condition.Reason = metav1.ConditionTrue, "StageCheckObserved"
		condition.Message = "Independent check dispatch or completion was observed; Task acceptance requires its own retained evidence"
	}
	condition, preserved := preserveHeldConditionOnContention(current.Status.Conditions, condition, "StageReady", "TaskAcceptancePending", workErr)
	meta.SetStatusCondition(&current.Status.Conditions, condition)
	ready := metav1.Condition{Type: "StageReady", Status: metav1.ConditionFalse, Reason: "TaskAcceptancePending", Message: "Independent check output and verdict do not establish accepted Task work", ObservedGeneration: current.Generation}
	if preserved {
		ready = *meta.FindStatusCondition(before.Status.Conditions, "StageReady")
	}
	meta.SetStatusCondition(&current.Status.Conditions, r.stageTaskReadyObservation(ctx, &current, ready))
	if reflect.DeepEqual(before.Status, current.Status) {
		return nil
	}
	return r.Status().Patch(ctx, &current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}
