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
	"strings"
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
	t.Parallel()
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
	t.Parallel()
	for _, field := range []string{"outcome", "policy", "base", "project UID"} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()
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
	t.Parallel()
	for _, failure := range []string{"policy changes", "ownership lost", "API conflict"} {
		t.Run(failure, func(t *testing.T) {
			t.Parallel()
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

func TestExplicitRootAdmission(t *testing.T) {
	t.Parallel()
	const manifest = `{"manifestVersion":1,"childMode":"stages","children":[
		{"childKey":"left","spec":{"title":"Left","goal":"Produce left"}},
		{"childKey":"right","spec":{"title":"Right","goal":"Produce right","executionDependencies":[{"childKey":"left","evidence":"accepted"}]}}
	]}`
	// A fault in the pinned content refuses the root for good. Provenance that
	// does not match the initialized workspace is not a content refusal.
	refused := map[string]string{"wrong digest": "does not match pinned SHA-256", "missing dependency": "unresolved manifest child key", "empty": "nonempty Stage manifest",
		"self dependency": "child cannot depend on itself", "cycle": "project dependency barrier cycle", "duplicate key": "invalid or duplicate manifest child key", "oversized": "exceeds configured byte limit"}
	for _, scenario := range []string{"retry", "wrong digest", "wrong base", "missing dependency", "empty", "self dependency", "cycle", "duplicate key", "oversized"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			intent, writer, project := rootIntentFixture(t)
			ctx := context.Background()
			tree, err := intent.Repository.Worktree()
			if err != nil {
				t.Fatal(err)
			}
			raw := manifest
			switch scenario {
			case "missing dependency":
				raw = strings.Replace(raw, `"left","evidence"`, `"absent","evidence"`, 1)
			case "empty":
				raw = `{"manifestVersion":1,"childMode":"stages","children":[]}`
			case "self dependency":
				raw = strings.Replace(raw, `"left","evidence"`, `"right","evidence"`, 1)
			case "cycle":
				raw = strings.Replace(raw, `"goal":"Produce left"}`, `"goal":"Produce left","executionDependencies":[{"childKey":"right","evidence":"accepted"}]}`, 1)
			case "duplicate key":
				raw = strings.Replace(raw, `"childKey":"right"`, `"childKey":"left"`, 1)
			}
			ref := commitManifestFixture(t, intent.Repository, tree.Filesystem.Root(), []byte(raw))
			if scenario == "wrong digest" {
				ref.SHA256 = strings.Repeat("0", 64)
			}
			if scenario != "wrong base" {
				project.Status.Git.BaseSHA = ref.Commit
				if err := writer.client.Status().Update(ctx, project); err != nil {
					t.Fatal(err)
				}
			}
			project.Spec.StageRootManifest = &ref
			if scenario == "oversized" {
				project.Spec.StageLimits = &tidev1.StageLimits{MaxManifestBytes: new(int32(64))}
			}
			if err := writer.client.Update(ctx, project); err != nil {
				t.Fatal(err)
			}
			intent.Reader = &containingFixtureReader{Client: writer.client}
			children := &pendingTestWriter{Client: writer.client}
			admission := DefaultRootAdmission{Intent: intent, Children: children}
			if scenario != "retry" {
				_, err := admission.Admit(ctx, project)
				if err == nil || children.creates != 0 {
					t.Fatalf("invalid root batch reached materialization, creates=%d err=%v", children.creates, err)
				}
				want, ok := refused[scenario]
				if errors.Is(err, ErrManifestInvalid) != ok || !strings.Contains(err.Error(), want) {
					t.Fatalf("refusal %v: marked %t, want marked %t naming %q", err, errors.Is(err, ErrManifestInvalid), ok, want)
				}
				return
			}
			lost := errors.New("lost root create")
			children.lostResponse = lost
			if _, err := admission.Admit(ctx, project); !errors.Is(err, lost) || children.creates != 1 {
				t.Fatalf("failed to exercise interrupted root creation %v", err)
			}
			children.lostResponse = nil
			got, err := admission.Admit(ctx, project)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status.StageRootAdmission == nil || got.Status.StageRootAdmission.Seal == "" || children.creates != 2 {
				t.Fatal("incomplete root batch")
			}
			var scopes tidev1.StageList
			if err := writer.client.List(ctx, &scopes); err != nil || len(scopes.Items) != 2 {
				t.Fatal(err)
			}
			for i := range scopes.Items {
				scope := &scopes.Items[i]
				if err := VerifyContainingAdmission(ctx, intent.Reader, intent.Repository, scope); err != nil {
					t.Fatal(err)
				}
				if scope.Spec.ParentAdmission.ChildKey == "right" && (len(scope.Spec.ExecutionDependencies) != 1 || scope.Spec.ExecutionDependencies[0].Target.UID == "" || scope.Spec.ExecutionDependencies[0].Target.UID == string(scope.UID)) {
					t.Fatal("unbound dependency")
				}
			}
		})
	}
}
