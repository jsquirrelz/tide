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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Explicit fixture export for native loop financial component tests. Charges,
// the Project tally, API ownership and accounting finalizers are synthetic.
// No actual Project debit, original Lease or Job authority is asserted.
func exportVerificationLoopCohortFixture(t *testing.T, f *loopFixture) {
	t.Helper()
	directory := os.Getenv("TIDE_EXPORT_VERIFICATION_COHORT")
	if directory == "" {
		return
	}
	if !filepath.IsAbs(directory) {
		t.Fatal("fixture export requires an absolute destination")
	}
	cohortCheck(t, os.MkdirAll(directory, 0700))
	root, err := taskSettlementReferenceRoot(f.repo)
	cohortCheck(t, err)
	repoPath := root.Name()
	cohortCheck(t, root.Close())
	file, err := os.Create(filepath.Join(directory, "repo.tar.gz"))
	cohortCheck(t, err)
	gz := gzip.NewWriter(file)
	writer := tar.NewWriter(gz)
	err = filepath.WalkDir(repoPath, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !entry.IsDir() && !info.Mode().IsRegular() {
			t.Fatal("fixture export contains a nonregular object")
		}
		relative, err := filepath.Rel(repoPath, path)
		if err != nil {
			return err
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(filepath.Join("repo.git", relative))
		if err := writer.WriteHeader(header); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		source, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(writer, source)
		closeErr := source.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	cohortCheck(t, err)
	cohortCheck(t, writer.Close())
	cohortCheck(t, gz.Close())
	cohortCheck(t, file.Close())
	var project tidev1.Project
	cohortCheck(t, f.api.Get(context.Background(), client.ObjectKey{Namespace: f.event.Namespace, Name: f.event.Project.Name}, &project))
	project.Finalizers = []string{"tideproject.k8s/project-cleanup"}
	project.Status.Budget.CostSpentCents = 53
	var tasks tidev1.TaskList
	cohortCheck(t, f.api.List(context.Background(), &tasks, client.InNamespace(f.event.Namespace)))
	objects := []json.RawMessage{}
	appendObject := func(v any) {
		t.Helper()
		raw, err := json.Marshal(v)
		cohortCheck(t, err)
		objects = append(objects, raw)
	}
	project.APIVersion, project.Kind = tidev1.GroupVersion.String(), kindProject
	appendObject(project)
	scope := f.scope.DeepCopy()
	scope.APIVersion, scope.Kind = tidev1.GroupVersion.String(), kindStage
	appendObject(scope)
	for _, task := range tasks.Items {
		task.APIVersion, task.Kind = tidev1.GroupVersion.String(), kindTask
		task.Finalizers = []string{"tideproject.k8s/stage-task-accounting"}
		appendObject(task)
	}
	raw, err := json.MarshalIndent(objects, "", "  ")
	cohortCheck(t, err)
	cohortCheck(t, os.WriteFile(filepath.Join(directory, "objects.json"), append(raw, '\n'), 0600))
	raw, err = json.MarshalIndent(map[string]any{"loopID": f.event.LoopID, "qualification": "Native five-role storage with synthetic API acknowledgements, aggregate Project tally, Job identities and authority callbacks", "chargesCents": []int64{5, 7, 11, 13, 17}}, "", "  ")
	cohortCheck(t, err)
	cohortCheck(t, os.WriteFile(filepath.Join(directory, "info.json"), append(raw, '\n'), 0600))
}

// Synthetic CPU audit fixture helpers reuse the canonical cohort/outcome writers.
func cpuExecuteAndCheckTask(t *testing.T, f *loopFixture, task *tidev1.Task, start int64) {
	t.Helper()
	ctx := context.Background()
	input, err := NewTaskInput(ctx, f.api, f.repo, task, f.input.Provider, f.input.Image, f.input.Caps)
	cohortCheck(t, err)
	ref, err := (TaskInputWriter{Reader: f.api, Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskInput) error { return nil }}).Persist(ctx, task, input)
	cohortCheck(t, err)
	e, err := NewTaskExecution(task, ref, 1, metav1.NewTime(time.Unix(start, 0)))
	cohortCheck(t, err)
	task.Status.StageExecution = e
	cohortCheck(t, f.api.Status().Update(ctx, task))
	e = task.Status.StageExecution
	e.State, e.JobUID, e.DispatchStartedAt = plannerRunning, string(task.UID)+"-executor-job", &e.RequestedAt
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 11, ReservedAt: e.RequestedAt}
	candidate, digest := acceptanceCandidateFixture(t, f.repo, input.BaseCommit)
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: e.ID, CompletedAt: time.Unix(start+100, 0), TerminalReason: dispatch.TerminalReasonCompleted, Git: &dispatch.GitOutput{HeadSHA: candidate}, Usage: dispatch.Usage{InputTokens: 1, OutputTokens: 1, EstimatedCostCents: 11}}
	output, err := (TaskOutputWriter{Repository: f.repo, Task: task, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	cohortCheck(t, err)
	e.Output, e.State, e.FinishedAt, e.Settled, e.SettledCostCents = output, plannerCompleted, new(metav1.NewTime(out.CompletedAt)), true, new(int64(11))
	cohortCheck(t, f.api.Status().Update(ctx, task))
	_, err = (TaskSettlementWriter{Reader: f.api, Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task)
	cohortCheck(t, err)
	cohortCheck(t, f.repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(input.Branch), plumbing.NewHash(candidate))))
	check, err := NewTaskCheckInput(ctx, f.repo, task, input.BaseCommit, input.Provider, input.Image, input.Caps)
	cohortCheck(t, err)
	task, err = (TaskCheckIntentWriter{Reader: f.api, Status: f.api.Status(), Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskCheckInput) error { return nil }}).Ensure(ctx, task, check, 1, metav1.NewTime(time.Unix(start+110, 0)))
	cohortCheck(t, err)
	c := task.Status.StageCheckExecution
	c.State, c.JobUID, c.DispatchStartedAt = plannerRunning, string(task.UID)+"-check-job", &c.RequestedAt
	c.Reservation = &tidev1.StagePlannerReservation{Cents: 13, ReservedAt: c.RequestedAt}
	envelope, err := check.Envelope(c)
	cohortCheck(t, err)
	result := &dispatch.StageTaskCheckResult{StageTaskCheckContext: *envelope.StageTaskCheck, JobUID: c.JobUID, CheckedCommit: candidate, Artifacts: []dispatch.StageTaskArtifactCheck{{Path: "out.txt", SHA256: digest}}}
	for _, command := range envelope.Verify.Commands {
		result.Commands = append(result.Commands, dispatch.StageTaskCommandResult{Command: command})
	}
	if result.IntegrationGate != nil {
		result.IntegrationGateResult = &dispatch.StageTaskCommandResult{Command: *result.IntegrationGate}
	}
	bindFixtureInvocations(result)
	checked := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: c.ID, CompletedAt: time.Unix(start+150, 0), TerminalReason: dispatch.TerminalReasonCompleted, Git: &dispatch.GitOutput{HeadSHA: candidate}, Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}, StageTaskCheck: result, Usage: dispatch.Usage{InputTokens: 1, OutputTokens: 1, EstimatedCostCents: 13}}
	checkOut, err := (TaskCheckOutputWriter{Repository: f.repo, Task: task, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, checked)
	cohortCheck(t, err)
	c.Output, c.State, c.FinishedAt, c.Settled, c.SettledCostCents = checkOut, plannerCompleted, new(metav1.NewTime(checked.CompletedAt)), true, new(int64(13))
	cohortCheck(t, f.api.Status().Update(ctx, task))
	_, err = (TaskCheckSettlementWriter{Reader: f.api, Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task)
	cohortCheck(t, err)
	integration, verification, err := TaskCheckEvidence(ctx, f.repo, task, *envelope.StageTaskCheck, c.JobUID, checked)
	cohortCheck(t, err)
	_, err = (TaskAcceptanceWriter{Reader: f.api, Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskAcceptance) error { return nil }}).Persist(ctx, task, integration, verification)
	cohortCheck(t, err)
	task.Status.LoopStatus.CostCents = 24
	cohortCheck(t, f.api.Status().Update(ctx, task))
}
func cpuAcceptStage(t *testing.T, api client.Client, repo *gogit.Repository, scope *tidev1.Stage, runtimeInput *OutcomeCheckInput, start int64) *tidev1.StageArtifactRef {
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
	e, err := NewOutcomeExecution(scope, ref, input.Subject.Admission.Key, 1, metav1.NewTime(time.Unix(start, 0)))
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
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), LoopRunID: string(scope.UID), AttemptID: e.ID, CompletedAt: time.Unix(start+50, 0).UTC(), TerminalReason: dispatch.TerminalReasonCompleted, Git: &dispatch.GitOutput{HeadSHA: result.CheckedCommit}, Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}, StageOutcomeCheck: result, Usage: dispatch.Usage{InputTokens: 1, OutputTokens: 1, EstimatedCostCents: 10}}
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

// TestExportStageCPUFullFixture creates synthetic native acceptance and full role
// history using production writers. No live authority, Pod or inference claim.
// Serial: t.Setenv cannot run beside parallel tests.
func TestExportStageCPUFullFixture(t *testing.T) {
	dest := os.Getenv("TIDE_EXPORT_STAGE_CPU")
	if dest == "" {
		t.Skip("explicit offline fixture export only")
	}
	ctx := context.Background()
	repo, _, base, _ := gitManifestFixture(t)
	// APFS in this environment drops setgid. The test-only adapter models
	// those mode bits while retaining real native inode/bytes for canonical scans.
	native := repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()
	fs := &cpuPermissionFS{Filesystem: native, modes: map[string]os.FileMode{}}
	repo.Storer = filesystem.NewStorage(fs, cache.NewObjectLRU(0))
	config, err := repo.Config()
	cohortCheck(t, err)
	config.Core.IsBare = true
	cohortCheck(t, repo.SetConfig(config))
	project := rootArtifactProject(base.Commit)
	project.ResourceVersion = "1"
	project.Spec.StageDefaults = &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("automatic")}, Verification: &tidev1.StageVerificationPolicy{Commands: new([]string{"true"}), MaxDuration: &metav1.Duration{Duration: 720 * time.Second}, BudgetCents: new(int64(200)), MaxRepairAttempts: new(int32(0))}}
	cohortCheck(t, repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), plumbing.NewHash(base.Commit))))
	manifest, err := DefaultRootManifest(project)
	cohortCheck(t, err)
	rootRef, err := PersistDefaultRootManifest(ctx, repo, project, "Fixture", "fixture@example.invalid")
	cohortCheck(t, err)
	policy := ResolvePolicy(PolicyLayer{Policy: project.Spec.StageDefaults})
	digest, err := RootManifestDigest(project, manifest, policy)
	cohortCheck(t, err)
	pd, err := PolicyDigest(policy)
	cohortCheck(t, err)
	key := tidev1.StageRevisionKey{Revision: 1, PlanDigest: digest}
	project.Status.StageRootPending = &tidev1.StageAdmissionRecord{Key: key, Artifact: rootRef, Manifest: rootRef, ManifestDigest: rootRef.SHA256, EffectivePolicyDigest: pd, ChildMode: "stages"}
	root, err := BuildPendingStage(project, project, key, manifest.Children[0])
	cohortCheck(t, err)
	root.UID = "cpu-root"
	seal, err := MaterializationSeal(projectScope(project), projectScope(project), key, manifest, []ChildBinding{{ChildKey: "root", Scope: tidev1.ScopeRef{Kind: "Stage", Name: root.Name, UID: string(root.UID)}, Revision: 1}})
	cohortCheck(t, err)
	project.Status.StageRootAdmission = project.Status.StageRootPending.DeepCopy()
	project.Status.StageRootAdmission.Seal = seal
	project.Status.StageRootAdmission.AdmittedAt = new(metav1.NewTime(time.Unix(100, 0)))
	scheme := runtime.NewScheme()
	cohortCheck(t, tidev1.AddToScheme(scheme))
	api := &containingFixtureReader{Client: fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Project{}, &tidev1.Stage{}, &tidev1.Task{}).WithObjects(project).Build()}
	cohortCheck(t, api.Get(ctx, client.ObjectKeyFromObject(project), project))
	var stages []*tidev1.Stage
	var tasks []*tidev1.Task
	runtimeInput := syntheticNestedRuntime()
	runtimeInput.Provider = dispatch.ProviderSpec{Vendor: "openai", Model: "synthetic-cpu"}
	var plan func(*tidev1.Stage, int)
	plan = func(scope *tidev1.Stage, index int) {
		scope.Finalizers = []string{"tideproject.k8s/stage-accounting"}
		if scope.ResourceVersion == "" {
			cohortCheck(t, api.Create(ctx, scope))
		}
		cohortCheck(t, api.Get(ctx, client.ObjectKeyFromObject(scope), scope))
		stages = append(stages, scope)
		ancestry := []TaskInputAncestor{{Stage: tidev1.ScopeRef{Kind: "Stage", Name: scope.Name, UID: string(scope.UID)}, Parent: scope.Spec.ParentRef}}
		if index != 0 {
			ancestry = append([]TaskInputAncestor{{Stage: tidev1.ScopeRef{Kind: "Stage", Name: stages[0].Name, UID: string(stages[0].UID)}, Parent: projectScope(project)}}, ancestry...)
		}
		input, err := NewPlannerInput(scope, project, policy, runtimeInput.Provider, runtimeInput.Image, base.Commit, 1, runtimeInput.Caps, ancestry...)
		cohortCheck(t, err)
		scope, err = (PlannerIntentWriter{Reader: api, Status: api.Status(), Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Stage, *PlannerInput) error { return nil }}).Ensure(ctx, scope, input, 1, metav1.NewTime(time.Unix(int64(200+index*100), 0)))
		cohortCheck(t, err)
		stages[len(stages)-1] = scope
		e := scope.Status.PlannerExecution
		e.JobUID = string(scope.UID) + "-planner-job"
		e.State = "Running"
		e.DispatchStartedAt = &e.RequestedAt
		e.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: e.RequestedAt}
		mode := "tasks"
		children := []map[string]any{}
		prompts := map[string]string{}
		if index == 0 {
			mode = "stages"
			for _, k := range []string{"leaf", "empty-a", "empty-b"} {
				children = append(children, map[string]any{"childKey": k, "spec": map[string]any{"title": k, "goal": k}})
			}
		}
		if index == 1 {
			for _, k := range []string{"first", "third", "join"} {
				spec := map[string]any{"promptPath": "tasks/" + k + ".md", "declaredOutputPaths": []string{"out.txt"}, "filesTouched": []string{"out.txt"}, "verification": map[string]any{"phase": "Locked", "version": 1, "gateCommand": "test -f out.txt", "requiredArtifacts": []string{"out.txt"}}}
				if k == "join" {
					spec["executionDependencies"] = []map[string]string{{"childKey": "first", "evidence": "accepted"}, {"childKey": "third", "evidence": "accepted"}}
				}
				children = append(children, map[string]any{"childKey": k, "spec": spec})
				prompts["tasks/"+k+".md"] = "Write out.txt with qualified output"
			}
		}
		proposal := map[string]any{"version": 1, "planningMarkdown": "Synthetic CPU audit fixture", "manifest": map[string]any{"manifestVersion": 1, "childMode": mode, "children": children}, "acceptance": []map[string]string{{"id": "done", "description": "independent synthetic outcome"}}}
		if mode == "tasks" {
			proposal["taskPrompts"] = prompts
		}
		if len(children) == 0 {
			proposal["noWork"] = map[string]any{"reason": "synthetic no work", "evidenceRefs": []tidev1.StageArtifactRef{rootRef}}
		}
		raw, err := json.Marshal(proposal)
		cohortCheck(t, err)
		out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), LoopRunID: string(scope.UID), AttemptID: e.ID, CompletedAt: e.RequestedAt.Add(20 * time.Second), TerminalReason: dispatch.TerminalReasonCompleted, StageProposal: raw, Usage: dispatch.Usage{InputTokens: 1, OutputTokens: 1, EstimatedCostCents: 10}}
		output, err := (PlannerOutputWriter{Repository: repo, Stage: scope, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
		cohortCheck(t, err)
		e.Output = output
		e.State = "Completed"
		e.FinishedAt = new(metav1.NewTime(out.CompletedAt))
		e.Settled = true
		e.SettledCostCents = new(int64(10))
		cohortCheck(t, api.Status().Update(ctx, scope))
		_, err = (PlannerSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Stage) error { return nil }}).Persist(ctx, scope)
		cohortCheck(t, err)
		binding, err := (PlannerArtifactWriter{Repository: repo, Project: project, Stage: scope, Revision: 1, ExecutionID: e.ID, BaseCommit: base.Commit, Policy: policy, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}).Persist(ctx, out)
		cohortCheck(t, err)
		scope.Spec.Plan = binding
		key := tidev1.StageRevisionKey{Revision: 1, PlanDigest: binding.Digest}
		scope.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: binding.Artifact, Manifest: binding.ChildrenManifest, ManifestDigest: binding.ChildrenManifest.SHA256, EffectivePolicyDigest: pd, ChildMode: mode}
		var childStages []*tidev1.Stage
		var localTasks []*tidev1.Task
		bindings := []ChildBinding{}
		if mode == "stages" {
			raw, err := ReadGitManifest(ctx, repo, binding.ChildrenManifest, nil)
			cohortCheck(t, err)
			m, err := DecodeStageProposals(raw, func(*StageProposal) error { return nil })
			cohortCheck(t, err)
			for i, c := range m.Children {
				v, err := BuildPendingStage(project, scope, key, c)
				cohortCheck(t, err)
				v.UID = types.UID(fmt.Sprint("cpu-stage-", i))
				childStages = append(childStages, v)
				bindings = append(bindings, ChildBinding{ChildKey: c.ChildKey, Scope: tidev1.ScopeRef{Kind: "Stage", Name: v.Name, UID: string(v.UID)}, Revision: 1})
			}
			seal, err = MaterializationSeal(projectScope(project), tidev1.ScopeRef{Kind: "Stage", Name: scope.Name, UID: string(scope.UID)}, key, m, bindings)
			cohortCheck(t, err)
		} else {
			raw, err := ReadGitManifest(ctx, repo, binding.ChildrenManifest, nil)
			cohortCheck(t, err)
			m, err := DecodeTaskProposals(raw, func(*TaskProposal) error { return nil })
			cohortCheck(t, err)
			for _, c := range m.Children {
				v, err := BuildPendingTask(project, scope, key, c)
				cohortCheck(t, err)
				v.UID = types.UID("cpu-task-" + c.ChildKey)
				v.Finalizers = []string{"tideproject.k8s/stage-task-accounting"}
				cohortCheck(t, api.Create(ctx, v))
				localTasks = append(localTasks, v)
				tasks = append(tasks, v)
				bindings = append(bindings, ChildBinding{ChildKey: c.ChildKey, Scope: tidev1.ScopeRef{Kind: "Task", Name: v.Name, UID: string(v.UID)}, Revision: 1})
			}
			for i, v := range localTasks {
				v.Spec.ExecutionDependencies, err = ResolvePrerequisites(tidev1.ScopeRef{Kind: "Task", Name: v.Name, UID: string(v.UID)}, m.Children[i].Spec.ExecutionDependencies, bindings, true)
				cohortCheck(t, err)
				cohortCheck(t, api.Update(ctx, v))
			}
			seal, err = MaterializationSeal(projectScope(project), tidev1.ScopeRef{Kind: "Stage", Name: scope.Name, UID: string(scope.UID)}, key, m, bindings)
			cohortCheck(t, err)
		}
		for _, c := range childStages {
			c.Finalizers = []string{"tideproject.k8s/stage-accounting"}
			cohortCheck(t, api.Create(ctx, c))
		}
		pending := scope.Status.PendingRevision.DeepCopy()
		pending.Seal = seal
		pending.AdmittedAt = new(metav1.NewTime(e.FinishedAt.Add(time.Second)))
		cohortCheck(t, api.Update(ctx, scope))
		scope.Status.PendingRevision = pending.DeepCopy()
		scope.Status.PendingRevision.Seal = ""
		scope.Status.PendingRevision.AdmittedAt = nil
		scope.Status.AdmittedRevision = pending
		cohortCheck(t, api.Status().Update(ctx, scope))
		for i, c := range childStages {
			plan(c, i+1)
		}
		for i, task := range localTasks {
			start := int64(1000)
			if i == 2 {
				start = 1150 // accepted prerequisite terminal lower bound; no observer-poll delay
			}
			cpuExecuteAndCheckTask(t, &loopFixture{api: api, repo: repo, input: &OutcomeCheckInput{Provider: runtimeInput.Provider, Image: runtimeInput.Image, Caps: runtimeInput.Caps}}, task, start)
		}
		cohortCheck(t, api.Get(ctx, client.ObjectKeyFromObject(scope), scope))
		cpuAcceptStage(t, api, repo, scope, runtimeInput, int64(1600+(4-index)*100))
	}
	plan(root, 0)
	project.Status.Budget.CostSpentCents = 152
	project.Status.Budget.TokensSpent = 28
	cohortCheck(t, api.Status().Update(ctx, project))
	if _, err := ObserveAcceptedProject(ctx, api, repo, project); err != nil {
		t.Fatal("full synthetic Project not accepted", err)
	}
	// Export exact native bytes through the existing lossless fixture exporter.

	cohortCheck(t, os.MkdirAll(dest, 0700))
	t.Setenv("TIDE_EXPORT_VERIFICATION_COHORT", dest)
	f := &loopFixture{api: api, repo: repo, scope: root, event: &VerificationLoopEvent{Namespace: project.Namespace, Project: projectScope(project)}}
	exportVerificationLoopCohortFixture(t, f)
	objects := make([]any, 0, 1+len(stages)+len(tasks))
	objects = append(objects, project)
	for _, v := range stages {
		cohortCheck(t, api.Get(ctx, client.ObjectKeyFromObject(v), v))
		objects = append(objects, v)
	}
	for _, v := range tasks {
		cohortCheck(t, api.Get(ctx, client.ObjectKeyFromObject(v), v))
		objects = append(objects, v)
	}
	raw, err := json.Marshal(objects)
	cohortCheck(t, err)
	cohortCheck(t, os.WriteFile(filepath.Join(dest, "all-objects.json"), raw, 0600))

	catalog := map[string]string{}
	refs, err := repo.References()
	cohortCheck(t, err)
	cohortCheck(t, refs.ForEach(func(r *plumbing.Reference) error { catalog[r.Name().String()] = r.Hash().String(); return nil }))
	refs.Close()
	jobs := []batchv1.Job{}
	pods := []corev1.Pod{}
	roles := []map[string]any{}
	add := func(kind string, owner types.UID, execution any) {
		raw, err := json.Marshal(execution)
		cohortCheck(t, err)
		var e tidev1.StagePlannerExecution
		cohortCheck(t, json.Unmarshal(raw, &e))
		podID := e.JobUID + "-pod"
		started := e.DispatchStartedAt.Add(time.Second)
		finished := e.FinishedAt.Add(-time.Second)
		jobs = append(jobs, batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: e.JobName, Namespace: project.Namespace, UID: types.UID(e.JobUID)}})
		pods = append(pods, corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: podID, Namespace: project.Namespace, UID: types.UID(podID), OwnerReferences: []metav1.OwnerReference{{Kind: "Job", Name: e.JobName, UID: types.UID(e.JobUID)}}}, Status: corev1.PodStatus{Phase: corev1.PodSucceeded, ContainerStatuses: []corev1.ContainerStatus{{Name: "subagent", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{StartedAt: metav1.NewTime(started), FinishedAt: metav1.NewTime(finished)}}}}}})
		role := map[string]any{"Kind": kind, "OwnerUID": string(owner), "ID": e.ID, "JobUID": e.JobUID, "PodUID": podID, "Requested": e.RequestedAt.Unix(), "Reserved": e.Reservation.ReservedAt.Unix(), "Dispatched": e.DispatchStartedAt.Unix(), "Started": started.Unix(), "Finished": finished.Unix()}
		if kind == "executor" && owner == "cpu-task-join" {
			prereqs := []map[string]any{}
			for _, task := range tasks {
				if task.UID == "cpu-task-first" || task.UID == "cpu-task-third" {
					input, err := ReadTaskInputArtifact(ctx, repo, tidev1.ScopeRef{Kind: "Task", Name: "join", UID: string(owner)}, e.Input)
					// Use the actual immutable join input target identity.
					if err != nil {
						for _, candidate := range tasks {
							if candidate.UID == owner {
								input, err = ReadTaskInputArtifact(ctx, repo, tidev1.ScopeRef{Kind: "Task", Name: candidate.Name, UID: string(owner)}, e.Input)
							}
						}
					}
					cohortCheck(t, err)
					for _, native := range input.Prerequisites {
						if native.Prerequisite.Target.UID == string(task.UID) {
							prereqs = append(prereqs, map[string]any{"OwnerUID": string(task.UID), "ExecutionID": task.Status.StageCheckExecution.ID, "Acceptance": native.Acceptance, "IntegratedCommit": native.IntegratedCommit})
						}
					}
				}
			}
			role["Prerequisites"] = prereqs
		}
		roles = append(roles, role)
	}
	for _, v := range stages {
		add("planner", v.UID, v.Status.PlannerExecution)
		add("outcome", v.UID, v.Status.VerificationExecution)
	}
	for _, v := range tasks {
		add("executor", v.UID, v.Status.StageExecution)
		add("taskcheck", v.UID, v.Status.StageCheckExecution)
	}
	sourceBindingRaw, err := os.ReadFile("../../scripts/stage-cpu-comparison/testdata/causal-source-binding.json")
	cohortCheck(t, err)
	var sourceBinding any
	cohortCheck(t, json.Unmarshal(sourceBindingRaw, &sourceBinding))
	snapshot := map[string]any{"causalSource": sourceBinding, "project": project, "stages": stages, "tasks": tasks, "jobs": jobs, "pods": pods, "roles": roles, "catalog": catalog, "listVersion": "synthetic-pinned-list"}
	raw, err = json.Marshal(snapshot)
	cohortCheck(t, err)
	cohortCheck(t, os.WriteFile(filepath.Join(dest, "snapshot.json"), raw, 0600))

}

// Synthetic mode semantics only; real byte storage and inode identity remain.
type cpuPermissionFS struct {
	billy.Filesystem
	modes map[string]os.FileMode
}
type cpuPermissionInfo struct {
	os.FileInfo
	mode os.FileMode
}

func (i cpuPermissionInfo) Mode() os.FileMode { return i.mode }
func (f *cpuPermissionFS) Chmod(path string, mode os.FileMode) error {
	changer := f.Filesystem.(interface {
		Chmod(string, os.FileMode) error
	})
	if err := changer.Chmod(path, mode); err != nil {
		return err
	}
	f.modes[path] = mode
	return nil
}
func (f *cpuPermissionFS) Lstat(path string) (os.FileInfo, error) {
	info, err := f.Filesystem.Lstat(path)
	if err != nil {
		return nil, err
	}
	if mode, ok := f.modes[path]; ok {
		return cpuPermissionInfo{info, mode}, nil
	}
	return info, nil
}
