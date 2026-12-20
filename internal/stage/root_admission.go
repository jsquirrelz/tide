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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// DefaultRootAdmission materializes and seals the entire initial root manifest.
// Intent's authoritative policy/hold and Lease checks cover the entire call.
// An explicit manifest is never replaced with a generated default.
type DefaultRootAdmission struct {
	Intent   RootIntentWriter
	Children client.Writer
}

func (a DefaultRootAdmission) Admit(ctx context.Context, expected *tidev1.Project) (*tidev1.Project, error) {
	if a.Children == nil {
		return nil, fmt.Errorf("root admission requires a child writer")
	}
	project, err := a.Intent.Ensure(ctx, expected)
	if err != nil {
		return nil, err
	}
	if project.Status.StageRootAdmission != nil {
		return project, nil
	}
	manifest, err := readRootManifest(ctx, a.Intent.Repository, project)
	if err != nil {
		return nil, err
	}
	proposals := make([]PendingChildProposal, 0, len(manifest.Children))
	for _, child := range manifest.Children {
		desired, err := BuildPendingStage(project, project, project.Status.StageRootPending.Key, child)
		if err != nil {
			return nil, err
		}
		proposals = append(proposals, PendingChildProposal{Pending: desired, Planning: child.Spec.PlanningPrerequisites, Execution: child.Spec.ExecutionDependencies})
	}
	validate := func(ctx context.Context) error { return a.validate(ctx, project, proposals) }
	store := PendingChildStore{Reader: a.Intent.Reader, Writer: a.Children, CheckPending: func(ctx context.Context, _ client.Object) error { return validate(ctx) }}
	materializer := PendingBatchMaterializer{Store: store,
		ValidateProposal: func(ctx context.Context, _ []PendingChildProposal) error { return validate(ctx) },
		ValidateResolved: func(ctx context.Context, _ []PendingChildIntent) error { return validate(ctx) }}
	children, err := materializer.Materialize(ctx, proposals)
	if err != nil {
		return nil, err
	}
	bindings := make([]ChildBinding, len(children))
	for n := range children {
		bindings[n] = children[n].Binding
	}
	seal, err := MaterializationSeal(projectScope(project), projectScope(project), project.Status.StageRootPending.Key, manifest, bindings)
	if err != nil {
		return nil, err
	}
	publisher := AdmissionPublisher{Reader: a.Intent.Reader, Status: a.Intent.Status, Validate: func(ctx context.Context, _ client.Object, expectedSeal string, observed []VerifiedPendingChild) error {
		if err := validate(ctx); err != nil {
			return err
		}
		if len(observed) != len(proposals) {
			return fmt.Errorf("root publication requires the complete child batch")
		}
		current := make([]ChildBinding, len(observed))
		for i, child := range observed {
			current[i] = child.Binding
		}
		actual, err := MaterializationSeal(projectScope(project), projectScope(project), project.Status.StageRootPending.Key, manifest, current)
		if err != nil {
			return err
		}
		if actual != expectedSeal {
			return fmt.Errorf("root materialization seal changed")
		}
		return nil
	}}
	observed, err := publisher.Publish(ctx, project, seal, children)
	if err != nil {
		return nil, err
	}
	return observed.(*tidev1.Project), nil
}

func (a DefaultRootAdmission) validate(ctx context.Context, expected *tidev1.Project, proposals []PendingChildProposal) error {
	current, err := a.Intent.Ensure(ctx, expected)
	if err != nil {
		return err
	}
	if current.ResourceVersion != expected.ResourceVersion {
		return ObservationChanged("root intent changed during materialization")
	}
	if current.Status.StageRootAdmission != nil {
		return fmt.Errorf("root intent changed during materialization")
	}
	inventory, err := ReadProjectInventory(ctx, a.Intent.Reader, current)
	if err != nil {
		return err
	}
	// Interrupted writes may leave a subset of these exact children.
	if len(inventory.Tasks) != 0 || len(inventory.Stages) > len(proposals) {
		return fmt.Errorf("unexpected work exists before root admission")
	}
	byName := make(map[string]client.Object, len(proposals))
	for _, proposal := range proposals {
		byName[proposal.Pending.GetName()] = proposal.Pending
	}
	for n := range inventory.Stages {
		scope := &inventory.Stages[n]
		desired, ok := byName[scope.Name]
		if !ok {
			return fmt.Errorf("unexpected root Stage %q", scope.Name)
		}
		if err := matchPendingChild(desired, scope); err != nil {
			return err
		}
		if scope.Status.PendingRevision != nil || scope.Status.AdmittedRevision != nil || scope.Status.Approval != nil || scope.Status.PlannerExecution != nil || scope.Status.VerificationExecution != nil {
			return fmt.Errorf("root advanced before containing admission")
		}
	}
	return inventory.ValidateProposedGraph(proposals)
}
