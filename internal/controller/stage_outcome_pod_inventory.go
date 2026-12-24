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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Re-list the full bounded namespace so appearing or reclassified original
// outcome candidates invalidate authority. Unrelated Pod status changes do not
// invalidate stopped-work or absence, but ambiguous identities still do.
func (r *StageReconciler) fenceStageOutcomePodInventory(ctx context.Context, scope *tidev1.Stage, observed *corev1.PodList, jobUID string) error {
	return r.fenceStageAccountingPodInventory(ctx, scope, &scope.Status.VerificationExecution.StagePlannerExecution, observed, jobUID, "planner")
}

func (r *StageReconciler) fenceStageAccountingPodInventory(ctx context.Context, scope *tidev1.Stage, execution *tidev1.StagePlannerExecution, observed *corev1.PodList, jobUID, excludedRole string) error {
	var current corev1.PodList
	if err := r.APIReader.List(ctx, &current, client.InNamespace(scope.Namespace), client.Limit(4097)); err != nil {
		return err
	}
	identities := func(list *corev1.PodList) (map[client.ObjectKey]string, error) {
		if list.ResourceVersion == "" || list.Continue != "" || len(list.Items) > 4096 {
			return nil, fmt.Errorf("outcome Pod inventory readback is incomplete or exceeds bound")
		}
		out := make(map[client.ObjectKey]string, len(list.Items))
		seen := make(map[client.ObjectKey]bool, len(list.Items))
		for i := range list.Items {
			pod := &list.Items[i]
			key := client.ObjectKeyFromObject(pod)
			if pod.Namespace != scope.Namespace || pod.UID == "" || pod.ResourceVersion == "" || seen[key] {
				return nil, fmt.Errorf("outcome Pod inventory has ambiguous identity")
			}
			seen[key] = true
			nextUID, candidate, err := stageAccountingPod(scope, execution, pod, jobUID, excludedRole)
			if err != nil {
				return nil, err
			}
			if candidate {
				jobUID = nextUID
				out[key] = string(pod.UID) + "/" + pod.ResourceVersion
			}
		}
		return out, nil
	}
	before, err := identities(observed)
	if err != nil {
		return err
	}
	after, err := identities(&current)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before, after) {
		return fmt.Errorf("outcome Pod inventory changed during observation")
	}
	return ctx.Err()
}
