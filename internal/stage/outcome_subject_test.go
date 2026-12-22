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
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// These are isolated copies of privacy-checked retained runtime evidence.
// Mutating them exercises read boundaries; no live API or Git state is changed.
func outcomeSubjectFixture(t *testing.T) (client.Client, *gogit.Repository, *tidev1.Project, *tidev1.Stage, []*tidev1.Task) {
	t.Helper()
	dir := t.TempDir()
	f, err := os.Open("testdata/outcome-subject/repo.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	tarReader := tar.NewReader(gz)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil || !filepath.IsLocal(header.Name) || !strings.HasPrefix(header.Name, "repo.git/") && header.Name != "repo.git" {
			t.Fatal("invalid retained fixture archive", err)
		}
		path := filepath.Join(dir, header.Name)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			if header.Size > plannerOutputMaxBytes {
				t.Fatal("fixture archive member exceeds bound")
			}
			data, err := io.ReadAll(io.LimitReader(tarReader, plannerOutputMaxBytes+1))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("fixture archive contains an unsupported member")
		}
	}
	repo, err := gogit.PlainOpen(filepath.Join(dir, "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	api, project, scope, tasks := outcomeSubjectObjects(t)
	return api, repo, project, scope, tasks
}

// Tests that already own a repository or exercise only capacity still need
// independent, API-normalized objects. Avoid extracting a second Git archive.
func outcomeSubjectObjects(t *testing.T) (client.Client, *tidev1.Project, *tidev1.Stage, []*tidev1.Task) {
	t.Helper()
	raw, err := os.ReadFile("testdata/outcome-subject/objects.json")
	if err != nil {
		t.Fatal(err)
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	var project *tidev1.Project
	var scope *tidev1.Stage
	var tasks []*tidev1.Task
	objects := make([]client.Object, 0, len(entries))
	for _, entry := range entries {
		var kind struct{ Kind string }
		if err := json.Unmarshal(entry, &kind); err != nil {
			t.Fatal(err)
		}
		var object client.Object
		switch kind.Kind {
		case kindProject:
			project = &tidev1.Project{}
			object = project
		case kindStage:
			scope = &tidev1.Stage{}
			object = scope
		case kindTask:
			task := &tidev1.Task{}
			tasks = append(tasks, task)
			object = task
		default:
			t.Fatal("unknown retained fixture object kind")
		}
		if err := json.Unmarshal(entry, object); err != nil {
			t.Fatal(err)
		}
		objects = append(objects, object)
	}
	return outcomeSubjectClient(t, objects), project, scope, tasks
}

func outcomeSubjectClient(t *testing.T, objects []client.Object) client.Client {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	api := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Project{}, &tidev1.Stage{}, &tidev1.Task{}).WithObjects(objects...).Build()
	// Compare authoritative typed observations, after fake-client normalization.
	for _, object := range objects {
		if err := api.Get(context.Background(), client.ObjectKeyFromObject(object), object); err != nil {
			t.Fatal(err)
		}
	}
	return &containingFixtureReader{Client: api}
}

// Prepare a table's common prefix once. Clone the entire inventory and Git
// directory for each fault so no mutable status, reference or writer is shared.
func prepareOutcomeCopies(t *testing.T, api client.Client, repo *gogit.Repository, scope *tidev1.Stage) func(*testing.T) (client.Client, *gogit.Repository, *tidev1.Stage) {
	t.Helper()
	ref := scope.Spec.ProjectRef
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: ref.Name, Namespace: scope.Namespace, UID: types.UID(ref.UID)}}
	inventory, err := ReadProjectInventory(context.Background(), api, project)
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Stages) != 1 || !reflect.DeepEqual(&inventory.Stages[0], scope) {
		t.Fatal("expected exactly the original Stage in the fixture inventory")
	}
	return func(t *testing.T) (client.Client, *gogit.Repository, *tidev1.Stage) {
		t.Helper()
		stage := inventory.Stages[0].DeepCopy()
		objects := make([]client.Object, 0, 2+len(inventory.Tasks))
		objects = append(objects, inventory.Project.DeepCopy(), stage)
		for i := range inventory.Tasks {
			objects = append(objects, inventory.Tasks[i].DeepCopy())
		}
		client := outcomeSubjectClient(t, objects)
		if !reflect.DeepEqual(stage, scope) {
			t.Fatal("copy changed the original Stage")
		}
		return client, copyEvidenceRepo(t, repo), stage
	}
}

func TestReadOutcomeSubjectRetainsAcceptedChildrenWithoutAcceptingStage(t *testing.T) {
	t.Parallel()
	api, repo, project, scope, _ := outcomeSubjectFixture(t)
	before := scope.DeepCopy()
	refs, err := repo.Storer.IterReferences()
	if err != nil {
		t.Fatal(err)
	}
	var originals []string
	if err := refs.ForEach(func(ref *plumbing.Reference) error { originals = append(originals, ref.String()); return nil }); err != nil {
		t.Fatal(err)
	}
	subject, err := ReadOutcomeSubject(context.Background(), api, repo, scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(subject.Children) != 2 || subject.BaseCommit != "6e21677fb6988efc55cec62f1a77b57ba21b5a8c" || subject.Stage.UID != string(scope.UID) || subject.Scope.ProjectRef != projectScope(project) || subject.Admission.Seal != scope.Status.AdmittedRevision.Seal {
		t.Fatalf("outcome input lost exact acceptance or integration bindings: %+v", subject)
	}
	if subject.Children[0].Binding.ChildKey != "first" || subject.Children[0].IntegratedCommit != "adc96d7c540c29258b01cd6df8b03512894d772a" || subject.Children[1].Binding.ChildKey != "second" {
		t.Fatal("accepted child inputs lost deterministic identity or ancestry")
	}
	for _, child := range subject.Children {
		if child.Acceptance.SourceUID != child.Binding.Scope.UID || child.Acceptance.Path != "acceptance.json" || child.Acceptance.ExecutionID == "" {
			t.Fatal("child acceptance provenance is incomplete")
		}
	}
	var current tidev1.Stage
	if err := api.Get(context.Background(), client.ObjectKeyFromObject(scope), &current); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, &current) || meta.IsStatusConditionTrue(current.Status.Conditions, "Ready") {
		t.Fatal("independent check preparation changed or accepted the Stage")
	}
	after, err := repo.Storer.IterReferences()
	if err != nil {
		t.Fatal(err)
	}
	var retained []string
	if err := after.ForEach(func(ref *plumbing.Reference) error { retained = append(retained, ref.String()); return nil }); err != nil {
		t.Fatal(err)
	}
	sort.Strings(originals)
	sort.Strings(retained)
	if !reflect.DeepEqual(originals, retained) {
		t.Fatal("outcome observation changed retained Git references")
	}
}

func TestReadOutcomeSubjectHoldsMissingOrConflictingEvidence(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"executor completed only", "forged Ready condition", "missing child", "replaced child", "changed plan", "missing admission", "Project billing hold", "Stage rescope hold", "rolled back integration", "symbolic integration branch", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			api, repo, project, scope, tasks := outcomeSubjectFixture(t)
			ctx := context.Background()
			update := func(object client.Object, status bool) {
				var err error
				if status {
					err = api.Status().Update(ctx, object)
				} else {
					err = api.Update(ctx, object)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			switch scenario {
			case "executor completed only", "forged Ready condition":
				if err := repo.Storer.RemoveReference(taskAcceptanceReference(string(tasks[0].UID), tasks[0].Status.StageExecution.ID)); err != nil {
					t.Fatal(err)
				}
				if scenario == "forged Ready condition" {
					meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionTrue, Reason: "Claimed", Message: "Children looked complete"})
					update(scope, true)
				}
			case "missing child":
				tasks[0].Finalizers = nil
				update(tasks[0], false)
				if err := api.Delete(ctx, tasks[0]); err != nil {
					t.Fatal(err)
				}
			case "replaced child":
				tasks[0].UID = "replacement-uid"
				update(tasks[0], false)
			case "changed plan":
				scope.Spec.Plan.Digest = strings.Repeat("f", 64)
				update(scope, false)
			case "missing admission":
				scope.Status.AdmittedRevision = nil
				update(scope, true)
			case "Project billing hold":
				meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionUnknown, Reason: "Unavailable"})
				update(project, true)
			case "Stage rescope hold":
				meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: tidev1.ConditionRescopeHold, Status: metav1.ConditionTrue, Reason: "Rescoping"})
				update(scope, true)
			case "rolled back integration":
				if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), plumbing.NewHash(project.Status.Git.BaseSHA))); err != nil {
					t.Fatal(err)
				}
			case "symbolic integration branch":
				if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), "refs/heads/main")); err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			subject, err := ReadOutcomeSubject(ctx, api, repo, scope)
			if err == nil || subject != nil {
				t.Fatalf("%s supplied executable outcome input: %+v, %v", scenario, subject, err)
			}
		})
	}
}

func TestReadOutcomeSubjectExplicitNoWorkStillRequiresIndependentCheck(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"valid", "missing declaration", "empty evidence", "missing evidence", "foreign evidence source"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			api, repo, project, scope, _ := outcomeSubjectFixture(t)
			evidence := scope.Spec.Plan.Artifact
			switch scenario {
			case "missing evidence":
				evidence.Path = "absent-proof.txt"
			case "foreign evidence source":
				evidence.SourceUID = "foreign-project-uid"
			}
			noWork := &tidev1.StageNoWork{Reason: "Existing accepted work already provides the requested outcome", EvidenceRefs: []tidev1.StageArtifactRef{evidence}}
			switch scenario {
			case "missing declaration":
				noWork = nil
			case "empty evidence":
				noWork.EvidenceRefs = nil
			}
			manifest := &ChildManifest[TaskProposal]{ManifestVersion: 1, ChildMode: childModeTasks, Children: []ManifestChild[TaskProposal]{}}
			scope.Spec.Plan = scope.Spec.Plan.DeepCopy()
			scope.Spec.Plan.Revision = 2
			scope.Spec.Plan.NoWork = noWork
			policy := ResolvePolicy(PolicyLayer{Policy: project.Spec.StageDefaults}, PolicyLayer{Policy: scope.Spec.Policy})
			digest, err := ManifestPlanDigest(scope, manifest, policy)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := canonicalJSON(manifest)
			if err != nil {
				t.Fatal(err)
			}
			writer := PlannerArtifactWriter{Repository: repo, Project: project, Stage: scope, Revision: 2, ExecutionID: "fixture-no-work-revision-2", BaseCommit: project.Status.Git.BaseSHA, Policy: policy, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}
			commit, err := writer.commit(context.Background(), "An explicit no-work proposal", raw, nil, digest)
			if err != nil {
				t.Fatal(err)
			}
			scope.Spec.Plan.Digest = digest
			scope.Spec.Plan.Artifact = writer.artifactRef("plan.md", commit, []byte("An explicit no-work proposal"))
			scope.Spec.Plan.ChildrenManifest = writer.artifactRef("manifest.json", commit, raw)
			pending := scope.Status.PendingRevision.DeepCopy()
			pending.Key = tidev1.StageRevisionKey{Revision: 2, PlanDigest: digest}
			pending.Artifact, pending.Manifest = scope.Spec.Plan.Artifact, scope.Spec.Plan.ChildrenManifest
			pending.ManifestDigest = pending.Manifest.SHA256
			admitted := pending.DeepCopy()
			admitted.Seal, err = MaterializationSeal(projectScope(project), tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, pending.Key, manifest, nil)
			if err != nil {
				t.Fatal(err)
			}
			admitted.AdmittedAt = scope.Status.AdmittedRevision.AdmittedAt.DeepCopy()
			if err := api.Update(context.Background(), scope); err != nil {
				t.Fatal(err)
			}
			scope.Status.PendingRevision, scope.Status.AdmittedRevision = pending, admitted
			if err := api.Status().Update(context.Background(), scope); err != nil {
				t.Fatal(err)
			}
			before := scope.DeepCopy()
			subject, err := ReadOutcomeSubject(context.Background(), api, repo, scope)
			if scenario != "valid" {
				if err == nil || subject != nil {
					t.Fatalf("invalid empty outcome supplied independent input: %+v, %v", subject, err)
				}
				return
			}
			if err != nil || len(subject.Children) != 0 || subject.Scope.PriorPlan.NoWork == nil || len(subject.Evidence) != 1 || subject.Evidence[0].Artifact != evidence || len(subject.Evidence[0].Bytes) == 0 {
				t.Fatalf("explicit no-work input lost its exact evidence: %+v, %v", subject, err)
			}
			var observed tidev1.Stage
			if err := api.Get(context.Background(), client.ObjectKeyFromObject(scope), &observed); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, &observed) || meta.IsStatusConditionTrue(observed.Status.Conditions, "Ready") {
				t.Fatal("empty sealed input implicitly accepted the Stage")
			}
		})
	}
}

// A reviewed import maps prior Project artifacts into a new root's sealed
// context. Admission authorizes that context, so the outcome must carry it
// with verified bytes while acceptance evidence stays inside the subject.
func TestReadOutcomeSubjectCarriesAdmittedForeignContext(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"admitted import context", "foreign acceptance evidence", "unretained context"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			api, repo, project, scope, _ := outcomeSubjectFixture(t)
			proof := scope.Spec.Plan.Artifact
			imported := scope.Spec.Plan.Artifact
			imported.SourceUID = "imported-legacy-project-uid"
			switch scenario {
			case "foreign acceptance evidence":
				proof.SourceUID = "imported-legacy-project-uid"
			case "unretained context":
				imported.Path = "absent-context.txt"
			}
			manifest := &ChildManifest[TaskProposal]{ManifestVersion: 1, ChildMode: childModeTasks, Children: []ManifestChild[TaskProposal]{}}
			scope.Spec.ContextRefs = []tidev1.StageArtifactRef{imported}
			scope.Spec.Plan = scope.Spec.Plan.DeepCopy()
			scope.Spec.Plan.Revision = 2
			scope.Spec.Plan.NoWork = &tidev1.StageNoWork{Reason: "Existing accepted work already provides the requested outcome", EvidenceRefs: []tidev1.StageArtifactRef{proof}}
			policy := ResolvePolicy(PolicyLayer{Policy: project.Spec.StageDefaults}, PolicyLayer{Policy: scope.Spec.Policy})
			digest, err := ManifestPlanDigest(scope, manifest, policy)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := canonicalJSON(manifest)
			if err != nil {
				t.Fatal(err)
			}
			writer := PlannerArtifactWriter{Repository: repo, Project: project, Stage: scope, Revision: 2, ExecutionID: "fixture-import-context-revision-2", BaseCommit: project.Status.Git.BaseSHA, Policy: policy, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}
			commit, err := writer.commit(t.Context(), "An imported root with no further work", raw, nil, digest)
			if err != nil {
				t.Fatal(err)
			}
			scope.Spec.Plan.Digest = digest
			scope.Spec.Plan.Artifact = writer.artifactRef("plan.md", commit, []byte("An imported root with no further work"))
			scope.Spec.Plan.ChildrenManifest = writer.artifactRef("manifest.json", commit, raw)
			pending := scope.Status.PendingRevision.DeepCopy()
			pending.Key = tidev1.StageRevisionKey{Revision: 2, PlanDigest: digest}
			pending.Artifact, pending.Manifest = scope.Spec.Plan.Artifact, scope.Spec.Plan.ChildrenManifest
			pending.ManifestDigest = pending.Manifest.SHA256
			admitted := pending.DeepCopy()
			admitted.Seal, err = MaterializationSeal(projectScope(project), tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, pending.Key, manifest, nil)
			if err != nil {
				t.Fatal(err)
			}
			admitted.AdmittedAt = scope.Status.AdmittedRevision.AdmittedAt.DeepCopy()
			if err := api.Update(t.Context(), scope); err != nil {
				t.Fatal(err)
			}
			scope.Status.PendingRevision, scope.Status.AdmittedRevision = pending, admitted
			if err := api.Status().Update(t.Context(), scope); err != nil {
				t.Fatal(err)
			}
			subject, err := ReadOutcomeSubject(t.Context(), api, repo, scope)
			if scenario != "admitted import context" {
				if err == nil || subject != nil {
					t.Fatalf("%s supplied executable outcome input: %+v, %v", scenario, subject, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("admitted import context held the outcome: %v", err)
			}
			found := false
			for _, evidence := range subject.Evidence {
				found = found || evidence.Artifact == imported && len(evidence.Bytes) > 0
			}
			if !found || !reflect.DeepEqual(subject.Scope.ContextRefs, []tidev1.StageArtifactRef{imported}) {
				t.Fatalf("outcome input lost the admitted import context: %+v", subject.Evidence)
			}
			if err := validateOutcomeSubject(subject); err != nil {
				t.Fatalf("retained outcome subject rejected admitted import context: %v", err)
			}
		})
	}
}
