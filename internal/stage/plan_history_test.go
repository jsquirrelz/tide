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
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// revisedPlan retains two planner revisions of one Stage the way the controller
// does: the second answers a request to change the first. The Stage carries the
// second.
func revisedPlan(t *testing.T) (PlannerIntentWriter, *Ancestry) {
	t.Helper()
	ctx := t.Context()
	w, status, scope, input, _ := plannerInputFixture(t)
	config, err := w.Repository.Config()
	if err != nil {
		t.Fatal(err)
	}
	config.Core.IsBare = true
	if err := w.Repository.SetConfig(config); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: scope.Spec.ProjectRef.Name, Namespace: scope.Namespace, UID: types.UID(scope.Spec.ProjectRef.UID), ResourceVersion: "1"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}, Status: rootArtifactProject(input.BaseCommit).Status}
	scope.Finalizers = []string{"tideproject.k8s/stage-accounting"}
	if err := status.client.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	for revision, document := range []string{"# Plan\n\nFirst.", "# Plan (revision 1)\n\nSecond."} {
		revision := int64(revision + 1)
		if revision == 2 {
			request := &tidev1.StagePlanChanges{Target: tidev1.StageRevisionKey{Revision: 1, PlanDigest: scope.Spec.Plan.Digest}, Feedback: "say it twice", Actor: "reviewer", RequestedAt: metav1.NewTime(time.Unix(1500, 0).UTC())}
			scope.Spec.PlanChanges = request
			changes, err := NewPlannerChanges(ctx, w.Repository, scope)
			if err != nil {
				t.Fatal(err)
			}
			input.Version, input.TargetRevision, input.Changes, input.Scope.PriorPlan = 2, 2, changes, scope.Spec.Plan.DeepCopy()
		}
		scope, err = w.Ensure(ctx, scope, input, int32(revision), metav1.NewTime(time.Unix(1000*revision, 0)))
		if err != nil {
			t.Fatal(err)
		}
		e := scope.Status.PlannerExecution
		e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
		e.DispatchStartedAt, e.JobUID = &e.RequestedAt, "synthetic-planner-job"
		out := plannerEnvelopeFixture(t)
		var proposal map[string]any
		if err := json.Unmarshal(out.StageProposal, &proposal); err != nil {
			t.Fatal(err)
		}
		proposal["planningMarkdown"] = document
		if out.StageProposal, err = json.Marshal(proposal); err != nil {
			t.Fatal(err)
		}
		out.TaskUID, out.LoopRunID, out.AttemptID, out.CompletedAt = string(scope.UID), string(scope.UID), e.ID, time.Unix(1000*revision+2, 0)
		ref, err := (PlannerOutputWriter{Repository: w.Repository, Stage: scope, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
		if err != nil {
			t.Fatal(err)
		}
		e.State, e.Output, e.FinishedAt, e.Settled, e.SettledCostCents = plannerCompleted, ref, &metav1.Time{Time: out.CompletedAt}, true, new(out.Usage.EstimatedCostCents)
		if err := status.client.Status().Update(ctx, scope); err != nil {
			t.Fatal(err)
		}
		if _, err := (PlannerSettlementWriter{Reader: status.client, Repository: w.Repository, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, Check: func(context.Context, *tidev1.Stage) error { return nil }}).Persist(ctx, scope); err != nil {
			t.Fatal(err)
		}
		plan, err := PlannerArtifactWriter{Repository: w.Repository, Project: project, Stage: scope, Revision: revision, ExecutionID: e.ID, BaseCommit: input.BaseCommit, Policy: input.Policy, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail,
			CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}.Persist(ctx, out)
		if err != nil {
			t.Fatal(err)
		}
		scope.Spec.Plan = plan
		if err := status.client.Update(ctx, scope); err != nil {
			t.Fatal(err)
		}
		if err := status.client.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
			t.Fatal(err)
		}
	}
	return w, &Ancestry{Project: project, Stages: []*tidev1.Stage{scope}}
}

// suppliedReplacement supplies revision 3 of revisedPlan's Stage the way a rescope
// does. The Project wrote the plan's two Tasks and the proposal that names it.
// change, if any, edits the plan before the proposal is written and reviewed.
func suppliedReplacement(t *testing.T, change func(*tidev1.StagePlanBinding)) (*gogit.Repository, *Ancestry) {
	t.Helper()
	w, chain := revisedPlan(t)
	project, scope, repo := chain.Project, chain.Stages[0], w.Repository
	setReference(t, repo, plumbing.NewHashReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), plumbing.NewHash(project.Status.Git.BaseSHA)))
	encode := func(value any) []byte {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	files := map[string][]byte{"plan.md": []byte("# Correction"), "store.md": []byte("Correct the store."), "sender.md": []byte("Correct the sender."),
		"children.json": encode(ChildManifest[TaskProposal]{ManifestVersion: 1, ChildMode: childModeTasks, Children: []ManifestChild[TaskProposal]{
			{ChildKey: "store", Spec: &TaskProposal{PromptPath: "store.md", FilesTouched: []string{"store.txt"}, DeclaredOutputPaths: []string{"store.txt"}}},
			{ChildKey: "sender", Spec: &TaskProposal{PromptPath: "sender.md", FilesTouched: []string{"sender.txt"}, DeclaredOutputPaths: []string{"sender.txt"}}},
		}})}
	supplied := func(commit, path string, raw []byte) tidev1.StageArtifactRef {
		return tidev1.StageArtifactRef{Path: path, Commit: commit, SHA256: plannerInputDigest(raw), SourceUID: string(project.UID)}
	}
	commit := commitSyntheticFiles(t, repo, project.Status.Git.BaseSHA, files)
	plan := &tidev1.StagePlanBinding{Revision: 3, Digest: strings.Repeat("c", 64), ChildMode: childModeTasks, Artifact: supplied(commit, "plan.md", files["plan.md"]), ChildrenManifest: supplied(commit, "children.json", files["children.json"]),
		Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "corrected", Description: "Both faults are gone"}}}
	if change != nil {
		change(plan)
	}
	review := encode(StageProposal{Title: "Correction", Goal: "Correct both faults", Plan: plan})
	reviewed := commitSyntheticFiles(t, repo, commit, map[string][]byte{"review.json": review})
	setReference(t, repo, plumbing.NewHashReference(pkggit.RescopeProposalReference(string(project.UID), reviewed), plumbing.NewHash(reviewed)))
	from := tidev1.StageRevisionKey{Revision: 2, PlanDigest: scope.Spec.Plan.Digest}
	request := tidev1.StageRescope{RequestID: "correct", From: from, ToRevision: 3, Mode: "drain", Reason: "two faults", RequestedAt: metav1.NewTime(time.Unix(3000, 0)), Replacement: supplied(reviewed, "review.json", review)}
	scope.Status.Superseded = []tidev1.SupersededStageRevision{{Request: request, Admission: tidev1.StageAdmissionRecord{Key: from}}}
	scope.Spec.Rescope, scope.Spec.Plan = &request, plan
	return repo, chain
}

func TestPlanHistoryReadsEveryRetainedRevision(t *testing.T) {
	t.Parallel()
	w, chain := revisedPlan(t)
	scope := chain.Stages[0]
	plans, err := PlanBindings(t.Context(), w.Repository, scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 2 || plans[0].Revision != 1 || plans[1].Digest != scope.Spec.Plan.Digest {
		t.Fatalf("history is not both revisions, oldest first: %+v", plans)
	}
	for n, want := range []string{"First.", "Second."} {
		got, err := ReadPlanRevision(t.Context(), w.Repository, chain, plans[n])
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got.Document, want) || got.Tasks == nil || got.Stages != nil || got.Prompts["work"] != "Produce out.txt and verify its contents" {
			t.Fatalf("revision %d lost its document, Task or prompt: %+v", n+1, got)
		}
		if got.Planner == nil || got.Planner.Input.TargetRevision != int64(n+1) || len(got.Planner.Output.PlanQuestions) != 1 || (got.Planner.Input.Changes != nil) != (n == 1) {
			t.Fatalf("revision %d lost the planner run that wrote it", n+1)
		}
	}
}

func TestPlanHistoryIsBounded(t *testing.T) {
	t.Parallel()
	w, chain := revisedPlan(t)
	plans, err := planBindings(t.Context(), w.Repository, chain.Stages[0], 1)
	if err != nil || len(plans) != 1 || plans[0].Revision != 2 {
		t.Fatalf("a long history must end at its newest revisions: %+v %v", plans, err)
	}
}

// An operator's replacement has no planner run, so nothing before it is listed.
func TestPlanHistoryReadsASuppliedReplacement(t *testing.T) {
	t.Parallel()
	repo, chain := suppliedReplacement(t, nil)
	scope := chain.Stages[0]
	before := scope.DeepCopy()
	plans, err := PlanBindings(t.Context(), repo, scope)
	if err != nil || len(plans) != 1 || plans[0].Revision != 3 {
		t.Fatalf("supplied plan: %+v %v", plans, err)
	}
	got, err := ReadPlanRevision(t.Context(), repo, chain, plans[0])
	if err != nil {
		t.Fatal(err)
	}
	if got.Document != "# Correction" || got.Tasks == nil || len(got.Tasks.Children) != 2 || got.Prompts["store"] != "Correct the store." || got.Prompts["sender"] != "Correct the sender." || got.Planner != nil || got.PlannerLost {
		t.Fatalf("incomplete: %+v", got)
	}
	// A later rescope that has not replaced it yet does not hide it.
	next := *scope.Spec.Rescope
	next.RequestID, next.From.Revision, next.ToRevision = "again", 3, 4
	scope.Spec.Rescope = &next
	scope.Status.Superseded = append(scope.Status.Superseded, tidev1.SupersededStageRevision{Request: next})
	if _, err := ReadPlanRevision(t.Context(), repo, chain, plans[0]); err != nil {
		t.Fatalf("while its own replacement is on the way: %v", err)
	}
	scope.Spec.Rescope, scope.Status.Superseded = before.Spec.Rescope, before.Status.Superseded
	if !reflect.DeepEqual(before, scope) {
		t.Fatal("reading a plan changed its Stage")
	}
}

func TestPlanRevisionReadsFailClosed(t *testing.T) {
	t.Parallel()
	const stage, project, run = "root-uid", "project-uid", "tide-stage-plan-other"
	w, chain := revisedPlan(t)
	if string(chain.Stages[0].UID) != stage || string(chain.Project.UID) != project {
		t.Fatalf("fixture identities changed: %s %s", chain.Stages[0].UID, chain.Project.UID)
	}
	shared := map[string]func(*tidev1.StagePlanBinding){
		"both files of a stranger": func(p *tidev1.StagePlanBinding) {
			p.Artifact.SourceUID, p.ChildrenManifest.SourceUID = "other", "other"
		},
		"document of a stranger":    func(p *tidev1.StagePlanBinding) { p.Artifact.SourceUID = "other" },
		"manifest of a stranger":    func(p *tidev1.StagePlanBinding) { p.ChildrenManifest.SourceUID = "other" },
		"document of another run":   func(p *tidev1.StagePlanBinding) { p.Artifact.ExecutionID = run },
		"manifest of another run":   func(p *tidev1.StagePlanBinding) { p.ChildrenManifest.ExecutionID = run },
		"changed document":          func(p *tidev1.StagePlanBinding) { p.Artifact.SHA256 = strings.Repeat("0", 64) },
		"changed manifest":          func(p *tidev1.StagePlanBinding) { p.ChildrenManifest.SHA256 = strings.Repeat("0", 64) },
		"mode of the other content": func(p *tidev1.StagePlanBinding) { p.ChildMode = childModeStages },
	}
	// The same bytes in another commit are not the plan that was reviewed.
	split := func(repo *gogit.Repository) func(*tidev1.StagePlanBinding) {
		return func(p *tidev1.StagePlanBinding) {
			p.ChildrenManifest.Commit = copyCommit(t, repo, p.ChildrenManifest.Commit).String()
		}
	}
	refused := func(t *testing.T, repo *gogit.Repository, chain *Ancestry, plan tidev1.StagePlanBinding) {
		t.Helper()
		if got, err := ReadPlanRevision(t.Context(), repo, chain, plan); err == nil || got != nil {
			t.Errorf("read %+v", got)
		}
	}
	planned := maps.Clone(shared)
	planned["files of two commits"] = split(w.Repository)
	planned["both files of the Project"] = func(p *tidev1.StagePlanBinding) {
		p.Artifact.SourceUID, p.ChildrenManifest.SourceUID = project, project
	}
	planned["document of the Project"] = func(p *tidev1.StagePlanBinding) { p.Artifact.SourceUID = project }
	planned["manifest of the Project"] = func(p *tidev1.StagePlanBinding) { p.ChildrenManifest.SourceUID = project }
	planned["document without its run"] = func(p *tidev1.StagePlanBinding) { p.Artifact.ExecutionID = "" }
	planned["manifest without its run"] = func(p *tidev1.StagePlanBinding) { p.ChildrenManifest.ExecutionID = "" }
	planned["passed off as supplied"] = func(p *tidev1.StagePlanBinding) {
		for _, ref := range []*tidev1.StageArtifactRef{&p.Artifact, &p.ChildrenManifest} {
			ref.SourceUID, ref.ExecutionID = project, ""
		}
	}
	for name, change := range planned {
		t.Run("planned/"+name, func(t *testing.T) {
			plan := *chain.Stages[0].Spec.Plan.DeepCopy()
			change(&plan)
			refused(t, w.Repository, chain, plan)
		})
	}
	supplied := maps.Clone(shared)
	supplied["both files of the Stage"] = func(p *tidev1.StagePlanBinding) { p.Artifact.SourceUID, p.ChildrenManifest.SourceUID = stage, stage }
	supplied["document of the Stage"] = func(p *tidev1.StagePlanBinding) { p.Artifact.SourceUID = stage }
	supplied["manifest of the Stage"] = func(p *tidev1.StagePlanBinding) { p.ChildrenManifest.SourceUID = stage }
	supplied["both files of a run"] = func(p *tidev1.StagePlanBinding) { p.Artifact.ExecutionID, p.ChildrenManifest.ExecutionID = run, run }
	for name, change := range supplied {
		// The reviewed proposal does not make a wrong binding right.
		t.Run("reviewed/"+name, func(t *testing.T) {
			t.Parallel()
			repo, chain := suppliedReplacement(t, change)
			refused(t, repo, chain, *chain.Stages[0].Spec.Plan)
		})
	}
	repo, replaced := suppliedReplacement(t, nil)
	supplied["files of two commits"] = split(repo)
	supplied["criteria nobody reviewed"] = func(p *tidev1.StagePlanBinding) { p.Acceptance[0].Description = "Anything goes" }
	for name, change := range supplied {
		t.Run("supplied/"+name, func(t *testing.T) {
			plan := *replaced.Stages[0].Spec.Plan.DeepCopy()
			change(&plan)
			refused(t, repo, replaced, plan)
		})
	}
	for name, change := range map[string]func(*tidev1.Stage){
		"no rescope on record":        func(s *tidev1.Stage) { s.Status.Superseded = nil },
		"rescope to another revision": func(s *tidev1.Stage) { s.Status.Superseded[0].Request.ToRevision = 4 },
		"proposal of another Project": func(s *tidev1.Stage) { s.Status.Superseded[0].Request.Replacement.SourceUID = "other" },
		"proposal that nobody retains": func(s *tidev1.Stage) {
			ref := &s.Status.Superseded[0].Request.Replacement
			ref.Commit = copyCommit(t, repo, ref.Commit, plumbing.NewHash(s.Spec.Plan.Artifact.Commit)).String()
		},
	} {
		t.Run("unauthorized/"+name, func(t *testing.T) {
			scope := replaced.Stages[0].DeepCopy()
			change(scope)
			refused(t, repo, &Ancestry{Project: replaced.Project, Stages: []*tidev1.Stage{scope}}, *scope.Spec.Plan)
		})
	}
	// A plan stays readable without the run that wrote it, and says so.
	lost := &Ancestry{Project: chain.Project, Stages: []*tidev1.Stage{chain.Stages[0].DeepCopy()}}
	plan := lost.Stages[0].Spec.Plan
	plan.Artifact.ExecutionID, plan.ChildrenManifest.ExecutionID = "tide-stage-plan-unknown", "tide-stage-plan-unknown"
	if plans, err := PlanBindings(t.Context(), w.Repository, lost.Stages[0]); err != nil || len(plans) != 1 {
		t.Fatalf("plan without its run: %+v %v", plans, err)
	}
	if got, err := ReadPlanRevision(t.Context(), w.Repository, lost, *plan); err != nil || got.Planner != nil || !got.PlannerLost {
		t.Fatalf("plan without its run: %+v %v", got, err)
	}
}

// A Stage can also arrive with its first plan, in the manifest that was admitted
// with its parent.
func TestPlanRevisionReadsAnInitialSuppliedPlan(t *testing.T) {
	t.Parallel()
	repo, chain := suppliedReplacement(t, func(p *tidev1.StagePlanBinding) { p.Revision = 1 })
	project, scope := chain.Project, chain.Stages[0]
	plannedFrom := project.Status.Git.BaseSHA
	scope.Spec.Rescope, scope.Status = nil, tidev1.StageStatus{}
	raw, err := json.Marshal(ChildManifest[StageProposal]{ManifestVersion: 1, ChildMode: childModeStages, Children: []ManifestChild[StageProposal]{{ChildKey: "root", Spec: &StageProposal{Title: "Root", Goal: scope.Spec.Goal, Plan: scope.Spec.Plan}}}})
	if err != nil {
		t.Fatal(err)
	}
	project.Status.Git.BaseSHA = commitSyntheticFiles(t, repo, scope.Spec.Plan.Artifact.Commit, map[string][]byte{"root.json": raw})
	project.Status.StageRootAdmission = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: scope.Spec.ParentAdmission.Revision, PlanDigest: scope.Spec.ParentAdmission.PlanDigest}, Seal: strings.Repeat("d", 64),
		Manifest: tidev1.StageArtifactRef{Path: "root.json", Commit: project.Status.Git.BaseSHA, SHA256: plannerInputDigest(raw), SourceUID: string(project.UID)}}
	if got, err := ReadPlanRevision(t.Context(), repo, chain, *scope.Spec.Plan); err != nil || len(got.Prompts) != 2 {
		t.Fatalf("initial supplied plan: %+v %v", got, err)
	}
	for name, change := range map[string]func(*Ancestry){
		"unsealed parent":           func(c *Ancestry) { c.Project.Status.StageRootAdmission.Seal = "" },
		"another parent revision":   func(c *Ancestry) { c.Stages[0].Spec.ParentAdmission.Revision++ },
		"another child's plan":      func(c *Ancestry) { c.Stages[0].Spec.ParentAdmission.ChildKey = "other" },
		"files outside the base":    func(c *Ancestry) { c.Project.Status.Git.BaseSHA = plannedFrom },
		"plan that differs from it": func(c *Ancestry) { c.Stages[0].Spec.Plan.Acceptance = nil },
	} {
		t.Run(name, func(t *testing.T) {
			changed := &Ancestry{Project: project.DeepCopy(), Stages: []*tidev1.Stage{scope.DeepCopy()}}
			change(changed)
			if got, err := ReadPlanRevision(t.Context(), repo, changed, *changed.Stages[0].Spec.Plan); err == nil || got != nil {
				t.Errorf("read %+v", got)
			}
		})
	}
}

func TestEffectiveChecksReplaceOrInherit(t *testing.T) {
	t.Parallel()
	policy := &tidev1.StageVerificationPolicy{GateCommand: new("make gate"), Commands: &[]string{"make lint"}}
	for _, test := range []struct {
		own       tidev1.VerificationSpec
		want      string
		inherited bool
	}{
		{want: "make gate|make lint", inherited: true},
		{own: tidev1.VerificationSpec{RequiredArtifacts: []string{"a"}}, want: "make gate|make lint", inherited: true},
		{own: tidev1.VerificationSpec{Commands: []string{"go test"}}, want: "go test"},
		{own: tidev1.VerificationSpec{GateCommand: "go vet", Commands: []string{"go test"}}, want: "go vet|go test"},
	} {
		got, inherited := EffectiveChecks(policy, test.own)
		if strings.Join(got, "|") != test.want || inherited != test.inherited {
			t.Errorf("%+v: got %q, inherited %v", test.own, got, inherited)
		}
	}
}
