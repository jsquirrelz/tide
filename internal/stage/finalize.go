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

package stage

import (
	"context"
	"fmt"
	"reflect"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// FinalizeDependencies completes one pending child's resolved references. The
// caller first resolves/validates the entire batch and both full Project graphs.
// expected is the original pending object (without dependency fields); observedUID
// is the incarnation read during batch resolution. Replacement or content drift
// fails rather than adopting another incarnation. Updates use resourceVersion
// preconditions (including the observed UID in the update body) and return conflicts without automatically retrying stale intent.
// This method does not publish an admission seal or authorize dispatch.
func (s PendingChildStore) FinalizeDependencies(ctx context.Context, expected client.Object, observedUID types.UID, planning, execution []tidev1alpha3.StagePrerequisite) (client.Object, error) {
	if s.Writer == nil || s.Reader == nil || s.CheckPending == nil {
		return nil, fmt.Errorf("pending child writer, authoritative reader and admission guard are required")
	}
	if err := validatePendingChild(expected); err != nil {
		return nil, err
	}
	if !boundedText(string(observedUID), 128) {
		return nil, fmt.Errorf("observed child UID is required")
	}
	kind := kindStage
	if _, ok := expected.(*tidev1alpha3.Task); ok {
		kind = kindTask
		if len(planning) != 0 {
			return nil, fmt.Errorf("task cannot declare Stage planning prerequisites")
		}
	}
	owner := tidev1alpha3.ScopeRef{Kind: kind, Name: expected.GetName(), UID: string(observedUID)}
	planned, err := normalizeFinalReferences(owner, planning, false)
	if err != nil {
		return nil, err
	}
	executed, err := normalizeFinalReferences(owner, execution, true)
	if err != nil {
		return nil, err
	}
	if err = s.CheckPending(ctx, expected); err != nil {
		return nil, fmt.Errorf("check pending admission before dependency read: %w", err)
	}
	current, err := s.readPendingIncarnation(ctx, expected, observedUID)
	if err != nil {
		return nil, err
	}
	if pendingDependenciesEqual(current, planned, executed) {
		return current, nil
	}
	switch scope := current.(type) {
	case *tidev1alpha3.Stage:
		scope.Spec.PlanningPrerequisites = planned
		scope.Spec.ExecutionDependencies = executed
	case *tidev1alpha3.Task:
		scope.Spec.ExecutionDependencies = executed
	}
	if err = s.CheckPending(ctx, expected); err != nil {
		return nil, fmt.Errorf("check pending admission before dependency update: %w", err)
	}
	if err = s.Writer.Update(ctx, current); err != nil {
		return nil, fmt.Errorf("update pending dependencies: %w", err)
	}
	observed, err := s.readPendingIncarnation(ctx, expected, observedUID)
	if err != nil {
		return nil, err
	}
	if !pendingDependenciesEqual(observed, planned, executed) {
		return nil, fmt.Errorf("pending dependencies changed after update")
	}
	return observed, nil
}

func normalizeFinalReferences(owner tidev1alpha3.ScopeRef, refs []tidev1alpha3.StagePrerequisite, execution bool) ([]tidev1alpha3.StagePrerequisite, error) {
	if len(refs) > 32 {
		return nil, fmt.Errorf("child dependency limit exceeded")
	}
	proposals := make([]ProposalPrerequisite, 0, len(refs))
	for _, ref := range refs {
		target := ref.Target
		proposals = append(proposals, ProposalPrerequisite{Target: &target, Revision: ref.Revision, Evidence: ref.Evidence})
	}
	return ResolvePrerequisites(owner, proposals, nil, execution)
}

func (s PendingChildStore) readPendingIncarnation(ctx context.Context, expected client.Object, uid types.UID) (client.Object, error) {
	current := expected.DeepCopyObject().(client.Object)
	if err := s.Reader.Get(ctx, client.ObjectKeyFromObject(expected), current); err != nil {
		return nil, fmt.Errorf("read child for dependency finalization: %w", err)
	}
	if current.GetUID() != uid {
		return nil, fmt.Errorf("child incarnation changed during dependency finalization")
	}
	if err := matchPendingChild(expected, current); err != nil {
		return nil, err
	}
	return current, nil
}

func pendingDependenciesEqual(obj client.Object, planning, execution []tidev1alpha3.StagePrerequisite) bool {
	var currentPlanning, currentExecution []tidev1alpha3.StagePrerequisite
	switch scope := obj.(type) {
	case *tidev1alpha3.Stage:
		currentPlanning = scope.Spec.PlanningPrerequisites
		currentExecution = scope.Spec.ExecutionDependencies
	case *tidev1alpha3.Task:
		currentExecution = scope.Spec.ExecutionDependencies
	}
	a, errA := sortedPrerequisites(currentPlanning)
	b, errB := sortedPrerequisites(currentExecution)
	return errA == nil && errB == nil && reflect.DeepEqual(a, planning) && reflect.DeepEqual(b, execution)
}
