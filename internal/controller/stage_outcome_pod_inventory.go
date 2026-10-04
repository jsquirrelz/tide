package controller

import (
	"context"
	"fmt"
	"reflect"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Re-list membership as well as fencing observed Pods: a Pod appearing after
// the first list must invalidate stopped-work and absence authority. Unrelated
// global resource-version advancement alone does not invalidate the inventory.
func (r *StageReconciler) fenceStageOutcomePodInventory(ctx context.Context, namespace string, observed *corev1.PodList) error {
	var current corev1.PodList
	if err := r.APIReader.List(ctx, &current, client.InNamespace(namespace), client.Limit(4097)); err != nil {
		return err
	}
	if current.ResourceVersion == "" || current.Continue != "" || len(current.Items) > 4096 {
		return fmt.Errorf("outcome Pod inventory readback is incomplete or exceeds bound")
	}
	identities := func(list *corev1.PodList) (map[client.ObjectKey]string, error) {
		out := make(map[client.ObjectKey]string, len(list.Items))
		for i := range list.Items {
			pod := &list.Items[i]
			key := client.ObjectKeyFromObject(pod)
			if pod.Namespace != namespace || pod.UID == "" || pod.ResourceVersion == "" || out[key] != "" {
				return nil, fmt.Errorf("outcome Pod inventory has ambiguous identity")
			}
			out[key] = string(pod.UID) + "/" + pod.ResourceVersion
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
