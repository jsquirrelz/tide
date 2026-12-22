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
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func plannerInputFixture(t *testing.T) (PlannerIntentWriter, *publicationTestWriter, *tidev1.Stage, *PlannerInput, string) {
	t.Helper()
	artifacts, dir := plannerArtifactFixture(t)
	artifacts.Stage.Spec.ParentRef = artifacts.Stage.Spec.ProjectRef
	artifacts.Stage.Spec.ParentAdmission = tidev1.StageParentAdmission{Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "root"}
	input, err := NewPlannerInput(artifacts.Stage, artifacts.Project, ResolvePolicy(), dispatch.ProviderSpec{Vendor: "openai", Model: "fixture", Params: map[string]string{"temperature": "0"}}, "example.invalid/planner@sha256:"+strings.Repeat("a", 64), artifacts.BaseCommit, 1, dispatch.Caps{WallClockSeconds: 60, Iterations: 5, InputTokens: 1000, OutputTokens: 1000})
	if err != nil {
		t.Fatal(err)
	}
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Stage{}).WithObjects(artifacts.Stage).Build()
	scope := artifacts.Stage.DeepCopy()
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	writer := &publicationTestWriter{SubResourceWriter: c.Status(), client: c}
	return PlannerIntentWriter{Reader: c, Status: writer, Repository: artifacts.Repository, AuthorName: artifacts.AuthorName, AuthorEmail: artifacts.AuthorEmail, Check: func(context.Context, *tidev1.Stage, *PlannerInput) error { return nil }}, writer, scope, input, dir
}

func TestPlannerInputPersistsBeforeIntentAndRecovers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, status, scope, input, dir := plannerInputFixture(t)
	head, err := w.Repository.Head()
	if err != nil {
		t.Fatal(err)
	}
	lost := errors.New("lost status response")
	status.lost = lost
	at := metav1.NewTime(time.Unix(1000, 0).UTC())
	if got, err := w.Ensure(ctx, scope, input, 1, at); got != nil || !errors.Is(err, lost) {
		t.Fatal("lost response not exposed", err)
	}
	status.lost = nil
	w.Repository, err = gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	current, err := w.Ensure(ctx, scope, input, 1, metav1.Now())
	if err != nil {
		t.Fatal(err)
	}
	if status.updates != 1 || !current.Status.PlannerExecution.RequestedAt.Equal(&at) {
		t.Fatal("retry rewrote intent or time")
	}
	ref := current.Status.PlannerExecution.Input
	raw, err := ReadGitManifest(ctx, w.Repository, ref, nil)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodePlannerInput(raw)
	if err != nil {
		t.Fatal(err)
	}
	env, err := decoded.Envelope(current.Status.PlannerExecution)
	if err != nil {
		t.Fatal(err)
	}
	if env.AttemptID != current.Status.PlannerExecution.ID || env.TaskUID != string(scope.UID) || env.Role != "planner" || env.Level != "stage" || env.SignedToken != "" || env.Rung != "" || env.IsRepoWriteCapable() {
		t.Fatal("incorrect Stage envelope identity or authority")
	}
	for _, key := range []string{"signedToken", "attemptID", "jobUID", "requestedAt"} {
		if strings.Contains(string(raw), `"`+key+`"`) {
			t.Fatal("runtime identity leaked into snapshot", key)
		}
	}
	if !strings.Contains(env.Prompt, input.Scope.Goal) || !strings.Contains(env.Prompt, input.BaseCommit) {
		t.Fatal("planner did not receive bound goal/base")
	}
	env.Provider.Params["temperature"] = "1"
	if decoded.Provider.Params["temperature"] != "0" {
		t.Fatal("envelope aliases immutable input")
	}
	after, err := w.Repository.Head()
	if err != nil || head.Hash() != after.Hash() {
		t.Fatal("input persistence moved branch", err)
	}
	// The same current attempt is recovered even after a separate Job observation.
	current.Status.PlannerExecution.State = "Running"
	current.Status.PlannerExecution.JobUID = "observed-job"
	if err := status.client.Status().Update(ctx, current); err != nil {
		t.Fatal(err)
	}
	got, err := w.Ensure(ctx, scope, input, 1, metav1.Now())
	if err != nil || got.Status.PlannerExecution.State != "Running" || status.updates != 1 {
		t.Fatal("advanced attempt restarted", err)
	}
}

func TestPlannerInputRejectsDriftAndAllowsTitleEdit(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"title", "goal", "provider", "policy", "base", "image", "caps"} {
		t.Run(change, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			w, status, scope, input, _ := plannerInputFixture(t)
			current, err := w.Ensure(ctx, scope, input, 1, metav1.Now())
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "title":
				current.Spec.Title = "renamed"
				if err := status.client.Update(ctx, current); err != nil {
					t.Fatal(err)
				}
			case "goal":
				current.Spec.Goal = "changed goal"
				if err := status.client.Update(ctx, current); err != nil {
					t.Fatal(err)
				}
			case "provider":
				input.Provider.Model = "changed"
			case "policy":
				input.Policy.Policy.Approval.Mode = new("required")
			case "base":
				input.BaseCommit = strings.Repeat("c", 40)
			case "image":
				input.Image = "example.invalid/planner@sha256:" + strings.Repeat("b", 64)
			case "caps":
				input.Caps.InputTokens++
			}
			got, err := w.Ensure(ctx, scope, input, 1, metav1.Now())
			if change == "title" {
				if err != nil || got == nil {
					t.Fatal("display edit invalidated input", err)
				}
			} else if err == nil || got != nil {
				t.Fatal("changed input reused execution")
			}
			if status.updates != 1 {
				t.Fatal("drift rewrote intent")
			}
		})
	}
}

func TestPlannerInputTransportRejectsCredentialsAndBounds(t *testing.T) {
	t.Parallel()
	_, _, _, input, _ := plannerInputFixture(t)
	raw, err := encodePlannerInput(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"signedToken":"fixture"`, `"attemptID":"chosen"`, `"Version":1`, `"version":1`} {
		bad := append([]byte{'{'}, []byte(field+",")...)
		bad = append(bad, raw[1:]...)
		if _, err := DecodePlannerInput(bad); err == nil {
			t.Fatal("unexpected/duplicate field accepted", field)
		}
	}
	input.Image = "example.invalid/planner:mutable"
	if _, err := encodePlannerInput(input); err == nil {
		t.Fatal("mutable image accepted")
	}
	input.Image = "example.invalid/planner@sha256:" + strings.Repeat("a", 64)
	input.Scope.Goal = strings.Repeat("é", 200000)
	if _, err := encodePlannerInput(input); err == nil {
		t.Fatal("oversized snapshot accepted")
	}
}

func TestPlannerInputStopsBeforeStatusOnPersistenceOrFenceFailure(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"retention", "fence", "scope"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			w, status, scope, input, _ := plannerInputFixture(t)
			switch fault {
			case "retention":
				wrapped := &rootReferenceFailure{Storer: w.Repository.Storer, after: true}
				w.Repository = &gogit.Repository{Storer: wrapped}
			case "fence":
				calls := 0
				w.Check = func(context.Context, *tidev1.Stage, *PlannerInput) error {
					calls++
					if calls > 1 {
						return ErrAdmissionLeaseLost
					}
					return nil
				}
			case "scope":
				input.Stage.UID = "other"
			}
			if got, err := w.Ensure(ctx, scope, input, 1, metav1.Now()); got != nil || err == nil {
				t.Fatal("failed persistence/fence accepted")
			}
			if status.updates != 0 {
				t.Fatal("status published before successful input retention")
			}
		})
	}
}

func TestPlannerInputOwnsResolvedConfiguration(t *testing.T) {
	t.Parallel()
	_, _, _, input, _ := plannerInputFixture(t)
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := DecodePlannerInput(raw)
	if err != nil {
		t.Fatal(err)
	}
	input.Provider.Params["temperature"] = "1"
	input.Policy.Policy.Planning.Enabled = new(false)
	if copied.Provider.Params["temperature"] != "0" || !*copied.Policy.Policy.Planning.Enabled {
		t.Fatal("decoded snapshot aliases inputs")
	}
}

func TestPlannerInputRejectsForgedExecutionBinding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, status, scope, input, _ := plannerInputFixture(t)
	current, err := w.Ensure(ctx, scope, input, 1, metav1.Now())
	if err != nil {
		t.Fatal(err)
	}
	current.Status.PlannerExecution.ID = "unrelated-execution"
	if _, err := input.Envelope(current.Status.PlannerExecution); err == nil {
		t.Error("envelope accepted a forged execution ID")
	}
	if err := status.client.Status().Update(ctx, current); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Ensure(ctx, scope, input, 1, metav1.Now()); err == nil || got != nil {
		t.Error("recovery accepted a forged execution ID")
	}
}

func TestPlannerInputRecoveryChecksLineageAndCurrentVersion(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"lineage", "concurrent update"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			w, status, scope, input, _ := plannerInputFixture(t)
			current, err := w.Ensure(ctx, scope, input, 1, metav1.Now())
			if err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "lineage":
				ref := current.Status.PlannerExecution.Input
				commit, err := w.Repository.CommitObject(plumbing.NewHash(ref.Commit))
				if err != nil {
					t.Fatal(err)
				}
				commit.ParentHashes = nil
				commit.Message = "wrong input lineage"
				hash, err := storeRootObject(ctx, w.Repository, commit)
				if err != nil {
					t.Fatal(err)
				}
				ref.Commit = hash.String()
				changed, err := NewPlannerExecution(current, ref, 1, 1, current.Status.PlannerExecution.RequestedAt)
				if err != nil {
					t.Fatal(err)
				}
				current.Status.PlannerExecution = changed
				if err := status.client.Status().Update(ctx, current); err != nil {
					t.Fatal(err)
				}
			case "concurrent update":
				calls := 0
				w.Check = func(ctx context.Context, _ *tidev1.Stage, _ *PlannerInput) error {
					calls++
					if calls != 2 {
						return nil
					}
					var fresh tidev1.Stage
					if err := status.client.Get(ctx, client.ObjectKeyFromObject(scope), &fresh); err != nil {
						return err
					}
					fresh.Spec.Title = "concurrent display edit"
					return status.client.Update(ctx, &fresh)
				}
			}
			if got, err := w.Ensure(ctx, scope, input, 1, metav1.Now()); err == nil || got != nil {
				t.Fatal("recovered unverified input lineage or stale version")
			}
		})
	}
}
