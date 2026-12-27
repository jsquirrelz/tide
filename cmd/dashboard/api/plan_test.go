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

package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-logr/logr/testr"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/planreview"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func planFixture(t *testing.T) (*PlanHandler, *tidev1.Project, *tidev1.Stage) {
	t.Helper()
	artifacts, project, stage, _ := stageArtifactFixture(t)
	return &PlanHandler{StageWorkspaceRoot: artifacts.StageWorkspaceRoot, Client: artifacts.Client, JobsReader: artifacts.JobsReader, Log: testr.New(t)}, project, stage
}

func getPlan(h *PlanHandler, target string) (int, planreview.Plan, string) {
	router := chi.NewRouter()
	router.Get("/projects/{name}/plan", h.Get)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))
	var view planreview.Plan
	var failure errorBody
	if w.Code == http.StatusOK {
		_ = json.Unmarshal(w.Body.Bytes(), &view)
	} else {
		_ = json.Unmarshal(w.Body.Bytes(), &failure)
	}
	return w.Code, view, failure.Error
}

func TestPlanServesTheRetainedRevision(t *testing.T) {
	h, project, stage := planFixture(t)
	base := "/projects/" + project.Name + "/plan?namespace=" + project.Namespace
	for _, target := range []string{base, base + "&stage=" + stage.Name, base + "&revision=1"} {
		code, view, failure := getPlan(h, target)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", target, code, failure)
		}
		if view.Stage.UID != string(stage.UID) || view.Project.UID != string(project.UID) || view.Revision != stage.Spec.Plan.Revision || view.Digest != stage.Spec.Plan.Digest || view.Generation != stage.Generation {
			t.Errorf("%s: another identity: %+v", target, view)
		}
		if len(view.Children) == 0 || view.Children[0].Prompt == "" || len(view.Children[0].Outputs) == 0 || len(view.Criteria) == 0 || view.Document == "" || view.State != planreview.StateAdmitted || view.Approve != "" {
			t.Errorf("%s: incomplete: %+v", target, view)
		}
	}
}

func TestPlanRefusesWhatItCannotShow(t *testing.T) {
	h, project, stage := planFixture(t)
	base := "/projects/" + project.Name + "/plan?namespace=" + project.Namespace
	for target, want := range map[string]struct {
		code int
		text string
	}{
		"/projects/" + project.Name + "/plan": {400, "namespace"},
		"/projects/none/plan?namespace=ns":    {404, "not found"},
		base + "&revision=x":                  {400, "positive number"},
		base + "&revision=0":                  {400, "positive number"},
		base + "&revision=9":                  {409, "retains no revision 9; it has 1"},
		base + "&stage=none":                  {404, "not found"},
	} {
		if code, _, failure := getPlan(h, target); code != want.code || !strings.Contains(failure, want.text) {
			t.Errorf("%s: %d %q, want %d %q", target, code, failure, want.code, want.text)
		}
	}
	empty := *h
	empty.StageWorkspaceRoot = t.TempDir()
	if code, _, failure := getPlan(&empty, base); code != 503 || !strings.Contains(failure, "retained work could not be opened") {
		t.Errorf("pruned workspace: %d %q", code, failure)
	}
	ctx := t.Context()
	other := stage.DeepCopy()
	other.Name, other.UID, other.ResourceVersion = "other", "other-uid", ""
	if err := h.Client.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	if code, _, failure := getPlan(h, base); code != 409 || !strings.Contains(failure, "name one: other, "+stage.Name) && !strings.Contains(failure, "name one: "+stage.Name+", other") {
		t.Errorf("two planned Stages: %d %q", code, failure)
	}
	// The one that needs a decision is the one to show.
	if err := h.Client.Get(ctx, client.ObjectKeyFromObject(stage), stage); err != nil {
		t.Fatal(err)
	}
	stage.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, Reason: "ApprovalRequired", ObservedGeneration: stage.Generation, LastTransitionTime: metav1.Now()}}
	if err := h.Client.Status().Update(ctx, stage); err != nil {
		t.Fatal(err)
	}
	if code, view, failure := getPlan(h, base); code != 200 || view.Stage.Name != stage.Name {
		t.Errorf("waiting Stage: %d %q %q", code, view.Stage.Name, failure)
	}
	foreign := stage.DeepCopy()
	foreign.Name, foreign.UID, foreign.ResourceVersion = "foreign", "foreign-uid", ""
	foreign.Spec.ProjectRef.UID = "another-project"
	if err := h.Client.Create(ctx, foreign); err != nil {
		t.Fatal(err)
	}
	if code, _, failure := getPlan(h, base+"&stage=foreign"); code != 409 || !strings.Contains(failure, "another Project") {
		t.Errorf("Stage of another Project: %d %q", code, failure)
	}
}

// The view compares an undecided plan with the accepted work it depends on now.
func TestPlanSaysWhenItWasOvertaken(t *testing.T) {
	h, project, stage := planFixture(t)
	ctx := t.Context()
	target := "/projects/" + project.Name + "/plan?namespace=" + project.Namespace + "&stage=" + stage.Name
	_, admitted, _ := getPlan(h, target)
	if err := h.Client.Get(ctx, client.ObjectKeyFromObject(stage), stage); err != nil {
		t.Fatal(err)
	}
	sealed := stage.Status.AdmittedRevision.DeepCopy()
	pending := sealed.DeepCopy()
	pending.Seal, pending.AdmittedAt = "", nil
	stage.Status.PendingRevision, stage.Status.AdmittedRevision = pending, nil
	stage.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: string(project.UID), StageUID: string(stage.UID), Key: pending.Key, ArtifactHash: pending.Artifact.SHA256, EffectivePolicyDigest: pending.EffectivePolicyDigest, ApprovedAt: metav1.Now(), Actor: "reviewer"}
	if err := h.Client.Status().Update(ctx, stage); err != nil {
		t.Fatal(err)
	}
	code, view, failure := getPlan(h, target)
	if code != 200 || view.State != planreview.StateApproved || len(view.Warnings) != len(admitted.Warnings) {
		t.Fatalf("current plan: %d %s %q %+v", code, failure, view.State, view.Warnings)
	}
	// The fixture retains no planner run, so this comparison is asked directly.
	ancestry, err := stageadmission.ReadAncestry(ctx, h.Client, stage)
	if err != nil {
		t.Fatal(err)
	}
	repo, closeRepo, err := openStageArtifactRepository(h.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		t.Fatal(err)
	}
	defer closeRepo()
	for read, warnings := range map[string]int{project.Status.Git.BaseSHA: 0, stage.Spec.Plan.Artifact.Commit: 1, "": 0} {
		planned := planreview.Plan{ReadCommit: read}
		if err := checkPlannedWork(ctx, h.Client, repo, ancestry, &planned); err != nil || len(planned.Warnings) != warnings {
			t.Errorf("planner that read %q: %v %+v", read, err, planned.Warnings)
		}
	}
	producer := stage.DeepCopy()
	producer.Name, producer.UID, producer.ResourceVersion = "producer", "producer-uid", ""
	producer.Spec.Plan.Revision = 2
	producer.Status.Superseded = []tidev1.SupersededStageRevision{{Request: tidev1.StageRescope{From: sealed.Key, ToRevision: 2}, Admission: *sealed}}
	status := producer.Status.DeepCopy()
	if err := h.Client.Create(ctx, producer); err != nil {
		t.Fatal(err)
	}
	producer.Status = *status
	if err := h.Client.Status().Update(ctx, producer); err != nil {
		t.Fatal(err)
	}
	stage.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: "Stage", Name: "producer", UID: "producer-uid"}, Revision: 1, Evidence: "accepted"}}
	if err := h.Client.Update(ctx, stage); err != nil {
		t.Fatal(err)
	}
	if code, view, failure = getPlan(h, target); code != 200 || view.State != planreview.StateOutdated || view.Warnings[0].Kind != planreview.WarningOutdated || view.Approve != "" {
		t.Fatalf("outdated: %d %s %q %+v", code, failure, view.State, view.Warnings)
	}
}

// A reviewer must not see the text of one revision with the identity of the next.
func TestPlanRefusesAStageThatMoved(t *testing.T) {
	h, project, stage := planFixture(t)
	reads := 0
	watching := h.Client.(stageArtifactFixtureClient).Client.(client.WithWatch)
	h.JobsReader = interceptor.NewClient(watching, interceptor.Funcs{Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		err := c.Get(ctx, key, obj, opts...)
		if scope, ok := obj.(*tidev1.Stage); ok && key.Name == stage.Name && err == nil {
			if reads++; reads > 2 {
				scope.Generation++
			}
		}
		return err
	}})
	target := "/projects/" + project.Name + "/plan?namespace=" + project.Namespace + "&stage=" + stage.Name
	if code, _, failure := getPlan(h, target); code != 409 || !strings.Contains(failure, "changed") {
		t.Errorf("after %d reads: %d %q", reads, code, failure)
	}
	h.JobsReader = interceptor.NewClient(watching, interceptor.Funcs{List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
		return errors.New("API down")
	}})
	if code, _, failure := getPlan(h, "/projects/"+project.Name+"/plan?namespace="+project.Namespace); code != 503 || strings.Contains(failure, "API down") {
		t.Errorf("failed list: %d %q", code, failure)
	}
}

// commitFiles commits files at the root of a tree on top of parent.
func commitFiles(t *testing.T, repo *gogit.Repository, parent string, files map[string][]byte) string {
	t.Helper()
	store := func(value interface {
		Encode(plumbing.EncodedObject) error
	}) plumbing.Hash {
		encoded := repo.Storer.NewEncodedObject()
		if err := value.Encode(encoded); err != nil {
			t.Fatal(err)
		}
		hash, err := repo.Storer.SetEncodedObject(encoded)
		if err != nil {
			t.Fatal(err)
		}
		return hash
	}
	tree := &object.Tree{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		blob := &plumbing.MemoryObject{}
		blob.SetType(plumbing.BlobObject)
		_, _ = blob.Write(files[name])
		hash, err := repo.Storer.SetEncodedObject(blob)
		if err != nil {
			t.Fatal(err)
		}
		tree.Entries = append(tree.Entries, object.TreeEntry{Name: name, Mode: filemode.Regular, Hash: hash})
	}
	author := object.Signature{Name: "Fixture", Email: "fixture@example.invalid", When: time.Unix(1000, 0).UTC()}
	commit := &object.Commit{Author: author, Committer: author, TreeHash: store(tree), Message: "fixture files"}
	if parent != "" {
		commit.ParentHashes = []plumbing.Hash{plumbing.NewHash(parent)}
	}
	return store(commit).String()
}

// supplyReplacement gives the Stage what a rescope leaves when its replacement
// waits for approval: a reviewed plan whose files the Project wrote, the record of
// the admitted revision that it replaces, and that revision's approval. larger
// replaces the plan's short texts: plan.md, store.md, sender.md and context.
func supplyReplacement(t *testing.T, h *PlanHandler, project *tidev1.Project, stage *tidev1.Stage, larger map[string][]byte) {
	t.Helper()
	ctx := t.Context()
	repo, err := gogit.PlainOpen(filepath.Join(h.StageWorkspaceRoot, string(project.UID), "workspace", "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	project.Spec.StageDefaults.Approval.Mode = new("required")
	if err := h.Client.Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	encode := func(value any) []byte {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	manifest := &stageadmission.ChildManifest[stageadmission.TaskProposal]{ManifestVersion: 1, ChildMode: "tasks", Children: []stageadmission.ManifestChild[stageadmission.TaskProposal]{
		{ChildKey: "store", Spec: &stageadmission.TaskProposal{PromptPath: "store.md", SharedContext: string(larger["context"]), FilesTouched: []string{"store.txt"}, DeclaredOutputPaths: []string{"store.txt"}}},
		{ChildKey: "sender", Spec: &stageadmission.TaskProposal{PromptPath: "sender.md", FilesTouched: []string{"sender.txt"}, DeclaredOutputPaths: []string{"sender.txt"}, ExecutionDependencies: []stageadmission.ProposalPrerequisite{{ChildKey: "store", Evidence: "accepted"}}}},
	}}
	files := map[string][]byte{"plan.md": []byte("# Correct the store and the sender"), "children.json": encode(manifest), "store.md": []byte("Correct the store."), "sender.md": []byte("Correct the sender.")}
	for name, content := range larger {
		if files[name] != nil {
			files[name] = content
		}
	}
	planned := commitFiles(t, repo, project.Status.Git.BaseSHA, files)
	supplied := func(commit, path string, data []byte) tidev1.StageArtifactRef {
		return tidev1.StageArtifactRef{Path: path, Commit: commit, SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), SourceUID: string(project.UID)}
	}
	replaced := *stage.Status.AdmittedRevision
	goal := "Correct the accepted work."
	plan := &tidev1.StagePlanBinding{Revision: 2, ChildMode: "tasks", Artifact: supplied(planned, "plan.md", files["plan.md"]), ChildrenManifest: supplied(planned, "children.json", files["children.json"]),
		Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "store-keeps-entries", Description: "The store keeps its entries"}, {ID: "sender-asks-first", Description: "The sender asks before it sends"}}}
	policy := stageadmission.ResolvePolicy(stageadmission.PolicyLayer{Policy: project.Spec.StageDefaults})
	if plan.Digest, err = stageadmission.ManifestPlanDigest(&tidev1.Stage{Spec: tidev1.StageSpec{Goal: goal, Plan: plan}}, manifest, policy); err != nil {
		t.Fatal(err)
	}
	policyDigest, err := stageadmission.PolicyDigest(policy)
	if err != nil {
		t.Fatal(err)
	}
	review := encode(stageadmission.StageProposal{Title: "Correction", Goal: goal, Plan: plan})
	proposed := commitFiles(t, repo, planned, map[string][]byte{"review.json": review})
	if err := repo.Storer.SetReference(plumbing.NewHashReference(pkggit.RescopeProposalReference(string(project.UID), proposed), plumbing.NewHash(proposed))); err != nil {
		t.Fatal(err)
	}
	request := tidev1.StageRescope{RequestID: "correct-it", From: replaced.Key, ToRevision: 2, Mode: "drain", Reason: "two faults", RequestedAt: metav1.NewTime(time.Unix(2000, 0)), Replacement: supplied(proposed, "review.json", review)}
	stage.Spec.Title, stage.Spec.Goal, stage.Spec.Plan, stage.Spec.Rescope = "Correction", goal, plan, &request
	if err := h.Client.Update(ctx, stage); err != nil {
		t.Fatal(err)
	}
	stage.Status.Superseded = []tidev1.SupersededStageRevision{{Request: request, Admission: replaced}}
	stage.Status.Rescope = &tidev1.StageRescopeStatus{RequestID: request.RequestID, From: request.From, ToRevision: 2, State: "Planning"}
	stage.Status.Approval = &tidev1.StageApprovalRecord{ProjectUID: string(project.UID), StageUID: string(stage.UID), Key: replaced.Key, ArtifactHash: replaced.Artifact.SHA256, EffectivePolicyDigest: replaced.EffectivePolicyDigest, ApprovedAt: metav1.NewTime(time.Unix(1500, 0)), Actor: "reviewer"}
	stage.Status.AdmittedRevision = nil
	stage.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 2, PlanDigest: plan.Digest}, Artifact: plan.Artifact, Manifest: plan.ChildrenManifest, ManifestDigest: plan.ChildrenManifest.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: "tasks"}
	if err := h.Client.Status().Update(ctx, stage); err != nil {
		t.Fatal(err)
	}
}

// An operator supplied this plan, so the Project owns its files and no planner run
// wrote it. The reviewer needs all of it, and reading decides nothing.
func TestPlanServesASuppliedReplacement(t *testing.T) {
	h, project, stage := planFixture(t)
	supplyReplacement(t, h, project, stage, nil)
	ctx := t.Context()
	read := func() *tidev1.Stage {
		var scope tidev1.Stage
		if err := h.Client.Get(ctx, client.ObjectKeyFromObject(stage), &scope); err != nil {
			t.Fatal(err)
		}
		return &scope
	}
	before := read()
	target := "/projects/" + project.Name + "/plan?namespace=" + project.Namespace
	for _, target := range []string{target, target + "&stage=" + stage.Name + "&revision=2"} {
		code, view, failure := getPlan(h, target)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", target, code, failure)
		}
		if view.Revision != 2 || view.Digest != stage.Spec.Plan.Digest || view.Author != "supplied" || view.ReadCommit != "" || view.Goal != stage.Spec.Goal || view.Document != "# Correct the store and the sender" {
			t.Errorf("another plan: %+v", view)
		}
		// The approval on record is of the revision that this one replaces.
		if view.State != planreview.StateWaiting || !strings.Contains(view.Approve, "--revision 2 --digest "+stage.Spec.Plan.Digest) {
			t.Errorf("state %q, command %q", view.State, view.Approve)
		}
		if len(view.Criteria) != 2 || view.Criteria[1].ID != "sender-asks-first" || len(view.Warnings) != 0 {
			t.Errorf("criteria %+v, warnings %+v", view.Criteria, view.Warnings)
		}
		if len(view.Children) != 2 || view.Children[0].Prompt != "Correct the store." || view.Children[1].Prompt != "Correct the sender." || !slices.Equal(view.Children[1].WaitsFor, []string{"store"}) {
			t.Fatalf("Tasks: %+v", view.Children)
		}
		for _, child := range view.Children {
			if !child.ChecksInherited || len(view.ProjectChecks) == 0 || !slices.Equal(child.Checks, view.ProjectChecks) {
				t.Errorf("%s: checks %q, the Project's are %q", child.Key, child.Checks, view.ProjectChecks)
			}
		}
	}
	if after := read(); !reflect.DeepEqual(before, after) {
		t.Errorf("reading the plan changed the Stage: %+v", after)
	}
}

// writePlannerPlan gives the Stage a plan with these texts that its planner wrote.
func writePlannerPlan(t *testing.T, h *PlanHandler, project *tidev1.Project, stage *tidev1.Stage, larger map[string][]byte) {
	t.Helper()
	repo, err := gogit.PlainOpen(filepath.Join(h.StageWorkspaceRoot, string(project.UID), "workspace", "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	manifest := &stageadmission.ChildManifest[stageadmission.TaskProposal]{ManifestVersion: 1, ChildMode: "tasks", Children: []stageadmission.ManifestChild[stageadmission.TaskProposal]{
		{ChildKey: "store", Spec: &stageadmission.TaskProposal{PromptPath: "store.md", SharedContext: string(larger["context"]), FilesTouched: []string{"store.txt"}, DeclaredOutputPaths: []string{"store.txt"}}},
		{ChildKey: "sender", Spec: &stageadmission.TaskProposal{PromptPath: "sender.md", FilesTouched: []string{"sender.txt"}, DeclaredOutputPaths: []string{"sender.txt"}, ExecutionDependencies: []stageadmission.ProposalPrerequisite{{ChildKey: "store", Evidence: "accepted"}}}},
	}}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"plan.md": larger["plan.md"], "children.json": raw, "store.md": larger["store.md"], "sender.md": larger["sender.md"]}
	commit := commitFiles(t, repo, project.Status.Git.BaseSHA, files)
	if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/tide/stage-proposals/fixture/larger", plumbing.NewHash(commit))); err != nil {
		t.Fatal(err)
	}
	written := func(path string) tidev1.StageArtifactRef {
		return tidev1.StageArtifactRef{Path: path, Commit: commit, SHA256: fmt.Sprintf("%x", sha256.Sum256(files[path])), SourceUID: string(stage.UID), ExecutionID: stage.Status.PlannerExecution.ID}
	}
	plan := stage.Spec.Plan
	plan.Artifact, plan.ChildrenManifest = written("plan.md"), written("children.json")
	policy := stageadmission.ResolvePolicy(stageadmission.PolicyLayer{Policy: project.Spec.StageDefaults})
	if plan.Digest, err = stageadmission.ManifestPlanDigest(stage, manifest, policy); err != nil {
		t.Fatal(err)
	}
	if err := h.Client.Update(t.Context(), stage); err != nil {
		t.Fatal(err)
	}
}

// Whoever wrote the plan and however Git stores it, its reviewer reads all of it.
func TestPlanServesLargeTextsFromLooseAndPackedObjects(t *testing.T) {
	for author, write := range map[string]func(*testing.T, *PlanHandler, *tidev1.Project, *tidev1.Stage, map[string][]byte){"supplied": supplyReplacement, "planner": writePlannerPlan} {
		for _, size := range []int{16384, 16385, 43314, 65536} {
			t.Run(fmt.Sprintf("%s/%d", author, size), func(t *testing.T) {
				h, project, stage := planFixture(t)
				texts := map[string][]byte{"plan.md": sizedText("plan", size), "store.md": sizedText("store", size), "sender.md": sizedText("sender", size), "context": sizedText("context", 20000)}
				write(t, h, project, stage, texts)
				state := func() (tidev1.Project, tidev1.Stage) {
					t.Helper()
					var owner tidev1.Project
					var scope tidev1.Stage
					if err := errors.Join(h.Client.Get(t.Context(), client.ObjectKeyFromObject(project), &owner), h.Client.Get(t.Context(), client.ObjectKeyFromObject(stage), &scope)); err != nil {
						t.Fatal(err)
					}
					return owner, scope
				}
				projectBefore, stageBefore := state()
				target := "/projects/" + project.Name + "/plan?namespace=" + project.Namespace + "&stage=" + stage.Name
				read := func(stored string) planreview.Plan {
					t.Helper()
					code, view, failure := getPlan(h, target)
					if code != http.StatusOK {
						t.Fatalf("%s: %d %s", stored, code, failure)
					}
					if view.Digest != stage.Spec.Plan.Digest || view.Revision != stage.Spec.Plan.Revision || view.Document != string(texts["plan.md"]) || len(view.Children) != 2 {
						t.Fatalf("%s: another plan: revision %d, %d bytes of text, %d Tasks", stored, view.Revision, len(view.Document), len(view.Children))
					}
					for n, name := range []string{"store.md", "sender.md"} {
						if view.Children[n].Prompt != string(texts[name]) {
							t.Errorf("%s: %s has %d of %d bytes", stored, name, len(view.Children[n].Prompt), size)
						}
					}
					return view
				}
				loose := read("loose")
				packRepository(t, filepath.Join(h.StageWorkspaceRoot, string(project.UID), "workspace", "repo.git"),
					plumbing.ComputeHash(plumbing.BlobObject, texts["plan.md"]), plumbing.ComputeHash(plumbing.BlobObject, texts["store.md"]), plumbing.ComputeHash(plumbing.BlobObject, texts["sender.md"]))
				packed := read("packed")
				if !reflect.DeepEqual(loose, packed) {
					t.Error("the packed plan reads differently")
				}
				// The full view prints both prompts whole, the standard one neither.
				full, standard := packed.Text(true), packed.Text(false)
				for _, name := range []string{"store.md", "sender.md"} {
					for line := range strings.Lines(string(texts[name])) {
						if line = strings.TrimSpace(line); !strings.Contains(full, line) {
							t.Fatalf("the full view lost %q of %s", line, name)
						}
					}
					if first, _, _ := strings.Cut(string(texts[name]), "\n"); strings.Contains(standard, first) {
						t.Errorf("the standard view prints %s", name)
					}
				}
				if projectAfter, stageAfter := state(); !reflect.DeepEqual(projectBefore, projectAfter) || !reflect.DeepEqual(stageBefore, stageAfter) {
					t.Error("reading the plan changed the Project or the Stage")
				}
			})
		}
	}
}
