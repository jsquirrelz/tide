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
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	gitobject "github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// Build each nested outcome once per process. Every caller still gets its own
// API inventory and on-disk Git repository, restored from the snapshot.
var shallowNestedOutcome, deeperNestedOutcome nestedOutcomeSeed

type nestedOutcomeSeed struct {
	once      sync.Once
	setupTest string
	files     fstest.MapFS
	project   *tidev1.Project
	stages    []*tidev1.Stage
}

// All nested manifests, API observations, outcome Jobs, usage and Lease checks
// are synthetic. This is a component protocol test, not nested Kind evidence.
func nestedOutcomeFixture(t *testing.T, deeper ...bool) (client.Client, *gogit.Repository, *tidev1.Project, []*tidev1.Stage) {
	t.Helper()
	seed := &shallowNestedOutcome
	if len(deeper) > 0 && deeper[0] {
		seed = &deeperNestedOutcome
	}
	seed.once.Do(func() {
		// Fatal exits the preparing goroutine and completes Once. Other
		// callers need the name of the test that reported the original fault.
		seed.setupTest = t.Name()
		_, repo, project, stages := buildNestedOutcomeFixture(t, deeper...)
		files, err := snapshotEvidenceRepo(repo)
		if err != nil {
			t.Fatal(err)
		}
		seed.files, seed.project = files, project.DeepCopy()
		for _, scope := range stages {
			seed.stages = append(seed.stages, scope.DeepCopy())
		}
	})
	if seed.project == nil {
		t.Fatalf("nested outcome fixture unavailable, see setup in %s", seed.setupTest)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, seed.files); err != nil {
		t.Fatal(err)
	}
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	project := seed.project.DeepCopy()
	stages := make([]*tidev1.Stage, len(seed.stages))
	for i, scope := range seed.stages {
		stages[i] = scope.DeepCopy()
	}
	return nestedOutcomeClient(t, project, stages), repo, project, stages
}

func snapshotEvidenceRepo(repo *gogit.Repository) (fstest.MapFS, error) {
	disk := os.DirFS(repo.Storer.(*filesystem.Storage).Filesystem().Root())
	files := fstest.MapFS{}
	err := fs.WalkDir(disk, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == "." {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		file := &fstest.MapFile{Mode: info.Mode()}
		if !entry.IsDir() {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("unexpected evidence repository file %s", path)
			}
			if file.Data, err = fs.ReadFile(disk, path); err != nil {
				return err
			}
		}
		files[path] = file
		return nil
	})
	return files, err
}

func buildNestedOutcomeFixture(t *testing.T, deeper ...bool) (client.Client, *gogit.Repository, *tidev1.Project, []*tidev1.Stage) {
	t.Helper()
	policy := &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{Commands: new([]string{"true"}), MaxDuration: &metav1.Duration{Duration: 2 * time.Minute}, BudgetCents: new(int64(20))}}
	repo, project, stages := containingAdmissionFixture(t, policy)
	project.Status.StageRootAdmission.AdmittedAt = &metav1.Time{Time: time.Unix(900, 0)}
	stages[0].Status.AdmittedRevision.AdmittedAt = &metav1.Time{Time: time.Unix(900, 0)}
	if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), plumbing.NewHash(project.Status.Git.BaseSHA))); err != nil {
		t.Fatal(err)
	}
	if len(deeper) > 0 && deeper[0] {
		stages = append(stages, bindSyntheticNestedParent(t, repo, project, stages[1]))
	}
	for _, scope := range stages[1:] {
		if scope.Spec.Plan == nil {
			bindNestedNoWorkPlan(t, repo, project, scope, 1)
		}
	}
	setBareEvidenceRepo(t, repo)
	api := nestedOutcomeClient(t, project, stages)
	runtimeInput := syntheticNestedRuntime()
	for n := len(stages) - 1; n >= 1; n-- {
		acceptSyntheticNestedStage(t, api, repo, stages[n], runtimeInput)
	}
	return api, repo, project, stages
}

func setBareEvidenceRepo(t *testing.T, repo *gogit.Repository) {
	t.Helper()
	config, err := repo.Config()
	if err != nil {
		t.Fatal(err)
	}
	config.Core.IsBare = true
	if err := repo.SetConfig(config); err != nil {
		t.Fatal(err)
	}
}

func nestedOutcomeClient(t *testing.T, project *tidev1.Project, stages []*tidev1.Stage) client.Client {
	t.Helper()
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	objects := make([]client.Object, 0, 1+len(stages))
	objects = append(objects, project)
	for _, scope := range stages {
		scope.Finalizers = []string{"tideproject.k8s/stage-accounting"}
		objects = append(objects, scope)
	}
	api := &containingFixtureReader{Client: fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Project{}, &tidev1.Stage{}, &tidev1.Task{}).WithObjects(objects...).Build()}
	for _, object := range objects {
		if err := api.Get(ctx, client.ObjectKeyFromObject(object), object); err != nil {
			t.Fatal(err)
		}
	}
	return api
}

func copyNestedOutcome(t *testing.T, original *gogit.Repository, project *tidev1.Project, stages []*tidev1.Stage) (client.Client, *gogit.Repository, *tidev1.Project, []*tidev1.Stage) {
	t.Helper()
	project = project.DeepCopy()
	copies := make([]*tidev1.Stage, len(stages))
	for i, scope := range stages {
		copies[i] = scope.DeepCopy()
	}
	return nestedOutcomeClient(t, project, copies), copyEvidenceRepo(t, original), project, copies
}

func bindSyntheticNestedParent(t *testing.T, repo *gogit.Repository, project *tidev1.Project, parent *tidev1.Stage) *tidev1.Stage {
	t.Helper()
	manifest := &ChildManifest[StageProposal]{ManifestVersion: 1, ChildMode: childModeStages, Children: []ManifestChild[StageProposal]{{ChildKey: "grandchild", Spec: &StageProposal{Title: "Grandchild", Goal: "Independently check the nested outcome"}}}}
	parent.Spec.Plan = &tidev1.StagePlanBinding{Revision: 1, ChildMode: childModeStages, Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "done", Description: "Check the independently accepted grandchild"}}}
	policy := ResolvePolicy(PolicyLayer{Source: PolicySource{Kind: kindProject, Name: project.Name, UID: string(project.UID)}, Policy: project.Spec.StageDefaults})
	digest, err := ManifestPlanDigest(parent, manifest, policy)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := canonicalJSON(manifest)
	if err != nil {
		t.Fatal(err)
	}
	w := PlannerArtifactWriter{Repository: repo, Project: project, Stage: parent, Revision: 1, ExecutionID: "synthetic-nested-planner", BaseCommit: project.Status.Git.BaseSHA, Policy: policy, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}
	commit, err := w.commit(context.Background(), "Synthetic nested plan", raw, nil, digest)
	if err != nil {
		t.Fatal(err)
	}
	parent.Spec.Plan.Digest = digest
	parent.Spec.Plan.Artifact = w.artifactRef("plan.md", commit, []byte("Synthetic nested plan"))
	parent.Spec.Plan.ChildrenManifest = w.artifactRef("manifest.json", commit, raw)
	policyDigest, err := PolicyDigest(policy)
	if err != nil {
		t.Fatal(err)
	}
	key := tidev1.StageRevisionKey{Revision: 1, PlanDigest: digest}
	parent.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: parent.Spec.Plan.Artifact, Manifest: parent.Spec.Plan.ChildrenManifest, ManifestDigest: parent.Spec.Plan.ChildrenManifest.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: childModeStages}
	child, err := BuildPendingStage(project, parent, key, manifest.Children[0])
	if err != nil {
		t.Fatal(err)
	}
	child.UID, child.ResourceVersion = "synthetic-grandchild-uid", "4"
	seal, err := MaterializationSeal(projectScope(project), tidev1.ScopeRef{Kind: kindStage, Name: parent.Name, UID: string(parent.UID)}, key, manifest, []ChildBinding{{ChildKey: "grandchild", Scope: tidev1.ScopeRef{Kind: kindStage, Name: child.Name, UID: string(child.UID)}, Revision: 1}})
	if err != nil {
		t.Fatal(err)
	}
	parent.Status.AdmittedRevision = parent.Status.PendingRevision.DeepCopy()
	parent.Status.AdmittedRevision.Seal, parent.Status.AdmittedRevision.AdmittedAt = seal, &metav1.Time{Time: time.Unix(900, 0)}
	return child
}

func syntheticNestedRuntime() *OutcomeCheckInput {
	return &OutcomeCheckInput{Provider: dispatch.ProviderSpec{Vendor: "anthropic", Model: "synthetic-model"}, Image: "example.invalid/outcome@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Caps: dispatch.Caps{Iterations: 4, InputTokens: 1000, OutputTokens: 1000, WallClockSeconds: 60}}
}

func bindNestedNoWorkPlan(t *testing.T, repo *gogit.Repository, project *tidev1.Project, scope *tidev1.Stage, revision int64) {
	t.Helper()
	manifest := &ChildManifest[TaskProposal]{ManifestVersion: 1, ChildMode: childModeTasks, Children: []ManifestChild[TaskProposal]{}}
	scope.Spec.Plan = &tidev1.StagePlanBinding{Revision: revision, ChildMode: childModeTasks, Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "done", Description: "Check the authored outcome"}}, NoWork: &tidev1.StageNoWork{Reason: "The pinned original Project evidence supplies this outcome", EvidenceRefs: []tidev1.StageArtifactRef{project.Status.StageRootAdmission.Artifact}}}
	policy := ResolvePolicy(PolicyLayer{Source: PolicySource{Kind: kindProject, Name: project.Name, UID: string(project.UID)}, Policy: project.Spec.StageDefaults})
	digest, err := ManifestPlanDigest(scope, manifest, policy)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := canonicalJSON(manifest)
	if err != nil {
		t.Fatal(err)
	}
	w := PlannerArtifactWriter{Repository: repo, Project: project, Stage: scope, Revision: revision, ExecutionID: "synthetic-planner-" + string(scope.UID), BaseCommit: project.Status.Git.BaseSHA, Policy: policy, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}
	commit, err := w.commit(context.Background(), "Synthetic explicit no-work plan", raw, nil, digest)
	if err != nil {
		t.Fatal(err)
	}
	scope.Spec.Plan.Digest = digest
	scope.Spec.Plan.Artifact = w.artifactRef("plan.md", commit, []byte("Synthetic explicit no-work plan"))
	scope.Spec.Plan.ChildrenManifest = w.artifactRef("manifest.json", commit, raw)
	key := tidev1.StageRevisionKey{Revision: revision, PlanDigest: digest}
	seal, err := MaterializationSeal(projectScope(project), tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, key, manifest, nil)
	if err != nil {
		t.Fatal(err)
	}
	policyDigest, err := PolicyDigest(policy)
	if err != nil {
		t.Fatal(err)
	}
	scope.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: scope.Spec.Plan.Artifact, Manifest: scope.Spec.Plan.ChildrenManifest, ManifestDigest: scope.Spec.Plan.ChildrenManifest.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: childModeTasks}
	scope.Status.AdmittedRevision = scope.Status.PendingRevision.DeepCopy()
	scope.Status.AdmittedRevision.Seal, scope.Status.AdmittedRevision.AdmittedAt = seal, &metav1.Time{Time: time.Unix(900, 0)}
}

func acceptSyntheticNestedStage(t *testing.T, api client.Client, repo *gogit.Repository, scope *tidev1.Stage, runtimeInput *OutcomeCheckInput) *tidev1.StageArtifactRef {
	t.Helper()
	ctx := context.Background()
	input, err := NewOutcomeCheckInput(ctx, api, repo, scope, runtimeInput.Provider, runtimeInput.Image, runtimeInput.Caps)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := (OutcomeCheckInputWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput) error { return nil }}).Persist(ctx, scope, input)
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewOutcomeExecution(scope, ref, input.Subject.Admission.Key, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	scope.Status.VerificationExecution = e
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	event, err := NewVerificationLoopEvent(scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (VerificationLoopWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Stage, *VerificationLoopEvent) error { return nil }}).Append(ctx, scope, event); err != nil {
		t.Fatal(err)
	}
	e.State, e.JobUID, e.DispatchStartedAt = plannerRunning, string(scope.UID)+"-independent-job", &e.RequestedAt
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: e.RequestedAt}
	scope.Status.VerificationExecution = e
	envelope, err := input.Envelope(e)
	if err != nil {
		t.Fatal(err)
	}
	result := &dispatch.StageOutcomeCheckResult{StageOutcomeCheckContext: *envelope.StageOutcomeCheck, JobUID: e.JobUID, CheckedCommit: input.Subject.BaseCommit, Artifacts: []dispatch.StageTaskArtifactCheck{}, Criteria: []dispatch.StageOutcomeCriterionResult{}}
	for _, command := range envelope.Verify.Commands {
		result.Commands = append(result.Commands, dispatch.StageTaskCommandResult{Command: command})
	}
	for _, criterion := range input.Subject.Scope.PriorPlan.Acceptance {
		result.Criteria = append(result.Criteria, dispatch.StageOutcomeCriterionResult{ID: criterion.ID, Verdict: dispatch.VerdictApproved, Reason: "Synthetic independent criterion evidence"})
	}
	if input.Subject.Scope.PriorPlan.NoWork != nil {
		result.NoWork = &dispatch.StageOutcomeNoWorkResult{Verdict: dispatch.VerdictApproved, Reason: "Synthetic independent no-work evidence"}
	}
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), LoopRunID: string(scope.UID), AttemptID: e.ID, CompletedAt: time.Unix(1050, 0).UTC(), TerminalReason: dispatch.TerminalReasonCompleted, Git: &dispatch.GitOutput{HeadSHA: result.CheckedCommit}, Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}, StageOutcomeCheck: result, Usage: dispatch.Usage{EstimatedCostCents: 10}}
	if endpoint := input.Provider.Endpoint; endpoint != nil {
		out.Usage.EndpointName, out.Usage.EndpointDigest, out.Usage.CostSource = endpoint.Name, endpoint.Digest, "fixed-endpoint"
	}
	output, err := (OutcomeOutputWriter{Repository: repo, Stage: scope, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	e.Output, e.State, e.FinishedAt, e.Settled, e.SettledCostCents = output, plannerCompleted, &metav1.Time{Time: out.CompletedAt}, true, new(int64(10))
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if _, err := (OutcomeSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Stage) error { return nil }}).Persist(ctx, scope); err != nil {
		t.Fatal(err)
	}
	accepted, err := (StageAcceptanceWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Stage, *StageAcceptance) error { return nil }}).Persist(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	return accepted
}

func TestNestedOutcomeRejectsUnauthenticatedChildren(t *testing.T) {
	t.Parallel()
	_, original, project, scopes := nestedOutcomeFixture(t)
	for _, fault := range []string{"missing acceptance", "forged Ready", "missing charge", "missing output", "missing loop", "replaced child", "rescope", "held child", "changed goal"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			api, repo, _, stages := copyNestedOutcome(t, original, project, scopes)
			child := stages[1]
			e := child.Status.VerificationExecution
			switch fault {
			case "missing acceptance", "forged Ready":
				if err := repo.Storer.RemoveReference(stageAcceptanceReference(string(child.UID), e.ID)); err != nil {
					t.Fatal(err)
				}
				if fault == "forged Ready" {
					meta.SetStatusCondition(&child.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionTrue, Reason: "StageAccepted"})
					if err := api.Status().Update(ctx, child); err != nil {
						t.Fatal(err)
					}
				}
			case "missing charge":
				if err := repo.Storer.RemoveReference(outcomeSettlementReference(string(child.UID), e.ID)); err != nil {
					t.Fatal(err)
				}
			case "missing output":
				identity, err := outcomeOutputScope(child)
				if err != nil {
					t.Fatal(err)
				}
				if err := repo.Storer.RemoveReference(retainedOutputReference(identity)); err != nil {
					t.Fatal(err)
				}
			case "missing loop":
				if err := repo.Storer.RemoveReference(verificationLoopReference(string(child.UID), e.ID, 1)); err != nil {
					t.Fatal(err)
				}
			case "replaced child":
				child.UID = "replacement-uid"
				if err := api.Update(ctx, child); err != nil {
					t.Fatal(err)
				}
			case "rescope":
				child.Spec.Plan.Revision++
				if err := api.Update(ctx, child); err != nil {
					t.Fatal(err)
				}
			case "held child":
				meta.SetStatusCondition(&child.Status.Conditions, metav1.Condition{Type: tidev1.ConditionRescopeHold, Status: metav1.ConditionTrue, Reason: "Fixture"})
				if err := api.Status().Update(ctx, child); err != nil {
					t.Fatal(err)
				}
			case "changed goal":
				child.Spec.Goal += " changed"
				if err := api.Update(ctx, child); err != nil {
					t.Fatal(err)
				}
			}
			if subject, err := ReadOutcomeSubject(ctx, api, repo, stages[0]); err == nil || subject != nil {
				t.Fatal("unauthenticated nested work supplied parent check input", fault)
			}
		})
	}
}

func TestNestedOutcomeRequiresIndependentStageAcceptance(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, _, stages := nestedOutcomeFixture(t)
	root := stages[0]
	before := root.DeepCopy()
	subject, err := ReadOutcomeSubject(ctx, api, repo, root)
	if err != nil {
		t.Fatal("accepted nested Stage children rejected", err)
	}
	if len(subject.Children) != 2 || subject.Children[0].Acceptance.Path != stageAcceptancePath || !reflect.DeepEqual(root, before) || meta.IsStatusConditionTrue(root.Status.Conditions, "Ready") {
		t.Fatal("nested input lost native children or implicitly accepted parent")
	}
	accepted := acceptSyntheticNestedStage(t, api, repo, root, syntheticNestedRuntime())
	current, record, err := VerifyAcceptedStage(ctx, api, repo, root)
	if err != nil || !reflect.DeepEqual(current, accepted) || record.CheckedCommit != subject.BaseCommit {
		t.Fatal("independent parent acceptance failed", err)
	}
	child := stages[1]
	child.Spec.Plan.Revision++
	if err := api.Update(ctx, child); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifyAcceptedStage(ctx, api, repo, root); err == nil {
		t.Fatal("rescoped child supplied current parent acceptance")
	}
	if _, _, err := ReadStageAcceptance(ctx, repo, root.Namespace, root.Spec.ProjectRef, subject.Stage, root.Status.VerificationExecution.ID); err != nil {
		t.Fatal("child rescope erased historical parent charge evidence", err)
	}
}

// The first child's planner replaced its plan before the work started. The
// second child named revision 1 in the sealed manifest and waited for it.
func replacedChildOutcomeFixture(t *testing.T) (client.Client, *gogit.Repository, *tidev1.Project, []*tidev1.Stage) {
	t.Helper()
	policy := &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{Commands: new([]string{"true"}), MaxDuration: &metav1.Duration{Duration: 2 * time.Minute}, BudgetCents: new(int64(20))}}
	repo, project, stages := dependentAdmissionFixture(t, []ProposalPrerequisite{{ChildKey: "first", Evidence: evidenceAccepted}}, policy)
	project.Status.StageRootAdmission.AdmittedAt = &metav1.Time{Time: time.Unix(900, 0)}
	stages[0].Status.AdmittedRevision.AdmittedAt = &metav1.Time{Time: time.Unix(900, 0)}
	setReference(t, repo, plumbing.NewHashReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), plumbing.NewHash(project.Status.Git.BaseSHA)))
	bindNestedNoWorkPlan(t, repo, project, stages[1], 2)
	stages[1].Spec.PlanChanges = &tidev1.StagePlanChanges{Target: tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("a", 64)}, Feedback: "name the file", Actor: "reviewer", RequestedAt: metav1.NewTime(time.Unix(800, 0))}
	bindNestedNoWorkPlan(t, repo, project, stages[2], 1)
	setBareEvidenceRepo(t, repo)
	api := nestedOutcomeClient(t, project, stages)
	for _, child := range stages[1:] {
		acceptSyntheticNestedStage(t, api, repo, child, syntheticNestedRuntime())
	}
	return api, repo, project, stages
}

func TestParentAcceptsAChildThatReplacedItsOwnPlan(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	api, repo, project, stages := replacedChildOutcomeFixture(t)
	root, first, second := stages[0], stages[1], stages[2]
	pin := second.Spec.ExecutionDependencies[0]
	if pin.Revision != 1 || first.Spec.Plan.Revision != 2 {
		t.Fatal("fixture does not pin the replaced revision")
	}
	ref, integrated, err := ReadAcceptedPrerequisite(ctx, api, repo, root.Namespace, projectScope(project), pin)
	if err != nil {
		t.Fatal("the dependent refused its producer's accepted revision:", err)
	}
	owner := projectScope(project)
	input := &TaskInput{Namespace: root.Namespace, BaseCommit: integrated, Spec: tidev1.TaskSpec{ProjectRef: &owner}}
	for revision, want := range map[int64]bool{1: true, 2: true, 3: false} {
		snapshot := TaskAcceptedPrerequisite{Prerequisite: pin, Acceptance: *ref, IntegratedCommit: integrated}
		snapshot.Prerequisite.Revision = revision
		if err := verifyRetainedStagePrerequisite(ctx, repo, input, snapshot); want != (err == nil) {
			t.Fatalf("retained prerequisite pinned at revision %d: %v", revision, err)
		}
	}
	subject, err := ReadOutcomeSubject(ctx, api, repo, root)
	if err != nil {
		t.Fatal("the parent refused a child that replaced its own plan:", err)
	}
	if got := subject.Children[0].Binding; got.ChildKey != "first" || got.Revision != 2 {
		t.Fatalf("the parent recorded %+v, want the accepted revision 2", got)
	}
	acceptSyntheticNestedStage(t, api, repo, root, syntheticNestedRuntime())
	if _, _, err := VerifyAcceptedStage(ctx, api, repo, root); err != nil {
		t.Fatal(err)
	}
	// The record names the revision that was accepted, and no other.
	for _, revision := range []int64{1, 3} {
		changed := *subject
		changed.Children = slices.Clone(subject.Children)
		changed.Children[0].Binding.Revision = revision
		if err := validateRetainedOutcomeChild(ctx, repo, &changed, changed.Children[0]); err == nil {
			t.Fatalf("an acceptance of revision 2 passed for revision %d", revision)
		}
	}
}

// A Stage waits for accepted work before it plans so that its planner can read
// that work. The Project base does not hold it.
func TestPlannerReadsTheWorkItsStageWaitedFor(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	repo, project, stages := dependentAdmissionFixture(t, []ProposalPrerequisite{{ChildKey: "first", Evidence: evidenceAccepted}}, &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{Commands: new([]string{"true"}), MaxDuration: &metav1.Duration{Duration: 2 * time.Minute}, BudgetCents: new(int64(20))}})
	root, first, second := stages[0], stages[1], stages[2]
	project.Status.StageRootAdmission.AdmittedAt = &metav1.Time{Time: time.Unix(900, 0)}
	root.Status.AdmittedRevision.AdmittedAt = &metav1.Time{Time: time.Unix(900, 0)}
	// The run branch moved past the Project base before the first child's check.
	delivered, _ := candidateCommitFixture(t, repo, project.Status.Git.BaseSHA, "accepted-interfaces")
	setReference(t, repo, plumbing.NewHashReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), plumbing.NewHash(delivered)))
	bindNestedNoWorkPlan(t, repo, project, first, 1)
	setBareEvidenceRepo(t, repo)
	api := nestedOutcomeClient(t, project, stages)
	ancestry := &Ancestry{Project: project, Stages: []*tidev1.Stage{root, second}}
	if base, err := PlanningBase(ctx, api, repo, ancestry); err == nil {
		t.Fatalf("a planner started from %s before the work it waits for was accepted", base)
	}
	acceptSyntheticNestedStage(t, api, repo, first, syntheticNestedRuntime())
	base, err := PlanningBase(ctx, api, repo, ancestry)
	if err != nil || base != delivered {
		t.Fatalf("the planner reads %s, %v, want the accepted commit %s", base, err, delivered)
	}
	for name, pins := range map[string][]tidev1.StagePrerequisite{"no prerequisite": nil, "plan evidence only": {{Target: second.Spec.PlanningPrerequisites[0].Target, Revision: 1, Evidence: "plan"}}} {
		second.Spec.PlanningPrerequisites = pins
		if base, err := PlanningBase(ctx, api, repo, ancestry); err != nil || base != project.Status.Git.BaseSHA {
			t.Fatalf("%s: the planner reads %s, %v, want the Project base", name, base, err)
		}
	}
	// A replacement of the root builds on what the root's Stages delivered.
	second.Spec.PlanningPrerequisites = nil
	key := root.Status.AdmittedRevision.Key
	root.Spec.Plan = &tidev1.StagePlanBinding{Revision: 2}
	root.Status.Superseded = []tidev1.SupersededStageRevision{{Request: tidev1.StageRescope{From: key, ToRevision: 2}, Admission: *root.Status.AdmittedRevision}}
	if base, err := PlanningBase(ctx, api, repo, ancestry); err != nil || base != delivered {
		t.Fatalf("below a replaced root the planner reads %s, %v, want %s", base, err, delivered)
	}
}

func commitSyntheticFiles(t *testing.T, repo *gogit.Repository, parent string, files map[string][]byte) string {
	t.Helper()
	tree, _, err := storePlannerFiles(t.Context(), repo, files)
	if err != nil {
		t.Fatal(err)
	}
	treeHash, err := storeRootObject(t.Context(), repo, tree)
	if err != nil {
		t.Fatal(err)
	}
	author := gitobject.Signature{Name: "Fixture", Email: "fixture@example.invalid", When: time.Unix(1, 0)}
	commit, err := storeRootObject(t.Context(), repo, &gitobject.Commit{Author: author, Committer: author, TreeHash: treeHash, ParentHashes: []plumbing.Hash{plumbing.NewHash(parent)}, Message: "Synthetic files"})
	if err != nil {
		t.Fatal(err)
	}
	return commit.String()
}

// A rescope brings new work, so it does not answer a pin to the old revision.
// The retained record alone has to tell the two apart: the live objects may
// have moved on when a parent's history is read again.
func TestRescopedAcceptanceDoesNotAnswerOldPins(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	_, repo, project, stages := replacedChildOutcomeFixture(t)
	first := stages[1]
	_, accepted, err := ReadStageAcceptance(ctx, repo, first.Namespace, first.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindStage, Name: first.Name, UID: string(first.UID)}, first.Status.VerificationExecution.ID)
	if err != nil {
		t.Fatal(err)
	}
	if answers, err := acceptanceAnswersPin(ctx, repo, accepted, 1); err != nil || !answers {
		t.Fatalf("the planner's own replacement answers revision 1: %t, %v", answers, err)
	}
	input, err := ReadOutcomeCheckInputArtifact(ctx, repo, accepted.Stage, accepted.Execution.Input)
	if err != nil {
		t.Fatal(err)
	}
	// The same work, now as a proposal that the Project supplied and an
	// operator adopted with a rescope.
	plan := input.Subject.Scope.PriorPlan
	for _, ref := range []*tidev1.StageArtifactRef{&plan.Artifact, &plan.ChildrenManifest, &input.Subject.Admission.Artifact, &input.Subject.Admission.Manifest} {
		ref.SourceUID, ref.ExecutionID = string(project.UID), ""
	}
	proposal, err := json.Marshal(StageProposal{Title: "First", Goal: input.Subject.Scope.Goal, Plan: plan})
	if err != nil {
		t.Fatal(err)
	}
	commit := commitSyntheticFiles(t, repo, plan.Artifact.Commit, map[string][]byte{"review.json": proposal})
	setReference(t, repo, plumbing.NewHashReference(pkggit.RescopeProposalReference(string(project.UID), commit), plumbing.NewHash(commit)))
	input.Subject.Replacement = &tidev1.StageArtifactRef{Path: "review.json", Commit: commit, SHA256: plannerInputDigest(proposal), SourceUID: string(project.UID)}
	raw, err := encodeOutcomeCheckInput(input)
	if err != nil {
		t.Fatal(err)
	}
	accepted.Execution.Input, err = (OutcomeCheckInputWriter{Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid"}).persist(ctx, input, raw, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	for revision, want := range map[int64]bool{1: false, 2: true, 3: false} {
		if answers, err := acceptanceAnswersPin(ctx, repo, accepted, revision); err != nil || answers != want {
			t.Fatalf("a rescoped revision 2 answers revision %d: %t, %v", revision, answers, err)
		}
	}
}

// Change evidence already read for the grandchild, either before its sibling's
// live read or at the next inventory read, whichever the proof reaches first.
type nestedOutcomeRaceReader struct {
	client.Client
	changed, trigger *tidev1.Stage
	read, fired      bool
}

func (r *nestedOutcomeRaceReader) change(ctx context.Context) error {
	r.fired = true
	r.changed.Spec.Title += " concurrent change"
	return r.Update(ctx, r.changed)
}

func (r *nestedOutcomeRaceReader) Get(ctx context.Context, key client.ObjectKey, out client.Object, opts ...client.GetOption) error {
	reads, _ := ctx.Value(acceptanceReadsKey{}).(*acceptanceReads)
	if !r.fired && key == client.ObjectKeyFromObject(r.trigger) && reads != nil && reads.objects[string(r.changed.UID)] != nil {
		if err := r.change(ctx); err != nil {
			return err
		}
	}
	r.read = r.read || key == client.ObjectKeyFromObject(r.changed)
	return r.Client.Get(ctx, key, out, opts...)
}

func (r *nestedOutcomeRaceReader) List(ctx context.Context, out client.ObjectList, opts ...client.ListOption) error {
	if !r.fired && r.read {
		if err := r.change(ctx); err != nil {
			return err
		}
	}
	return r.Client.List(ctx, out, opts...)
}

func TestNestedOutcomeFencesGrandchildAndIndependentJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, _, stages := nestedOutcomeFixture(t, true)
	root, sibling, grandchild := stages[0], stages[2], stages[3]
	acceptSyntheticNestedStage(t, api, repo, root, syntheticNestedRuntime())
	if _, _, err := VerifyAcceptedStage(ctx, api, repo, root); err != nil {
		t.Fatal("three-level nested acceptance rejected", err)
	}
	out, err := ReadOutcomeOutput(ctx, repo, root, *root.Status.VerificationExecution.Output)
	if err != nil {
		t.Fatal(err)
	}
	changed := root.DeepCopy()
	changed.Status.VerificationExecution.JobUID = grandchild.Status.VerificationExecution.JobUID
	out.StageOutcomeCheck.JobUID = changed.Status.VerificationExecution.JobUID
	if err := validateRetainedOutcomeOutput(ctx, repo, changed, out); err == nil || !strings.Contains(err.Error(), "reused child Job") {
		t.Fatal("parent outcome reused independently accepted grandchild Job", err)
	}
	race := &nestedOutcomeRaceReader{Client: api, changed: grandchild.DeepCopy(), trigger: sibling}
	if subject, err := ReadOutcomeSubject(ctx, race, repo, root); err == nil || subject != nil || !race.fired {
		t.Fatal("grandchild change after child verification escaped the parent fence", err, race.fired)
	}
}

func TestRetainedReplacementProposal(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	repo, dir, artifact, _ := gitManifestFixture(t)
	member := OutcomeChild{Binding: ChildBinding{ChildKey: "left", Scope: tidev1.ScopeRef{Kind: kindStage, Name: "left", UID: "left-uid"}, Revision: 2}}
	project := tidev1.ScopeRef{Kind: kindProject, Name: "delivery", UID: artifact.SourceUID}
	original := commitManifestFixture(t, repo, dir, []byte(`{"manifestVersion":1,"childMode":"stages","children":[{"childKey":"left","spec":{"title":"Left","goal":"Original goal"}}]}`))
	parent := &OutcomeSubject{Stage: tidev1.ScopeRef{Kind: kindStage, Name: "parent", UID: "parent-uid"}, Policy: ResolvePolicy(), Children: []OutcomeChild{member}, Scope: PlannerScopeInput{ProjectRef: project, PriorPlan: &tidev1.StagePlanBinding{ChildrenManifest: original}}}
	plan := &tidev1.StagePlanBinding{Revision: 2, Artifact: artifact, ChildrenManifest: artifact, ChildMode: childModeTasks}
	proposal := StageProposal{Title: "Left", Goal: "Replacement goal", Plan: plan}
	raw, err := json.Marshal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	ref := commitManifestFixture(t, repo, dir, raw)
	for _, fault := range []string{"valid", "missing", "author", "digest", "execution", "goal", "revision", "lineage", "dependency", "policy", "retained elsewhere", "retained off branch"} {
		t.Run(fault, func(t *testing.T) {
			actual := &OutcomeSubject{Stage: member.Binding.Scope, BaseCommit: ref.Commit, Policy: ResolvePolicy(), Replacement: ref.DeepCopy(), Scope: PlannerScopeInput{ProjectRef: project, ParentRef: parent.Stage, Goal: proposal.Goal, PriorPlan: plan.DeepCopy()}}
			switch fault {
			case "missing":
				actual.Replacement = nil
			case "author":
				actual.Replacement.SourceUID = "other"
			case "digest":
				actual.Replacement.SHA256 = strings.Repeat("b", 64)
			case "execution":
				actual.Replacement.ExecutionID = "worker"
			case "goal":
				actual.Scope.Goal = "Original goal"
			case "revision":
				actual.Scope.PriorPlan.Revision++
			case "lineage":
				actual.BaseCommit = original.Commit
			case "dependency":
				actual.Scope.ExecutionDependencies = []tidev1.StagePrerequisite{{Target: parent.Stage, Revision: 1, Evidence: evidenceAccepted}}
			case "policy":
				actual.Policy.Policy.Verification.Commands = new([]string{"false"})
			case "retained elsewhere", "retained off branch":
				// A retained proposal authenticates history the tip never contained.
				uid := project.UID
				if fault == "retained elsewhere" {
					uid = "other-project"
				}
				setReference(t, repo, plumbing.NewHashReference(pkggit.RescopeProposalReference(uid, ref.Commit), plumbing.NewHash(ref.Commit)))
				actual.BaseCommit = original.Commit
			}
			err := validateRetainedNestedProposal(ctx, repo, parent, member, actual)
			if (fault == "valid" || fault == "retained off branch") != (err == nil) {
				t.Fatalf("retained replacement %s: %v", fault, err)
			}
		})
	}
}

func TestNestedOutcomeHistoricalProposalBinding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, _, stages := nestedOutcomeFixture(t)
	parent, err := ReadOutcomeSubject(ctx, api, repo, stages[0])
	if err != nil {
		t.Fatal(err)
	}
	input, err := ReadOutcomeExecutionInput(ctx, repo, stages[1])
	if err != nil {
		t.Fatal(err)
	}
	raw, err := canonicalJSON(input.Subject)
	if err != nil {
		t.Fatal(err)
	}
	for _, fault := range []string{"valid independent plan", "goal", "context", "budget", "concurrency", "execution dependency", "policy", "policy source"} {
		t.Run(fault, func(t *testing.T) {
			var changed OutcomeSubject
			if err := json.Unmarshal(raw, &changed); err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "goal":
				changed.Scope.Goal += " different"
			case "context":
				changed.Scope.ContextRefs = []tidev1.StageArtifactRef{parent.Scope.PriorPlan.Artifact}
			case "budget":
				changed.Scope.Budget = &tidev1.BudgetEnvelope{}
			case "concurrency":
				changed.Scope.Concurrency = &tidev1.StageConcurrency{Executor: new(int32(1))}
			case "execution dependency":
				changed.Scope.ExecutionDependencies = []tidev1.StagePrerequisite{{Target: parent.Children[1].Binding.Scope, Revision: 1, Evidence: evidenceAccepted}}
			case "policy":
				changed.Policy.Policy.Verification.Commands = new([]string{"false"})
			case "policy source":
				changed.Policy.Sources["verification.commands"] = PolicySource{Kind: kindStage, UID: "foreign-source"}
			}
			err := validateRetainedNestedProposal(ctx, repo, parent, parent.Children[0], &changed)
			if (fault == "valid independent plan") != (err == nil) {
				t.Fatal("retained parent proposal did not bind the accepted child", fault, err)
			}
		})
	}
	// The parent's record holds no evidence about a Stage outside its plan, so
	// the pin the child ran with stands, but never an earlier revision.
	outside := tidev1.ScopeRef{Kind: kindStage, Name: "outside", UID: "outside-uid"}
	authored := []ProposalPrerequisite{{Target: &outside, Revision: 2, Evidence: evidenceAccepted}}
	manifest, err := json.Marshal(ChildManifest[StageProposal]{ManifestVersion: 1, ChildMode: childModeStages, Children: []ManifestChild[StageProposal]{
		{ChildKey: parent.Children[0].Binding.ChildKey, Spec: &StageProposal{Title: "First", Goal: input.Subject.Scope.Goal, PlanningPrerequisites: authored, ExecutionDependencies: authored}}}})
	if err != nil {
		t.Fatal(err)
	}
	var pinned OutcomeSubject
	if raw, err := canonicalJSON(parent); err != nil {
		t.Fatal(err)
	} else if err := json.Unmarshal(raw, &pinned); err != nil {
		t.Fatal(err)
	}
	ref := &pinned.Scope.PriorPlan.ChildrenManifest
	ref.Path, ref.Commit, ref.SHA256 = "manifest.json", commitSyntheticFiles(t, repo, ref.Commit, map[string][]byte{"manifest.json": manifest}), plannerInputDigest(manifest)
	for name, test := range map[string]struct {
		planning, execution int64
		evidence            string
		valid               bool
	}{
		"as authored":      {2, 2, evidenceAccepted, true},
		"both moved":       {3, 3, evidenceAccepted, true},
		"planning back":    {1, 2, evidenceAccepted, false},
		"execution back":   {2, 1, evidenceAccepted, false},
		"weaker evidence":  {3, 3, "plan", false},
		"not a dependency": {0, 0, "", false},
	} {
		var changed OutcomeSubject
		if err := json.Unmarshal(raw, &changed); err != nil {
			t.Fatal(err)
		}
		pin := func(revision int64) []tidev1.StagePrerequisite {
			if revision == 0 {
				return nil
			}
			return []tidev1.StagePrerequisite{{Target: outside, Revision: revision, Evidence: test.evidence}}
		}
		changed.Scope.PlanningPrerequisites, changed.Scope.ExecutionDependencies = pin(test.planning), pin(test.execution)
		if err := validateRetainedNestedProposal(ctx, repo, &pinned, parent.Children[0], &changed); (err == nil) != test.valid {
			t.Errorf("pin on a Stage outside the plan, %s: %v", name, err)
		}
	}
	for _, fault := range []string{"parent UID", "parent revision", "plan digest", "child key", "child revision", "ancestry"} {
		t.Run(fault, func(t *testing.T) {
			raw, err := canonicalJSON(parent)
			if err != nil {
				t.Fatal(err)
			}
			var changed OutcomeSubject
			if err := json.Unmarshal(raw, &changed); err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "parent UID":
				changed.Stage.UID = "replaced-parent"
			case "parent revision":
				changed.Scope.PriorPlan.Revision++
			case "plan digest":
				changed.Scope.PriorPlan.Digest = strings.Repeat("b", 64)
			case "child key":
				changed.Children[0].Binding.ChildKey = "other-member"
			case "child revision":
				changed.Children[0].Binding.Revision++
			case "ancestry":
				changed.Ancestry[0].Stage.UID = "other-ancestor"
			}
			if err := validateRetainedOutcomeChild(ctx, repo, &changed, changed.Children[0]); err == nil {
				t.Fatal("retained nested membership was waived", fault)
			}
		})
	}
}

func TestStageAcceptanceBoundsRecursiveReads(t *testing.T) {
	t.Parallel()
	api, repo, _, stages := nestedOutcomeFixture(t)
	scope := stages[1]
	owner := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
	for _, current := range []bool{false, true} {
		for _, fault := range []string{"cycle", "depth", "Stage count", "conflicting receipt", "cancelled"} {
			t.Run(fmt.Sprintf("current=%t/%s", current, fault), func(t *testing.T) {
				ctx, reads := withAcceptanceReads(context.Background())
				key := any(acceptancePathKey{})
				if current {
					key = currentAcceptancePathKey{}
				}
				switch fault {
				case "cycle":
					ctx = context.WithValue(ctx, key, []string{owner.UID})
				case "depth":
					ctx = context.WithValue(ctx, key, []string{"one", "two", "three", "four"})
				case "Stage count":
					for n := range 64 {
						reads.owners[fmt.Sprintf("bounded-owner-%d", n)] = tidev1.StageArtifactRef{}
					}
				case "conflicting receipt":
					reads.owners[owner.UID] = tidev1.StageArtifactRef{SourceUID: owner.UID, Commit: strings.Repeat("a", 40)}
				case "cancelled":
					var cancel context.CancelFunc
					ctx, cancel = context.WithCancel(ctx)
					cancel()
				}
				var err error
				if current {
					_, _, err = VerifyAcceptedStage(ctx, api, repo, scope)
				} else {
					_, _, err = ReadStageAcceptance(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, owner, scope.Status.VerificationExecution.ID)
				}
				if err == nil {
					t.Fatal("unbounded, conflicting or cancelled acceptance observation passed", fault)
				}
			})
		}
	}
}
