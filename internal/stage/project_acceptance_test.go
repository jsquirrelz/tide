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
	"errors"
	"reflect"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestProjectAcceptanceRequiresIndependentRootEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, project, stages := nestedOutcomeFixture(t)
	root := stages[0]
	// Synthetic Ready cannot supply an independent outcome or receipt.
	root.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionTrue, Reason: "StageAccepted", ObservedGeneration: root.Generation}}
	if err := api.Status().Update(ctx, root); err != nil {
		t.Fatal(err)
	}
	if result, err := ObserveAcceptedProject(ctx, api, repo, project); result != nil || !errors.Is(err, ErrProjectAcceptancePending) {
		t.Fatal("Ready alone established Project completion", result, err)
	}
	acceptSyntheticNestedStage(t, api, repo, root, syntheticNestedRuntime())
	before := project.DeepCopy()
	tip, err := repo.Reference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), false)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		accepted, err := ObserveAcceptedProject(ctx, api, repo, project)
		if err != nil || accepted == nil || len(accepted.Roots) != 1 || accepted.Roots[0].SourceUID != string(root.UID) || accepted.Roots[0].ExecutionID != root.Status.VerificationExecution.ID {
			t.Fatal("complete independent root evidence was not observed", accepted, err)
		}
		// Delivery pushes exactly the integration commit the root outcome checked.
		if accepted.Commit != tip.Hash().String() {
			t.Fatalf("accepted commit = %q, want the checked integration tip %s", accepted.Commit, tip.Hash())
		}
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil || !reflect.DeepEqual(before, project) {
		t.Fatal("read-only Project observation changed API data", err)
	}
	name := stageAcceptanceReference(string(root.UID), root.Status.VerificationExecution.ID)
	ref, err := repo.Reference(name, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.RemoveReference(name); err != nil {
		t.Fatal(err)
	}
	// A settled outcome without its receipt has not accepted: the Project
	// awaits that root rather than failing its observation.
	if accepted, err := ObserveAcceptedProject(ctx, api, repo, project); accepted != nil || !errors.Is(err, ErrProjectAcceptancePending) {
		t.Fatal("previous observation concealed missing native root acceptance", err)
	}
	if err := repo.Storer.SetReference(ref); err != nil {
		t.Fatal(err)
	}
	if _, err := ObserveAcceptedProject(ctx, api, repo, project); err != nil {
		t.Fatal("fresh observation did not recover exact restored evidence", err)
	}
}

func TestProjectAcceptanceRejectsChangedRootMembership(t *testing.T) {
	t.Parallel()
	seed, original, owner, scopes := nestedOutcomeFixture(t)
	acceptSyntheticNestedStage(t, seed, original, scopes[0], syntheticNestedRuntime())
	for _, fault := range []string{"missing root", "wrong root UID", "changed root key", "changed policy", "changed child", "pending accounting", "missing charge"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			api, repo, project, stages := copyNestedOutcome(t, original, owner, scopes)
			root := stages[0]
			if _, err := ObserveAcceptedProject(ctx, api, repo, project); err != nil {
				t.Fatal("fixture lacks accepted root", err)
			}
			switch fault {
			case "missing root":
				root.Finalizers = nil
				if err := api.Update(ctx, root); err != nil {
					t.Fatal(err)
				}
				if err := api.Delete(ctx, root); err != nil {
					t.Fatal(err)
				}
			case "wrong root UID":
				root.UID = "replacement-root"
				if err := api.Update(ctx, root); err != nil {
					t.Fatal(err)
				}
			case "changed root key":
				root.Spec.ParentAdmission.ChildKey = "replacement"
				if err := api.Update(ctx, root); err != nil {
					t.Fatal(err)
				}
			case "changed policy":
				project.Spec.StageDefaults.Verification.BudgetCents = new(int64(19))
				if err := api.Update(ctx, project); err != nil {
					t.Fatal(err)
				}
			case "changed child":
				stages[1].Spec.Plan.Revision++
				if err := api.Update(ctx, stages[1]); err != nil {
					t.Fatal(err)
				}
			case "pending accounting":
				project.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
				if err := api.Status().Update(ctx, project); err != nil {
					t.Fatal(err)
				}
			case "missing charge":
				refs, err := repo.Storer.IterReferences()
				if err != nil {
					t.Fatal(err)
				}
				var removed bool
				if err := refs.ForEach(func(ref *plumbing.Reference) error {
					if ref.Name() == outcomeSettlementReference(string(root.UID), root.Status.VerificationExecution.ID) {
						removed = true
						return repo.Storer.RemoveReference(ref.Name())
					}
					return nil
				}); err != nil || !removed {
					t.Fatal("root charge fixture missing", err)
				}
				refs.Close()
			}
			if result, err := ObserveAcceptedProject(ctx, api, repo, project); result != nil || err == nil {
				t.Fatal("changed membership or evidence supplied Project acceptance", fault)
			}
		})
	}
}
