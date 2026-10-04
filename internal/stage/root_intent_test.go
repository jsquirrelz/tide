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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func rootIntentFixture(t *testing.T) (RootIntentWriter, *publicationTestWriter, *tidev1.Project) {
	t.Helper()
	repo, _, base, _ := gitManifestFixture(t)
	project := rootArtifactProject(base.Commit)
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(project).WithObjects(project).Build()
	writer := &publicationTestWriter{SubResourceWriter: c.Status(), client: c}
	coordinator := RootIntentWriter{Reader: c, Status: writer, Repository: repo,
		Author: func(*tidev1.Project) (string, string) { return "Fixture", "fixture@example.invalid" },
		Policy: func(_ context.Context, p *tidev1.Project) (ResolvedPolicy, error) {
			return ResolvePolicy(PolicyLayer{Policy: p.Spec.StageDefaults}), nil
		},
		CheckExclusive: func(context.Context) error { return nil }}
	return coordinator, writer, project
}

func TestRootIntentRecoversLostStatusResponse(t *testing.T) {
	coordinator, writer, project := rootIntentFixture(t)
	lost := errors.New("lost pending response")
	writer.lost = lost
	if got, err := coordinator.Ensure(context.Background(), project); got != nil || !errors.Is(err, lost) {
		t.Fatal("lost response not surfaced", err)
	}
	var committed tidev1.Project
	if err := writer.client.Get(context.Background(), client.ObjectKeyFromObject(project), &committed); err != nil {
		t.Fatal(err)
	}
	pending := committed.Status.StageRootPending.DeepCopy()
	if pending == nil || pending.Seal != "" || pending.AdmittedAt != nil || committed.Status.StageRootAdmission != nil {
		t.Fatal("pending intent implied admission")
	}
	got, err := coordinator.Ensure(context.Background(), project)
	if err != nil || !reflect.DeepEqual(got.Status.StageRootPending, pending) || writer.updates != 1 {
		t.Fatal("lost response retry changed pending intent", err)
	}
	if project.Status.StageRootPending != nil {
		t.Fatal("writer mutated caller snapshot")
	}
}

func TestRootIntentRejectsChangedPendingInputs(t *testing.T) {
	for _, field := range []string{"outcome", "policy", "base", "project UID"} {
		t.Run(field, func(t *testing.T) {
			coordinator, writer, project := rootIntentFixture(t)
			current, err := coordinator.Ensure(context.Background(), project)
			if err != nil {
				t.Fatal(err)
			}
			pending := current.Status.StageRootPending.DeepCopy()
			switch field {
			case "outcome":
				current.Spec.OutcomePrompt += "changed"
				err = writer.client.Update(context.Background(), current)
			case "policy":
				current.Spec.StageDefaults = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new(approvalModeRequired)}}
				err = writer.client.Update(context.Background(), current)
			case "base":
				current.Status.Git.BaseSHA = "0000000000000000000000000000000000000000"
				err = writer.client.Status().Update(context.Background(), current)
			case "project UID":
				project.UID = "other-incarnation"
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := coordinator.Ensure(context.Background(), project); err == nil || writer.updates != 1 {
				t.Fatal("changed intent replaced or accepted")
			}
			if err := writer.client.Get(context.Background(), client.ObjectKeyFromObject(current), current); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(current.Status.StageRootPending, pending) {
				t.Fatal("changed input rewrote existing pending intent")
			}
		})
	}
}

func TestRootIntentFencesPolicyOwnershipAndStatusConflicts(t *testing.T) {
	for _, failure := range []string{"policy changes", "ownership lost", "API conflict"} {
		t.Run(failure, func(t *testing.T) {
			coordinator, writer, project := rootIntentFixture(t)
			switch failure {
			case "policy changes":
				calls := 0
				coordinator.Policy = func(context.Context, *tidev1.Project) (ResolvedPolicy, error) {
					calls++
					p := ResolvePolicy()
					if calls > 1 {
						p.Policy.Approval.Mode = new(approvalModeRequired)
					}
					return p, nil
				}
			case "ownership lost":
				calls := 0
				coordinator.CheckExclusive = func(context.Context) error {
					calls++
					if calls > 2 {
						return ErrAdmissionLeaseLost
					}
					return nil
				}
			case "API conflict":
				writer.race = true
			}
			got, err := coordinator.Ensure(context.Background(), project)
			if got != nil || err == nil {
				t.Fatal("unfenced root intent written")
			}
			var current tidev1.Project
			if getErr := writer.client.Get(context.Background(), client.ObjectKeyFromObject(project), &current); getErr != nil {
				t.Fatal(getErr)
			}
			if current.Status.StageRootPending != nil {
				t.Fatal("failed intent became current")
			}
			if failure == "API conflict" {
				if !apierrors.IsConflict(err) || writer.updates != 1 || current.Annotations["concurrent"] != "retained" {
					t.Fatal("conflict overwrote concurrent metadata or retried", err)
				}
			} else if writer.updates != 0 {
				t.Fatal("guard failure reached status writer")
			}
		})
	}
}
