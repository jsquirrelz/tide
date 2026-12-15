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

package podjob

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// CheckProviderCapacity is a read-only preflight before native intent/reservation.
// Existing must be the observed incarnation of this same attempt. It grants no
// Job, financial, credential, Lease or admission authority; Create/CheckExisting
// still repeat their own checks. Live orphan Pods retain an endpoint slot.
func (a *EndpointAdmission) CheckProviderCapacity(ctx context.Context, namespace string, provider dispatch.ProviderSpec, existing *batchv1.Job) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := provider.ValidateEndpoint(namespace); err != nil {
		return err
	}
	endpoint := provider.Endpoint
	if endpoint == nil {
		return nil
	}
	if a == nil || a.Reader == nil || a.ReadyForDispatch == nil || !a.ReadyForDispatch() {
		return errors.New("endpoint preflight requires recovered authoritative admission")
	}
	if a.WatchNamespace != "" && namespace != a.WatchNamespace {
		return errors.New("endpoint request is outside the installation namespace")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if existing != nil {
		if existing.UID == "" || existing.ResourceVersion == "" || existing.Namespace != namespace || existing.Labels[EndpointLabel] != endpoint.Name {
			return errors.New("endpoint preflight requires the exact retained Job")
		}
		if err := a.fenceEndpointJob(ctx, existing); err != nil {
			return err
		}
	}
	slots, observed, err := a.providerOccupiedSlots(ctx, endpoint.Name)
	if err != nil {
		return err
	}
	included := existing != nil && slots[executorSlot{existing.Namespace, existing.Name, existing.UID}]
	if len(slots) > endpoint.MaxConcurrent || len(slots) == endpoint.MaxConcurrent && !included {
		return errors.New("inference endpoint capacity exhausted; dispatch held")
	}
	if existing != nil {
		observed = append(observed, existing)
	}
	for _, object := range observed {
		fresh := object.DeepCopyObject().(client.Object)
		if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(object), fresh); err != nil {
			return err
		}
		if fresh.GetUID() != object.GetUID() || fresh.GetResourceVersion() != object.GetResourceVersion() {
			return errors.New("endpoint preflight inventory changed during observation")
		}
	}
	return ctx.Err()
}
func (a *EndpointAdmission) providerInventoryOptions() []client.ListOption {
	options := []client.ListOption{client.Limit(4097)}
	if a.WatchNamespace != "" {
		options = append(options, client.InNamespace(a.WatchNamespace))
	}
	return options
}
func providerInventoryMatches(object client.Object, name string) (bool, error) {
	if object.GetLabels()[EndpointLabel] == name {
		return true, nil
	}
	raw := object.GetAnnotations()[EndpointAnnotation]
	if raw == "" {
		return false, nil
	}
	if len(raw) > 16384 {
		return false, errors.New("endpoint preflight profile exceeds bound")
	}
	var endpoint dispatch.InferenceEndpoint
	if err := json.Unmarshal([]byte(raw), &endpoint); err != nil {
		return false, errors.New("endpoint preflight profile is unreadable")
	}
	if endpoint.Name != name {
		return false, nil
	}
	if err := endpoint.ValidateResolved(object.GetNamespace()); err != nil {
		return false, err
	}
	return true, nil
}
func (a *EndpointAdmission) providerOccupiedSlots(ctx context.Context, name string) (map[executorSlot]bool, []client.Object, error) {
	var jobs batchv1.JobList
	if err := a.Reader.List(ctx, &jobs, a.providerInventoryOptions()...); err != nil {
		return nil, nil, err
	}
	if jobs.ResourceVersion == "" || jobs.Continue != "" || len(jobs.Items) > 4096 {
		return nil, nil, errors.New("endpoint preflight Job inventory is incomplete or exceeds bound")
	}
	slots := make(map[executorSlot]bool, len(jobs.Items))
	observed := make([]client.Object, 0, len(jobs.Items))
	var selected []batchv1.Job
	for i := range jobs.Items {
		j := &jobs.Items[i]
		matches, err := providerInventoryMatches(j, name)
		if err != nil {
			return nil, nil, err
		}
		if !matches {
			continue
		}
		if j.UID == "" || j.ResourceVersion == "" {
			return nil, nil, errors.New("endpoint preflight Job lacks observed identity")
		}
		selected = append(selected, *j)
		observed = append(observed, j)
		if !isJobTerminal(j) || j.Status.Active > 0 {
			slots[executorSlot{j.Namespace, j.Name, j.UID}] = true
		}
	}
	pods, err := a.providerOccupiedPodSlots(ctx, name, selected, slots)
	if err != nil {
		return nil, nil, err
	}
	return slots, append(observed, pods...), nil
}
func (a *EndpointAdmission) providerOccupiedPodSlots(ctx context.Context, name string, jobs []batchv1.Job, slots map[executorSlot]bool) ([]client.Object, error) {
	var pods corev1.PodList
	if err := a.Reader.List(ctx, &pods, a.providerInventoryOptions()...); err != nil {
		return nil, err
	}
	if pods.ResourceVersion == "" || pods.Continue != "" || len(pods.Items) > 4096 {
		return nil, errors.New("endpoint preflight Pod inventory is incomplete or exceeds bound")
	}
	byUID := make(map[types.UID]bool, len(jobs))
	for i := range jobs {
		byUID[jobs[i].UID] = true
	}
	var observed []client.Object
	for i := range pods.Items {
		pod := &pods.Items[i]
		matches, err := providerInventoryMatches(pod, name)
		if err != nil {
			return nil, err
		}
		owner := metav1.GetControllerOf(pod)
		if !matches && (owner == nil || !byUID[owner.UID]) {
			continue
		}
		if pod.UID == "" || pod.ResourceVersion == "" {
			return nil, errors.New("endpoint preflight Pod lacks observed identity")
		}
		observed = append(observed, pod)
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		if owner == nil || owner.APIVersion != batchv1.SchemeGroupVersion.String() || owner.Kind != executorSlotOwnerKind || owner.Name == "" || owner.UID == "" {
			return nil, errors.New("endpoint preflight Pod lacks original Job identity")
		}
		if err := checkExecutorPodSlot(pod, owner, jobs); err != nil {
			return nil, err
		}
		slots[executorSlot{pod.Namespace, owner.Name, owner.UID}] = true
	}
	return observed, nil
}
