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
	"sort"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// PendingChildIntent is a validated manifest member plus its resolved targets.
// Pending is the original dependency-free object used by the create phase.
type PendingChildIntent struct {
	Pending   client.Object
	UID       types.UID
	Planning  []tidev1alpha3.StagePrerequisite
	Execution []tidev1alpha3.StagePrerequisite
}

// VerifiedPendingChild is an in-memory read fence, not an admission record.
// ResourceVersion must be revalidated before publishing the parent's seal;
// it is not part of the durable seal's content identity.
type VerifiedPendingChild struct {
	Binding         ChildBinding
	ResourceVersion string
}

type pendingBatchIdentity struct {
	Namespace       string
	Kind            string
	Project, Parent tidev1alpha3.ScopeRef
	Key             tidev1alpha3.StageRevisionKey
}

type preparedPendingChild struct {
	intent              PendingChildIntent
	binding             ChildBinding
	planning, execution []tidev1alpha3.StagePrerequisite
}

// VerifyPendingBatch checks a complete nonempty direct-child batch without
// writing. It validates local graphs and refetches each observed incarnation,
// returning no partial read set. External/expanded Project graph validation,
// admission serialization and no-work acceptance remain separate requirements.
// The returned versions are snapshots, not an atomic cross-object transaction.
func (s PendingChildStore) VerifyPendingBatch(ctx context.Context, intents []PendingChildIntent) ([]VerifiedPendingChild, error) {
	if s.Reader == nil || s.CheckPending == nil {
		return nil, fmt.Errorf("authoritative reader and pending admission guard are required")
	}
	prepared, err := preparePendingBatch(intents)
	if err != nil {
		return nil, err
	}
	out := make([]VerifiedPendingChild, 0, len(prepared))
	for _, child := range prepared {
		if err = s.CheckPending(ctx, child.intent.Pending); err != nil {
			return nil, fmt.Errorf("check pending batch admission: %w", err)
		}
		observed, readErr := s.readPendingIncarnation(ctx, child.intent.Pending, child.intent.UID)
		if readErr != nil {
			return nil, readErr
		}
		if !pendingDependenciesEqual(observed, child.planning, child.execution) {
			return nil, fmt.Errorf("child dependencies are not finalized")
		}
		if observed.GetResourceVersion() == "" {
			return nil, fmt.Errorf("child read has no resourceVersion")
		}
		out = append(out, VerifiedPendingChild{Binding: child.binding, ResourceVersion: observed.GetResourceVersion()})
	}
	// Recheck after all reads, including a lease/admission change while the API
	// requests were in flight. The seal writer still owns the final version fence.
	if err = s.CheckPending(ctx, prepared[0].intent.Pending); err != nil {
		return nil, fmt.Errorf("pending admission changed during batch verification: %w", err)
	}
	return out, nil
}

func preparePendingBatch(intents []PendingChildIntent) ([]preparedPendingChild, error) {
	if len(intents) == 0 || len(intents) > 16 {
		return nil, fmt.Errorf("batch verification requires 1 through 16 children; empty outcomes require no-work admission")
	}
	prepared := make([]preparedPendingChild, 0, len(intents))
	bindings := make([]ChildBinding, 0, len(intents))
	planningGraph := make(map[string][]tidev1alpha3.StagePrerequisite, len(intents))
	executionGraph := make(map[string][]tidev1alpha3.StagePrerequisite, len(intents))
	var identity pendingBatchIdentity
	for i, intent := range intents {
		if err := validatePendingChild(intent.Pending); err != nil {
			return nil, err
		}
		current, binding := pendingIntentIdentity(intent)
		if i == 0 {
			identity = current
		} else if current != identity {
			return nil, fmt.Errorf("children do not belong to one parent revision and child mode")
		}
		if current.Kind == kindTask && len(intent.Planning) != 0 {
			return nil, fmt.Errorf("task cannot declare Stage planning prerequisites")
		}
		planned, err := normalizeFinalReferences(binding.Scope, intent.Planning, false)
		if err != nil {
			return nil, err
		}
		executed, err := normalizeFinalReferences(binding.Scope, intent.Execution, true)
		if err != nil {
			return nil, err
		}
		prepared = append(prepared, preparedPendingChild{intent: intent, binding: binding, planning: planned, execution: executed})
		bindings = append(bindings, binding)
		planningGraph[string(intent.UID)] = planned
		executionGraph[string(intent.UID)] = executed
	}
	if err := ValidateChildGraph(bindings, planningGraph); err != nil {
		return nil, fmt.Errorf("invalid batch planning graph: %w", err)
	}
	if err := ValidateChildGraph(bindings, executionGraph); err != nil {
		return nil, fmt.Errorf("invalid batch execution graph: %w", err)
	}
	sort.Slice(prepared, func(i, j int) bool { return prepared[i].binding.ChildKey < prepared[j].binding.ChildKey })
	return prepared, nil
}

func pendingIntentIdentity(intent PendingChildIntent) (pendingBatchIdentity, ChildBinding) {
	identity := pendingBatchIdentity{Namespace: intent.Pending.GetNamespace()}
	binding := ChildBinding{Scope: tidev1alpha3.ScopeRef{Name: intent.Pending.GetName(), UID: string(intent.UID)}}
	switch scope := intent.Pending.(type) {
	case *tidev1alpha3.Stage:
		identity.Kind = kindStage
		identity.Project = scope.Spec.ProjectRef
		identity.Parent = scope.Spec.ParentRef
		identity.Key = tidev1alpha3.StageRevisionKey{Revision: scope.Spec.ParentAdmission.Revision, PlanDigest: scope.Spec.ParentAdmission.PlanDigest}
		binding.ChildKey = scope.Spec.ParentAdmission.ChildKey
		// An unplanned new Stage's first proposal is revision 1. A supplied plan
		// pins its explicit revision. Neither inherits the containing plan number.
		binding.Revision = 1
		if scope.Spec.Plan != nil {
			binding.Revision = scope.Spec.Plan.Revision
		}
	case *tidev1alpha3.Task:
		identity.Kind = kindTask
		identity.Project = *scope.Spec.ProjectRef
		ref := scope.Spec.StageRef
		identity.Parent = tidev1alpha3.ScopeRef{Kind: kindStage, Name: ref.Name, UID: ref.UID}
		identity.Key = tidev1alpha3.StageRevisionKey{Revision: ref.Revision, PlanDigest: ref.PlanDigest}
		binding.ChildKey = ref.ChildKey
		binding.Revision = ref.Revision
	}
	binding.Scope.Kind = identity.Kind
	return identity, binding
}
