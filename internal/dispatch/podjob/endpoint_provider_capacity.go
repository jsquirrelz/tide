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
//
// A second inventory fences the first. Status churn and deleted stopped work
// cannot add occupancy, so only a new or replaced occupied slot invalidates it.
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
	defer a.lockUnlessHeld(ctx)()
	if err := a.checkProfile(*endpoint); err != nil {
		return err
	}
	if existing != nil {
		if existing.UID == "" || existing.ResourceVersion == "" || existing.Namespace != namespace || existing.Labels[EndpointLabel] != endpoint.Name {
			return errors.New("endpoint preflight requires the exact retained Job")
		}
		if err := a.fenceEndpointJob(ctx, existing); err != nil {
			return err
		}
		if endpoint.CapacityGroup != "" {
			if stamp, err := a.jobProfile(existing); err != nil || stamp.Digest != endpoint.Digest {
				return errors.New("endpoint preflight retained profile mismatch")
			}
		}
	}
	slots, err := a.providerOccupiedSlots(ctx, *endpoint, existing)
	if err != nil {
		return err
	}
	fence, err := a.providerOccupiedSlots(ctx, *endpoint, existing)
	if err != nil {
		return err
	}
	for slot := range fence {
		if !slots[slot] {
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

func (a *EndpointAdmission) matchesAlias(alias string, target dispatch.InferenceEndpoint) bool {
	return alias == target.Name || target.CapacityGroup != "" && a.Profiles[alias].CapacityGroup == target.CapacityGroup
}

// Count the alias under both its original and its current group during a
// registry change. This also covers Jobs created before grouping was enabled.
func (a *EndpointAdmission) providerInventoryMatches(object client.Object, target dispatch.InferenceEndpoint) (bool, error) {
	if a.matchesAlias(object.GetLabels()[EndpointLabel], target) {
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
	originalGroup := target.CapacityGroup != "" && endpoint.CapacityGroup == target.CapacityGroup
	if !originalGroup && !a.matchesAlias(endpoint.Name, target) {
		return false, nil
	}
	if err := endpoint.ValidateResolved(object.GetNamespace()); err != nil {
		return false, err
	}
	return true, nil
}

func (a *EndpointAdmission) providerOccupiedSlots(ctx context.Context, target dispatch.InferenceEndpoint, existing *batchv1.Job) (map[executorSlot]bool, error) {
	var jobs batchv1.JobList
	if err := a.Reader.List(ctx, &jobs, a.providerInventoryOptions()...); err != nil {
		return nil, err
	}
	return a.checkProviderSlots(ctx, target, &jobs, existing)
}

// Reuse the authoritative Job inventory from admission, under the same lock
// as creation. A group has a single slot, stricter than any valid alias cap.
func (a *EndpointAdmission) checkProviderSlots(ctx context.Context, target dispatch.InferenceEndpoint, jobs *batchv1.JobList, existing *batchv1.Job) (map[executorSlot]bool, error) {
	if jobs.ResourceVersion == "" || jobs.Continue != "" || len(jobs.Items) > 4096 {
		return nil, errors.New("endpoint preflight Job inventory is incomplete or exceeds bound")
	}
	slots := make(map[executorSlot]bool, len(jobs.Items))
	var selected []batchv1.Job
	for i := range jobs.Items {
		j := &jobs.Items[i]
		matches, err := a.providerInventoryMatches(j, target)
		if err != nil {
			return nil, err
		}
		if !matches {
			continue
		}
		if j.UID == "" || j.ResourceVersion == "" {
			return nil, errors.New("endpoint preflight Job lacks observed identity")
		}
		selected = append(selected, *j)
		if !isJobTerminal(j) || j.Status.Active > 0 || j.Status.Terminating != nil && *j.Status.Terminating > 0 {
			slots[executorSlot{j.Namespace, j.Name, j.UID}] = true
		}
	}
	if err := a.providerOccupiedPodSlots(ctx, target, selected, slots); err != nil {
		return nil, err
	}
	limit := target.MaxConcurrent
	if target.CapacityGroup != "" {
		limit = 1
	}
	if existing != nil && !slots[executorSlot{existing.Namespace, existing.Name, existing.UID}] {
		return nil, errors.New("endpoint capacity lost retained Job")
	}
	if len(slots) > limit || len(slots) == limit && existing == nil {
		return nil, ErrEndpointCapacityExhausted
	}
	return slots, nil
}

func (a *EndpointAdmission) providerOccupiedPodSlots(ctx context.Context, target dispatch.InferenceEndpoint, jobs []batchv1.Job, slots map[executorSlot]bool) error {
	var pods corev1.PodList
	if err := a.Reader.List(ctx, &pods, a.providerInventoryOptions()...); err != nil {
		return err
	}
	if pods.ResourceVersion == "" || pods.Continue != "" || len(pods.Items) > 4096 {
		return errors.New("endpoint preflight Pod inventory is incomplete or exceeds bound")
	}
	byUID := make(map[types.UID]bool, len(jobs))
	for i := range jobs {
		byUID[jobs[i].UID] = true
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		matches, err := a.providerInventoryMatches(pod, target)
		if err != nil {
			return err
		}
		owner := metav1.GetControllerOf(pod)
		if !matches && (owner == nil || !byUID[owner.UID]) {
			continue
		}
		if pod.UID == "" || pod.ResourceVersion == "" {
			return errors.New("endpoint preflight Pod lacks observed identity")
		}
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		if owner == nil || owner.APIVersion != batchv1.SchemeGroupVersion.String() || owner.Kind != executorSlotOwnerKind || owner.Name == "" || owner.UID == "" {
			return errors.New("endpoint preflight Pod lacks original Job identity")
		}
		if err := checkExecutorPodSlot(pod, owner, jobs); err != nil {
			return err
		}
		slots[executorSlot{pod.Namespace, owner.Name, owner.UID}] = true
	}
	return nil
}
