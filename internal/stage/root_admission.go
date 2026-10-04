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

// DefaultRootAdmission materializes and seals the generated one-root manifest.
// Intent's authoritative policy/hold and Lease checks cover the entire call.
// Explicit manifests use a separate admission path; this coordinator never
// substitutes a generated root for one. A sealed root is a prerequisite for Stage planning,
// not Task execution, acceptance or Project completion.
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
	manifest, err := DefaultRootManifest(project)
	if err != nil {
		return nil, err
	}
	desired, err := BuildPendingStage(project, project, project.Status.StageRootPending.Key, manifest.Children[0])
	if err != nil {
		return nil, err
	}
	proposals := []PendingChildProposal{{Pending: desired}}
	validate := func(ctx context.Context) error { return a.validate(ctx, project, desired, proposals) }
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
		if len(observed) != 1 || observed[0].Binding.Scope.Name != desired.Name {
			return fmt.Errorf("root publication requires the complete generated child")
		}
		actual, err := MaterializationSeal(projectScope(project), projectScope(project), project.Status.StageRootPending.Key, manifest, []ChildBinding{observed[0].Binding})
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

func (a DefaultRootAdmission) validate(ctx context.Context, expected *tidev1.Project, desired *tidev1.Stage, proposals []PendingChildProposal) error {
	current, err := a.Intent.Ensure(ctx, expected)
	if err != nil {
		return err
	}
	if current.ResourceVersion != expected.ResourceVersion || current.Status.StageRootAdmission != nil {
		return fmt.Errorf("root intent changed during materialization")
	}
	inventory, err := ReadProjectInventory(ctx, a.Intent.Reader, current)
	if err != nil {
		return err
	}
	// The complete default root manifest contains one unplanned Stage and no
	// Tasks. Reject all other Project inventory, including orphaned/old work,
	// rather than infer an initial root set from surviving objects. Thus the
	// proposed active inventory is exactly one Stage, within every valid limit.
	if len(inventory.Tasks) != 0 || len(inventory.Stages) > 1 {
		return fmt.Errorf("unexpected work exists before default root admission")
	}
	for n := range inventory.Stages {
		current := &inventory.Stages[n]
		if err := matchPendingChild(desired, current); err != nil {
			return err
		}
		if len(current.Spec.PlanningPrerequisites) != 0 || len(current.Spec.ExecutionDependencies) != 0 || current.Status.PendingRevision != nil || current.Status.AdmittedRevision != nil || current.Status.Approval != nil {
			return fmt.Errorf("default root changed or advanced before containing admission")
		}
	}
	return inventory.ValidateProposedGraph(proposals)
}
