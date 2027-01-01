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

package controller

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitobject "github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type taskCleanupFixtureTB interface {
	Helper()
	TempDir() string
	Fatal(...any)
}

// Retains internally valid fixture input, not proof of live admission. Cleanup
// must work after parent removal and never reconstruct today's planning gates.
func stageTaskCleanupInput(t taskCleanupFixtureTB, task *tidev1.Task, versions ...int) (string, *gogit.Repository, tidev1.StageArtifactRef) {
	t.Helper()
	return stageTaskFixtureInput(t, task, dispatch.ProviderSpec{Vendor: "openai", Model: "fixture"}, versions...)
}

func stageTaskFixtureInput(t taskCleanupFixtureTB, task *tidev1.Task, provider dispatch.ProviderSpec, versions ...int) (string, *gogit.Repository, tidev1.StageArtifactRef) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, task.Spec.ProjectRef.UID, "workspace", "repo.git")
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fixture.txt"), []byte("cleanup input fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("fixture.txt"); err != nil {
		t.Fatal(err)
	}
	commit, err := wt.Commit("cleanup base", &gogit.CommitOptions{Author: &gitobject.Signature{Name: "Fixture", Email: "fixture@example.invalid", When: time.Unix(1, 0)}})
	if err != nil {
		t.Fatal(err)
	}
	if task.Spec.PromptPath == "" {
		task.Spec.PromptPath = "prompts/work.json"
	}
	scope := task.DeepCopy()
	scope.DeletionTimestamp = nil
	scope.ResourceVersion = "1"
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(scope).Build()
	if err := api.Get(context.Background(), client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	parent := tidev1.ScopeRef{Kind: "Stage", Name: scope.Spec.StageRef.Name, UID: scope.Spec.StageRef.UID}
	artifact := tidev1.StageArtifactRef{Path: "plan.json", Commit: commit.String(), SHA256: strings.Repeat("a", 64), SourceUID: parent.UID}
	manifest := artifact
	manifest.Path = "children.json"
	plan := &tidev1.StagePlanBinding{Revision: scope.Spec.StageRef.Revision, Digest: scope.Spec.StageRef.PlanDigest, Artifact: artifact, ChildrenManifest: manifest, ChildMode: "tasks"}
	policy := stageadmission.ResolvePolicy()
	digest, err := stageadmission.PolicyDigest(policy)
	if err != nil {
		t.Fatal(err)
	}
	stamp := metav1.NewTime(time.Unix(2, 0))
	admission := &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}, Artifact: artifact, Manifest: manifest, ManifestDigest: manifest.SHA256, EffectivePolicyDigest: digest, ChildMode: "tasks", Seal: strings.Repeat("b", 64), AdmittedAt: &stamp}
	prompt := "Execute cleanup fixture"
	input := &stageadmission.TaskInput{Version: 2, Namespace: scope.Namespace, Task: tidev1.ScopeRef{Kind: "Task", Name: scope.Name, UID: string(scope.UID)}, Spec: *scope.Spec.DeepCopy(), Ancestry: []stageadmission.TaskInputAncestor{{Stage: parent, Parent: *scope.Spec.ProjectRef}}, ParentPlan: plan, Admission: admission, Prompt: prompt, PromptRef: tidev1.StageArtifactRef{Path: scope.Spec.PromptPath, Commit: commit.String(), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(prompt))), SourceUID: parent.UID}, BaseCommit: commit.String(), Branch: "tide/cleanup-fixture", Policy: policy, Provider: provider, Image: "example.invalid/executor@sha256:" + strings.Repeat("a", 64), Caps: dispatch.Caps{WallClockSeconds: 60, Iterations: 1, InputTokens: 100, OutputTokens: 100}}
	if len(versions) == 1 {
		input.Version = versions[0]
	}
	ref, err := (stageadmission.TaskInputWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *stageadmission.TaskInput) error { return nil }}).Persist(context.Background(), scope, input)
	if err != nil {
		t.Fatal(err)
	}
	return root, repo, ref
}
