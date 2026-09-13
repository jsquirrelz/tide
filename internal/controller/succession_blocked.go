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

// succession_blocked.go — operator-visible signal for a level whose children
// cannot satisfy the boundary.
//
// Child succession has no failure arm: every "children not yet satisfied"
// answer routes to the same unbounded 5s requeue, whether the shortfall is
// genuinely in flight or authoritatively permanent. A terminally Failed child
// therefore parks its parent forever. That is the intended shape — recovery is
// `tide resume --retry-failed`, which resets Failed levels at all four kinds,
// and auto-failing the parent would cascade a recoverable stall into a
// terminal one. What was missing is any way to SEE it: planner-level failures
// raise no FailureHalt (setFailureHaltIfNeeded is Task-scoped), so a stalled
// run looked identical to a running one apart from a V(1) log line.
//
// This file adds the signal without changing the dispatch semantics.
package controller

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// maxNamedFailedChildren bounds the condition message so a wide fan-out cannot
// push a Project status past etcd's per-object ceiling (the same truncation
// discipline the integration-incomplete message uses, D-12).
const maxNamedFailedChildren = 5

// failedChildNames returns the sorted names of parent's controller-owned
// children (in list) whose Status.Phase is the terminal Failed. Ordering is
// deterministic so the condition message does not churn between reconciles.
//
// Mirrors countChildren's Controller-true ownerRef predicate exactly; the
// per-kind type switch is only needed because Status.Phase is not reachable
// through metav1.Object.
func failedChildNames(ctx context.Context, c client.Client, namespace string, ownerUID types.UID, list client.ObjectList) []string {
	if err := c.List(ctx, list, client.InNamespace(namespace)); err != nil {
		return nil
	}
	items, err := meta.ExtractList(list)
	if err != nil {
		return nil
	}
	var failed []string
	for _, item := range items {
		obj, ok := item.(metav1.Object)
		if !ok {
			continue
		}
		owned := false
		for _, ref := range obj.GetOwnerReferences() {
			if ref.UID == ownerUID && ref.Controller != nil && *ref.Controller {
				owned = true
				break
			}
		}
		if !owned {
			continue
		}
		phase := ""
		switch child := item.(type) {
		case *tideprojectv1alpha3.Milestone:
			phase = child.Status.Phase
		case *tideprojectv1alpha3.Phase:
			phase = child.Status.Phase
		case *tideprojectv1alpha3.Plan:
			phase = child.Status.Phase
		case *tideprojectv1alpha3.Task:
			phase = child.Status.Phase
		}
		if phase == tideprojectv1alpha3.LevelPhaseFailed {
			failed = append(failed, obj.GetName())
		}
	}
	sort.Strings(failed)
	return failed
}

// successionBlockedCondition builds the diagnostic condition for failed, or
// its cleared counterpart when nothing is failed.
func successionBlockedCondition(childKind string, failed []string) metav1.Condition {
	if len(failed) == 0 {
		return metav1.Condition{
			Type:    tideprojectv1alpha3.ConditionSuccessionBlocked,
			Status:  metav1.ConditionFalse,
			Reason:  tideprojectv1alpha3.ReasonChildrenProgressing,
			Message: fmt.Sprintf("No failed %s children; succession is waiting on children still in flight", childKind),
		}
	}
	named := failed
	suffix := ""
	if len(named) > maxNamedFailedChildren {
		suffix = fmt.Sprintf(" (+%d more)", len(named)-maxNamedFailedChildren)
		named = named[:maxNamedFailedChildren]
	}
	return metav1.Condition{
		Type:   tideprojectv1alpha3.ConditionSuccessionBlocked,
		Status: metav1.ConditionTrue,
		Reason: tideprojectv1alpha3.ReasonChildFailed,
		Message: fmt.Sprintf("%d %s child(ren) reached Failed and block succession: %s%s; recover with `tide resume --retry-failed`",
			len(failed), childKind, strings.Join(named, ", "), suffix),
	}
}

// setSuccessionBlockedIfNeeded stamps or clears ConditionSuccessionBlocked on
// obj. It is called from the succession deferral arms, which requeue every 5
// seconds, so it writes ONLY when the condition's status, reason or message
// actually changes — the same no-churn discipline setBoundaryPushedCondition
// uses. A level that has never been blocked and still is not gets no write at
// all, so the quiet path stays free of status traffic.
func setSuccessionBlockedIfNeeded(
	ctx context.Context,
	c client.Client,
	obj client.Object,
	conditions *[]metav1.Condition,
	childKind string,
	list client.ObjectList,
) error {
	if obj == nil || conditions == nil {
		return nil
	}
	failed := failedChildNames(ctx, c, obj.GetNamespace(), obj.GetUID(), list)
	want := successionBlockedCondition(childKind, failed)

	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionSuccessionBlocked)
	if existing == nil && want.Status == metav1.ConditionFalse {
		// Never blocked, still not blocked — nothing to say.
		return nil
	}
	if existing != nil && existing.Status == want.Status &&
		existing.Reason == want.Reason && existing.Message == want.Message {
		return nil
	}

	base, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return nil
	}
	want.LastTransitionTime = metav1.Now()
	meta.SetStatusCondition(conditions, want)
	return c.Status().Patch(ctx, obj, client.MergeFrom(base))
}
