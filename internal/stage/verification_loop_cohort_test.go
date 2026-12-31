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
	"fmt"
	"slices"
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

func cohortCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// This is a fresh native Git cohort with synthetic API charge acknowledgements,
// Job identities and authority callbacks. No worker, Lease or Project debit is
// claimed; the complete admitted batch and retained role evidence are real.
func newRepairCohortFixture(t *testing.T, repairLimits ...int32) (*loopFixture, *tidev1.Project) {
	t.Helper()
	ctx := context.Background()
	repo, _, base, _ := gitManifestFixture(t)
	config, err := repo.Config()
	cohortCheck(t, err)
	config.Core.IsBare = true
	cohortCheck(t, repo.SetConfig(config))
	project := rootArtifactProject(base.Commit)
	project.ResourceVersion = "1"
	repairLimit := int32(2)
	if len(repairLimits) != 0 {
		repairLimit = repairLimits[0]
	}
	project.Spec.StageDefaults = &tidev1.StagePolicy{Verification: &tidev1.StageVerificationPolicy{MaxRepairAttempts: new(repairLimit), Commands: new([]string{"true"}), RequiredArtifacts: new([]string{})}}
	if len(repairLimits) > 1 {
		project.Spec.StageDefaults.Verification.BudgetCents = new(int64(repairLimits[1]))
	}
	// The run branch already holds accepted work, so the commit an evaluation
	// judges is not the Project base.
	accepted, _ := candidateCommitFixture(t, repo, base.Commit, "earlier-accepted-work")
	cohortCheck(t, repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), plumbing.NewHash(accepted))))
	rootManifest, err := DefaultRootManifest(project)
	cohortCheck(t, err)
	rootRef, err := PersistDefaultRootManifest(ctx, repo, project, "Cohort", "cohort@example.invalid")
	cohortCheck(t, err)
	policy := ResolvePolicy(PolicyLayer{Policy: project.Spec.StageDefaults})
	digest, err := RootManifestDigest(project, rootManifest, policy)
	cohortCheck(t, err)
	policyDigest, err := PolicyDigest(policy)
	cohortCheck(t, err)
	key := tidev1.StageRevisionKey{Revision: 1, PlanDigest: digest}
	project.Status.StageRootPending = &tidev1.StageAdmissionRecord{Key: key, Artifact: rootRef, Manifest: rootRef, ManifestDigest: rootRef.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: childModeStages}
	scope, err := BuildPendingStage(project, project, key, rootManifest.Children[0])
	cohortCheck(t, err)
	scope.UID, scope.ResourceVersion, scope.Finalizers = "cohort-stage-uid", "2", []string{"tideproject.k8s/stage-accounting"}
	seal, err := MaterializationSeal(projectScope(project), projectScope(project), key, rootManifest, []ChildBinding{{ChildKey: "root", Scope: tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, Revision: 1}})
	cohortCheck(t, err)
	project.Status.StageRootAdmission = project.Status.StageRootPending.DeepCopy()
	project.Status.StageRootAdmission.Seal, project.Status.StageRootAdmission.AdmittedAt = seal, new(metav1.NewTime(time.Unix(100, 0)))
	manifest, err := json.Marshal(&ChildManifest[TaskProposal]{ManifestVersion: 1, ChildMode: childModeTasks, Children: []ManifestChild[TaskProposal]{}})
	cohortCheck(t, err)
	wire := plannerProposalWire{Version: 1, PlanningMarkdown: "Existing work is proposed as sufficient", Manifest: manifest, Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "goal", Description: "The requested outcome is present"}}, NoWork: &tidev1.StageNoWork{Reason: "Existing work appears sufficient", EvidenceRefs: []tidev1.StageArtifactRef{rootRef}}}
	raw, err := json.Marshal(wire)
	cohortCheck(t, err)
	planOut := plannerEnvelopeFixture(t)
	planOut.StageProposal = raw
	plan, err := (PlannerArtifactWriter{Repository: repo, Project: project, Stage: scope, Revision: 1, ExecutionID: "cohort-original-plan", BaseCommit: base.Commit, Policy: policy, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}).Persist(ctx, planOut)
	cohortCheck(t, err)
	scope.Spec.Plan = plan
	installCohortAdmission(t, scope, project, policy, nil, repo)
	scheme := runtime.NewScheme()
	cohortCheck(t, tidev1.AddToScheme(scheme))
	api := &containingFixtureReader{Client: fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Project{}, &tidev1.Stage{}, &tidev1.Task{}).WithObjects(project, scope).Build()}
	cohortCheck(t, api.Get(ctx, client.ObjectKeyFromObject(scope), scope))
	cohortCheck(t, api.Get(ctx, client.ObjectKeyFromObject(project), project))
	input, err := NewOutcomeCheckInput(ctx, api, repo, scope, dispatch.ProviderSpec{Vendor: "openai", Model: "cohort"}, "example.invalid/cohort@sha256:"+strings.Repeat("a", 64), dispatch.Caps{WallClockSeconds: 60, Iterations: 5, InputTokens: 1000, OutputTokens: 1000})
	cohortCheck(t, err)
	ref, err := (OutcomeCheckInputWriter{Reader: api, Repository: repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput) error { return nil }}).Persist(ctx, scope, input)
	cohortCheck(t, err)
	e, err := NewOutcomeExecution(scope, ref, input.Subject.Admission.Key, 1, metav1.NewTime(time.Unix(1000, 0)))
	cohortCheck(t, err)
	scope.Status.VerificationExecution = e
	cohortCheck(t, api.Status().Update(ctx, scope))
	event, err := NewVerificationLoopEvent(scope)
	cohortCheck(t, err)
	f := &loopFixture{api: api, repo: repo, scope: scope, input: input, event: event, writer: VerificationLoopWriter{Reader: api, Repository: repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Stage, *VerificationLoopEvent) error { return nil }}}
	f.started = e.DeepCopy()
	f.started.State, f.started.JobUID, f.started.DispatchStartedAt = plannerRunning, "cohort-first-evaluation-job", &e.RequestedAt
	f.started.Reservation = &tidev1.StagePlannerReservation{Cents: 5, ReservedAt: e.RequestedAt}
	f.out = cohortOutcomeOutput(t, repo, input, f.started, dispatch.VerdictRepairable, 2000, 5)
	f.output = OutcomeOutputWriter{Repository: repo, Stage: scope, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", CheckCurrent: func(context.Context) error { return nil }}
	_, err = f.writer.Append(ctx, scope, event)
	cohortCheck(t, err)
	settleLoopFixture(t, f, f.started, f.out, false)
	return f, project
}

func installCohortAdmission(t *testing.T, scope *tidev1.Stage, project *tidev1.Project, policy ResolvedPolicy, tasks []*tidev1.Task, repo *gogit.Repository) {
	t.Helper()
	plan := scope.Spec.Plan
	raw, err := ReadGitManifest(context.Background(), repo, plan.ChildrenManifest, nil)
	cohortCheck(t, err)
	manifest, err := DecodeTaskProposals(raw, func(*TaskProposal) error { return nil })
	cohortCheck(t, err)
	key := tidev1.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}
	policyDigest, err := PolicyDigest(policy)
	cohortCheck(t, err)
	scope.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: plan.Artifact, Manifest: plan.ChildrenManifest, ManifestDigest: plan.ChildrenManifest.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: childModeTasks}
	if len(tasks) != len(manifest.Children) {
		scope.Status.AdmittedRevision = nil
		return
	}
	bindings := make([]ChildBinding, len(tasks))
	for i, task := range tasks {
		bindings[i] = ChildBinding{ChildKey: task.Spec.StageRef.ChildKey, Scope: tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, Revision: plan.Revision}
	}
	seal, err := MaterializationSeal(projectScope(project), tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, key, manifest, bindings)
	cohortCheck(t, err)
	scope.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, Artifact: plan.Artifact, Manifest: plan.ChildrenManifest, ManifestDigest: plan.ChildrenManifest.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: childModeTasks}
	scope.Status.AdmittedRevision = scope.Status.PendingRevision.DeepCopy()
	scope.Status.AdmittedRevision.Seal, scope.Status.AdmittedRevision.AdmittedAt = seal, new(metav1.NewTime(time.Unix(100, 0)))
}

func cohortOutcomeOutput(t *testing.T, repo *gogit.Repository, input *OutcomeCheckInput, e *tidev1.StageOutcomeExecution, verdict dispatch.Verdict, completed, cost int64) dispatch.EnvelopeOut {
	t.Helper()
	envelope, err := input.Envelope(e)
	cohortCheck(t, err)
	r := &dispatch.StageOutcomeCheckResult{StageOutcomeCheckContext: *envelope.StageOutcomeCheck, JobUID: e.JobUID, CheckedCommit: input.Subject.BaseCommit, Criteria: []dispatch.StageOutcomeCriterionResult{}, Artifacts: []dispatch.StageTaskArtifactCheck{}}
	for _, c := range input.Subject.Scope.PriorPlan.Acceptance {
		r.Criteria = append(r.Criteria, dispatch.StageOutcomeCriterionResult{ID: c.ID, Verdict: verdict, Reason: "Independent exact criterion judgment"})
	}
	for _, command := range envelope.Verify.Commands {
		r.Commands = append(r.Commands, dispatch.StageTaskCommandResult{Command: command})
	}
	if r.IntegrationGate != nil {
		r.IntegrationGateResult = &dispatch.StageTaskCommandResult{Command: *r.IntegrationGate}
	}
	if input.Subject.Scope.PriorPlan.NoWork != nil {
		r.NoWork = &dispatch.StageOutcomeNoWorkResult{Verdict: verdict, Reason: "Independent exact no-work judgment"}
	}
	commit, err := repo.CommitObject(plumbing.NewHash(r.CheckedCommit))
	cohortCheck(t, err)
	for _, path := range envelope.Verify.RequiredArtifacts {
		file, err := commit.File(path)
		cohortCheck(t, err)
		raw, err := file.Contents()
		cohortCheck(t, err)
		r.Artifacts = append(r.Artifacts, dispatch.StageTaskArtifactCheck{Path: path, SHA256: plannerInputDigest([]byte(raw))})
	}
	return dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: input.Subject.Stage.UID, LoopRunID: input.Subject.Stage.UID, AttemptID: e.ID, CompletedAt: time.Unix(completed, 0), TerminalReason: dispatch.TerminalReasonCompleted, Git: &dispatch.GitOutput{HeadSHA: r.CheckedCommit}, Verdict: &dispatch.GateDecision{Verdict: verdict}, StageOutcomeCheck: r, Usage: dispatch.Usage{EstimatedCostCents: cost}}
}

func appendCohortMember(t *testing.T, f *loopFixture, member VerificationLoopMember) {
	t.Helper()
	ctx := context.Background()
	loop, err := ReadVerificationLoop(ctx, f.repo, f.event.Namespace, f.event.Project, f.event.Stage, f.event.LoopID)
	cohortCheck(t, err)
	event := &VerificationLoopEvent{Version: 1, Namespace: f.event.Namespace, Project: f.event.Project, Stage: f.event.Stage, LoopID: f.event.LoopID, Sequence: len(loop.events) + 1, Previous: new(loop.artifacts[len(loop.artifacts)-1]), Member: member}
	_, err = f.writer.Append(ctx, f.scope, event)
	cohortCheck(t, err)
}

func prepareRepairCohortTask(t *testing.T) (*loopFixture, *tidev1.Task) {
	t.Helper()
	ctx := context.Background()
	f, project := newRepairCohortFixture(t, 2, 53)
	input, err := NewPlannerInput(f.scope, project, f.input.Subject.Policy, f.input.Provider, f.input.Image, f.input.Subject.BaseCommit, 2, f.input.Caps)
	cohortCheck(t, err)
	input.Repair = &PlannerRepair{LoopID: f.event.LoopID, Outcome: *f.scope.Status.VerificationExecution.Output, Findings: []dispatch.RepairFinding{{Severity: "blocker", Summary: "The outcome is incomplete"}}}
	f.scope, err = (PlannerIntentWriter{Reader: f.api, Status: f.api.Status(), Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Stage, *PlannerInput) error { return nil }}).Ensure(ctx, f.scope, input, 1, metav1.NewTime(time.Unix(2100, 0)))
	cohortCheck(t, err)
	e := f.scope.Status.PlannerExecution
	appendCohortMember(t, f, VerificationLoopMember{Role: "planner", Owner: f.event.Stage, ID: e.ID, Input: e.Input, Attempt: e.Attempt, RequestedAt: e.RequestedAt, RepairOf: f.event.LoopID})
	e.State, e.JobUID, e.DispatchStartedAt = plannerRunning, "cohort-repair-planner-job", &e.RequestedAt
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 7, ReservedAt: e.RequestedAt}
	out := plannerEnvelopeFixture(t)
	out.TaskUID, out.LoopRunID, out.AttemptID = string(f.scope.UID), string(f.scope.UID), e.ID
	out.CompletedAt, out.Usage = time.Unix(2200, 0), dispatch.Usage{EstimatedCostCents: 7}
	output, err := (PlannerOutputWriter{Repository: f.repo, Stage: f.scope, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	cohortCheck(t, err)
	e.Output, e.State, e.FinishedAt, e.Settled, e.SettledCostCents = output, plannerCompleted, new(metav1.NewTime(out.CompletedAt)), true, new(int64(7))
	cohortCheck(t, f.api.Status().Update(ctx, f.scope))
	_, err = (PlannerSettlementWriter{Reader: f.api, Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Stage) error { return nil }}).Persist(ctx, f.scope)
	cohortCheck(t, err)
	plan, err := (PlannerArtifactWriter{Repository: f.repo, Project: project, Stage: f.scope, Revision: 2, ExecutionID: e.ID, BaseCommit: input.BaseCommit, Policy: input.Policy, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", CheckCurrent: func(context.Context) error { return nil }, Validate: func(*PlannerProposal) error { return nil }}).Persist(ctx, out)
	cohortCheck(t, err)
	f.scope.Spec.Plan = plan
	raw, err := ReadGitManifest(ctx, f.repo, plan.ChildrenManifest, nil)
	cohortCheck(t, err)
	manifest, err := DecodeTaskProposals(raw, func(*TaskProposal) error { return nil })
	cohortCheck(t, err)
	installCohortAdmission(t, f.scope, project, input.Policy, nil, f.repo)
	f.scope.Status.AdmittedRevision = nil
	task, err := BuildPendingTask(project, f.scope, f.scope.Status.PendingRevision.Key, manifest.Children[0])
	cohortCheck(t, err)
	task.UID = "cohort-repair-task-uid"
	task.Finalizers = []string{"fixture/accounting"}
	cohortCheck(t, f.api.Create(ctx, task))
	installCohortAdmission(t, f.scope, project, input.Policy, []*tidev1.Task{task}, f.repo)
	cohortCheck(t, f.api.Update(ctx, f.scope))
	// Spec updates return the server's prior status. Build the new admitted
	// record after that boundary, then publish it through the status subresource.
	installCohortAdmission(t, f.scope, project, input.Policy, []*tidev1.Task{task}, f.repo)
	cohortCheck(t, f.api.Status().Update(ctx, f.scope))
	return f, task
}

func retainedRepairCohortFixture(t *testing.T) *loopFixture {
	t.Helper()
	ctx := context.Background()
	f, task := prepareRepairCohortTask(t)
	plannerID := f.scope.Status.PlannerExecution.ID
	cohortExecuteAndCheckTask(t, f, task, plannerID)
	second, err := NewOutcomeCheckInput(ctx, f.api, f.repo, f.scope, f.input.Provider, f.input.Image, f.input.Caps)
	cohortCheck(t, err)
	ref, err := (OutcomeCheckInputWriter{Reader: f.api, Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput) error { return nil }}).Persist(ctx, f.scope, second)
	cohortCheck(t, err)
	next, err := NewOutcomeExecution(f.scope, ref, second.Subject.Admission.Key, 2, metav1.NewTime(time.Unix(2700, 0)))
	cohortCheck(t, err)
	f.scope.Status.VerificationExecution = next
	cohortCheck(t, f.api.Status().Update(ctx, f.scope))
	next = f.scope.Status.VerificationExecution
	appendCohortMember(t, f, VerificationLoopMember{Role: verificationLoopOutcome, Owner: f.event.Stage, ID: next.ID, Input: next.Input, Attempt: next.Attempt, RequestedAt: next.RequestedAt, RepairOf: f.event.LoopID, PlannerID: plannerID})
	next.State, next.JobUID, next.DispatchStartedAt = plannerRunning, "cohort-second-evaluation-job", &next.RequestedAt
	next.Reservation = &tidev1.StagePlannerReservation{Cents: 17, ReservedAt: next.RequestedAt}
	settleLoopFixture(t, f, next, cohortOutcomeOutput(t, f.repo, second, next, dispatch.VerdictApproved, 2800, 17), false)
	loop, err := ReadVerificationLoop(ctx, f.repo, f.event.Namespace, f.event.Project, f.event.Stage, f.event.LoopID)
	cohortCheck(t, err)
	if len(loop.Members()) != 5 {
		t.Fatal("repair cohort lost an execution member")
	}
	cost, err := loop.SettledCost(ctx, f.repo)
	cohortCheck(t, err)
	if cost != 53 {
		t.Fatal("repair cohort did not retain exact role charges", cost)
	}
	return f
}

func TestVerificationLoopRepairCohortRetainsAllRoleCharges(t *testing.T) {
	t.Parallel()
	f := retainedRepairCohortFixture(t)
	exportVerificationLoopCohortFixture(t, f)
}

func TestVerificationLoopNoWorkEvidenceRetainsBytes(t *testing.T) {
	t.Parallel()
	f, _ := newRepairCohortFixture(t)
	input, err := ReadOutcomeCheckInputArtifact(context.Background(), f.repo, f.event.Stage, f.event.Member.Input)
	cohortCheck(t, err)
	if len(input.Subject.Evidence) != 1 || len(input.Subject.Evidence[0].Bytes) == 0 || input.Subject.Scope.PriorPlan.NoWork == nil {
		t.Fatal("no-work evaluation lost pinned evidence bytes")
	}
	if plannerInputDigest(input.Subject.Evidence[0].Bytes) != input.Subject.Evidence[0].Artifact.SHA256 {
		t.Fatal("no-work evidence bytes changed after retained roundtrip")
	}
}

func cohortExecuteAndCheckTask(t *testing.T, f *loopFixture, task *tidev1.Task, plannerID string) {
	t.Helper()
	ctx := context.Background()
	input, err := NewTaskInput(ctx, f.api, f.repo, task, f.input.Provider, f.input.Image, f.input.Caps)
	cohortCheck(t, err)
	ref, err := (TaskInputWriter{Reader: f.api, Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskInput) error { return nil }}).Persist(ctx, task, input)
	cohortCheck(t, err)
	e, err := NewTaskExecution(task, ref, 1, metav1.NewTime(time.Unix(2300, 0)))
	cohortCheck(t, err)
	task.Status.StageExecution = e
	cohortCheck(t, f.api.Status().Update(ctx, task))
	e = task.Status.StageExecution
	owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
	appendCohortMember(t, f, VerificationLoopMember{Role: "executor", Owner: owner, ID: e.ID, Input: e.Input, Attempt: e.Attempt, RequestedAt: e.RequestedAt, RepairOf: f.event.LoopID, PlannerID: plannerID})
	e.State, e.JobUID, e.DispatchStartedAt = plannerRunning, "cohort-executor-job", &e.RequestedAt
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 11, ReservedAt: e.RequestedAt}
	candidate, digest := acceptanceCandidateFixture(t, f.repo, input.BaseCommit)
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: e.ID, CompletedAt: time.Unix(2400, 0), TerminalReason: dispatch.TerminalReasonCompleted, Git: &dispatch.GitOutput{HeadSHA: candidate}, Usage: dispatch.Usage{EstimatedCostCents: 11}}
	output, err := (TaskOutputWriter{Repository: f.repo, Task: task, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	cohortCheck(t, err)
	e.Output, e.State, e.FinishedAt, e.Settled, e.SettledCostCents = output, plannerCompleted, new(metav1.NewTime(out.CompletedAt)), true, new(int64(11))
	cohortCheck(t, f.api.Status().Update(ctx, task))
	_, err = (TaskSettlementWriter{Reader: f.api, Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task)
	cohortCheck(t, err)
	cohortCheck(t, f.repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(input.Branch), plumbing.NewHash(candidate))))
	check, err := NewTaskCheckInput(ctx, f.repo, task, input.BaseCommit, input.Provider, input.Image, input.Caps)
	cohortCheck(t, err)
	task, err = (TaskCheckIntentWriter{Reader: f.api, Status: f.api.Status(), Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskCheckInput) error { return nil }}).Ensure(ctx, task, check, 1, metav1.NewTime(time.Unix(2500, 0)))
	cohortCheck(t, err)
	c := task.Status.StageCheckExecution
	appendCohortMember(t, f, VerificationLoopMember{Role: verificationLoopTaskCheck, Owner: owner, ID: c.ID, Input: c.Input, Attempt: c.Attempt, RequestedAt: c.RequestedAt, RepairOf: f.event.LoopID, PlannerID: plannerID, ExecutorID: e.ID})
	c.State, c.JobUID, c.DispatchStartedAt = plannerRunning, "cohort-task-check-job", &c.RequestedAt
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
	checked := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), LoopRunID: string(task.UID), AttemptID: c.ID, CompletedAt: time.Unix(2600, 0), TerminalReason: dispatch.TerminalReasonCompleted, Git: &dispatch.GitOutput{HeadSHA: candidate}, Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}, StageTaskCheck: result, Usage: dispatch.Usage{EstimatedCostCents: 13}}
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
}

// A Stage repair edits the work its evaluation judged. The Project base does not
// hold that work, so a Task that started there could not find it.
func TestStageRepairWorkStartsFromJudgedCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, task := prepareRepairCohortTask(t)
	ancestry, err := ReadTaskAncestry(ctx, f.api, task)
	cohortCheck(t, err)
	judged := f.input.Subject.BaseCommit
	if judged == ancestry.Project.Status.Git.BaseSHA {
		t.Fatal("the fixture judged the Project base, which proves nothing")
	}
	input, err := NewTaskInput(ctx, f.api, f.repo, task, f.input.Provider, f.input.Image, f.input.Caps)
	cohortCheck(t, err)
	if input.BaseCommit != judged || input.StartCommit() != judged {
		t.Fatalf("repair Task starts from %s, want the judged commit %s", input.StartCommit(), judged)
	}
	child := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: task.Namespace, Name: "child", UID: "child-uid"}}
	nested := &Ancestry{Project: ancestry.Project, Stages: append(slices.Clone(ancestry.Stages), child)}
	for name, plan := range map[string]*tidev1.StagePlanBinding{"unplanned": nil, "first plan": {Revision: 1, Artifact: tidev1.StageArtifactRef{ExecutionID: "child-planner"}}, "supplied plan": {Revision: 2}} {
		child.Spec.Plan = plan
		if base, _, err := taskExecutionBase(ctx, f.api, f.repo, &tidev1.Task{}, nested); err != nil || base != judged {
			t.Fatalf("%s: a Task of a Stage that a repair planned starts from %s, %v, want %s", name, base, err, judged)
		}
	}
	child.Spec.Plan = &tidev1.StagePlanBinding{Revision: 2, Artifact: tidev1.StageArtifactRef{ExecutionID: "absent-planner"}}
	if base, _, err := taskExecutionBase(ctx, f.api, f.repo, &tidev1.Task{}, nested); err == nil || base != "" {
		t.Fatalf("a plan without its planner receipt selected base %s, %v", base, err)
	}
}

// A rescope replaces the plan, not the run branch: what the old revision
// integrated stays there. A replacement that started from the Project base would
// not find the work it corrects, and its edits would conflict with it.
func TestRescopedWorkStartsFromWhatItReplaces(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	replace := func(scope *tidev1.Stage) *tidev1.Stage {
		next := scope.DeepCopy()
		key := tidev1.StageRevisionKey{Revision: scope.Spec.Plan.Revision, PlanDigest: scope.Spec.Plan.Digest}
		next.Spec.Plan = &tidev1.StagePlanBinding{Revision: key.Revision + 1}
		next.Status.Superseded = []tidev1.SupersededStageRevision{{Request: tidev1.StageRescope{From: key, ToRevision: key.Revision + 1}, Admission: tidev1.StageAdmissionRecord{Key: key, Seal: strings.Repeat("a", 64)}}}
		return next
	}
	start := func(t *testing.T, f *loopFixture, project *tidev1.Project, scope *tidev1.Stage) string {
		t.Helper()
		base, _, err := taskExecutionBase(ctx, f.api, f.repo, &tidev1.Task{}, &Ancestry{Project: project, Stages: []*tidev1.Stage{scope}})
		cohortCheck(t, err)
		// A Stage below it plans from the same work.
		child := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: scope.Namespace, Name: "child", UID: "child-uid"}}
		planned, err := PlanningBase(ctx, f.api, f.repo, &Ancestry{Project: project, Stages: []*tidev1.Stage{scope, child}})
		cohortCheck(t, err)
		if planned != base {
			t.Fatalf("a nested planner starts from %s and its executors from %s", planned, base)
		}
		return base
	}
	t.Run("evaluated", func(t *testing.T) {
		t.Parallel()
		f, project := newRepairCohortFixture(t)
		judged := f.input.Subject.BaseCommit
		if judged == project.Status.Git.BaseSHA {
			t.Fatal("the fixture judged the Project base, which proves nothing")
		}
		if base := start(t, f, project, replace(f.scope)); base != judged {
			t.Fatalf("replacement starts from %s, want the evaluated work %s", base, judged)
		}
	})
	t.Run("accepted since the last evaluation", func(t *testing.T) {
		t.Parallel()
		f, task := prepareRepairCohortTask(t)
		cohortExecuteAndCheckTask(t, f, task, f.scope.Status.PlannerExecution.ID)
		cohortCheck(t, f.api.Get(ctx, client.ObjectKeyFromObject(task), task))
		ancestry, err := ReadTaskAncestry(ctx, f.api, task)
		cohortCheck(t, err)
		_, accepted, err := ReadTaskAcceptance(ctx, f.repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, task.Status.StageExecution.ID)
		cohortCheck(t, err)
		if accepted.Integration.IntegratedCommit == f.input.Subject.BaseCommit {
			t.Fatal("the fixture integrated nothing after the evaluation, which proves nothing")
		}
		if base := start(t, f, ancestry.Project, replace(f.scope)); base != accepted.Integration.IntegratedCommit {
			t.Fatalf("replacement starts from %s, want the accepted Task's %s", base, accepted.Integration.IntegratedCommit)
		}
	})
	t.Run("a Task that failed", func(t *testing.T) {
		t.Parallel()
		f, task := prepareRepairCohortTask(t)
		id := "tide-stage-task-" + strings.Repeat("a", 40)
		task.Status.StageExecution = &tidev1.StageTaskExecution{ID: id, JobName: id, State: "Failed"}
		cohortCheck(t, f.api.Status().Update(ctx, task))
		ancestry, err := ReadTaskAncestry(ctx, f.api, task)
		cohortCheck(t, err)
		if base := start(t, f, ancestry.Project, replace(f.scope)); base != f.input.Subject.BaseCommit {
			t.Fatalf("replacement starts from %s, want the evaluated work %s", base, f.input.Subject.BaseCommit)
		}
	})
	// The replacement's own Tasks must not move the start of their siblings: a
	// running Task would no longer match the input it was started with.
	t.Run("delivered by the replacement itself", func(t *testing.T) {
		t.Parallel()
		f := retainedRepairCohortFixture(t)
		latest, err := ReadOutcomeExecutionInput(ctx, f.repo, f.scope)
		cohortCheck(t, err)
		judged, later := f.input.Subject.BaseCommit, latest.Subject.BaseCommit
		if judged == later || f.scope.Spec.Plan.Revision != 2 {
			t.Fatal("the fixture delivered nothing in revision 2, which proves nothing")
		}
		var project tidev1.Project
		cohortCheck(t, f.api.Get(ctx, client.ObjectKey{Namespace: f.scope.Namespace, Name: f.scope.Spec.ProjectRef.Name}, &project))
		first := f.scope.DeepCopy()
		first.Spec.Plan.Revision = 1
		if base := start(t, f, &project, replace(first)); base != judged {
			t.Fatalf("revision 2 starts from %s, want what revision 1 left, %s", base, judged)
		}
		if base := start(t, f, &project, replace(f.scope)); base != later {
			t.Fatalf("revision 3 starts from %s, want what revision 2 left, %s", base, later)
		}
	})
	t.Run("nothing to build on", func(t *testing.T) {
		t.Parallel()
		f, project := newRepairCohortFixture(t)
		scope := replace(f.scope)
		scope.UID = "another-stage"
		if base := start(t, f, project, scope); base != project.Status.Git.BaseSHA {
			t.Fatalf("replacement of unstarted work starts from %s, want the Project base", base)
		}
	})
}

func TestVerificationLoopRepairTaskMustMatchPlannerProposal(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"valid", "files", "outputs", "shared context", "prompt bytes", "child key"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f, task := prepareRepairCohortTask(t)
			input, err := NewTaskInput(ctx, f.api, f.repo, task, f.input.Provider, f.input.Image, f.input.Caps)
			cohortCheck(t, err)
			switch fault {
			case "files":
				input.Spec.FilesTouched = []string{"rogue.go"}
			case "outputs":
				input.Spec.DeclaredOutputPaths = []string{"rogue.txt"}
			case "shared context":
				input.Spec.SharedContext = "Unplanned instructions"
			case "prompt bytes":
				input.Prompt = "Unplanned instructions"
				input.PromptRef.SHA256 = plannerInputDigest([]byte(input.Prompt))
			case "child key":
				input.Spec.StageRef.ChildKey = "rogue"
			}
			raw, err := encodeTaskInput(input)
			cohortCheck(t, err)
			// Deliberately corrupt retained evidence through the low-level fixture
			// writer. No current admission callback approves this altered snapshot.
			ref, err := (TaskInputWriter{Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid"}).persist(ctx, input, raw, func() error { return nil })
			cohortCheck(t, err)
			e, err := NewTaskExecution(verificationLoopTask(input), ref, 1, metav1.NewTime(time.Unix(2300, 0)))
			cohortCheck(t, err)
			loop, err := ReadVerificationLoop(ctx, f.repo, f.event.Namespace, f.event.Project, f.event.Stage, f.event.LoopID)
			cohortCheck(t, err)
			event := *f.event
			event.Sequence, event.Previous = len(loop.events)+1, &loop.artifacts[len(loop.artifacts)-1]
			event.Member = VerificationLoopMember{Role: "executor", Owner: input.Task, ID: e.ID, Input: e.Input, Attempt: e.Attempt, RequestedAt: e.RequestedAt, RepairOf: f.event.LoopID, PlannerID: f.scope.Status.PlannerExecution.ID}
			err = validateVerificationLoopNext(ctx, f.repo, loop, &event)
			if (err == nil) != (fault == "valid") {
				t.Fatal("repair Task proposal association", fault, err)
			}
		})
	}
}

func TestVerificationLoopRepairCohortHoldsEachMissingCharge(t *testing.T) {
	t.Parallel()
	f := retainedRepairCohortFixture(t)
	for index, role := range []string{"first outcome", "planner", "executor", "task-check", "second outcome"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			repo := copyEvidenceRepo(t, f.repo)
			loop, err := ReadVerificationLoop(context.Background(), repo, f.event.Namespace, f.event.Project, f.event.Stage, f.event.LoopID)
			cohortCheck(t, err)
			m := loop.events[index].Member
			var name plumbing.ReferenceName
			switch m.Role {
			case verificationLoopOutcome:
				name = outcomeSettlementReference(m.Owner.UID, m.ID)
			case "planner":
				name = plannerSettlementReference(m.Owner.UID, m.ID)
			case "executor":
				name = taskSettlementReference(m.Owner.UID, m.ID)
			case verificationLoopTaskCheck:
				name = taskCheckSettlementReference(m.Owner.UID, m.ID)
			}
			cohortCheck(t, repo.Storer.RemoveReference(name))
			if cost, err := loop.SettledCost(context.Background(), repo); err == nil || cost != 0 {
				t.Fatal("missing role charge was treated as settled cost", role, cost, err)
			}
		})
	}
}

func TestVerificationLoopOriginalZeroRepairLimitHoldsPlanner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, project := newRepairCohortFixture(t, 0)
	// Raising the current desired limit cannot rewrite the original loop input.
	project.Spec.StageDefaults.Verification.MaxRepairAttempts = new(int32(5))
	cohortCheck(t, f.api.Update(ctx, project))
	input, err := NewPlannerInput(f.scope, project, f.input.Subject.Policy, f.input.Provider, f.input.Image, f.input.Subject.BaseCommit, 2, f.input.Caps)
	cohortCheck(t, err)
	f.scope, err = (PlannerIntentWriter{Reader: f.api, Status: f.api.Status(), Repository: f.repo, AuthorName: "Cohort", AuthorEmail: "cohort@example.invalid", Check: func(context.Context, *tidev1.Stage, *PlannerInput) error { return nil }}).Ensure(ctx, f.scope, input, 1, metav1.NewTime(time.Unix(2100, 0)))
	cohortCheck(t, err)
	loop, err := ReadVerificationLoop(ctx, f.repo, f.event.Namespace, f.event.Project, f.event.Stage, f.event.LoopID)
	cohortCheck(t, err)
	event := *f.event
	event.Sequence, event.Previous = 2, &loop.artifacts[0]
	e := f.scope.Status.PlannerExecution
	event.Member = VerificationLoopMember{Role: "planner", Owner: f.event.Stage, ID: e.ID, Input: e.Input, Attempt: e.Attempt, RequestedAt: e.RequestedAt, RepairOf: f.event.LoopID}
	ref, err := f.writer.Append(ctx, f.scope, &event)
	if err == nil || ref != nil {
		t.Fatal("changed desired policy bypassed original zero-repair limit", err)
	}
	loop, err = ReadVerificationLoop(ctx, f.repo, f.event.Namespace, f.event.Project, f.event.Stage, f.event.LoopID)
	cohortCheck(t, err)
	if len(loop.Members()) != 1 || e.Reservation != nil || e.JobUID != "" {
		t.Fatal("held repair changed original membership or financial intent")
	}
}

// Prepare all five executions and verify the original charges once per table.
// Each case rereads the complete ledger from its own writable copy before
// removing any evidence or rewinding status.
func prepareRepairMembership(t *testing.T) func(*testing.T) (*loopFixture, *VerificationLoop) {
	t.Helper()
	seed := retainedRepairCohortFixture(t)
	copyFixture := prepareOutcomeCopies(t, seed.api, seed.repo, seed.scope)
	return func(t *testing.T) (*loopFixture, *VerificationLoop) {
		t.Helper()
		api, repo, scope := copyFixture(t)
		writer := seed.writer
		writer.Reader, writer.Repository = api, repo
		event := *seed.event
		loop, err := ReadVerificationLoop(context.Background(), repo, event.Namespace, event.Project, event.Stage, event.LoopID)
		cohortCheck(t, err)
		return &loopFixture{api: api, repo: repo, scope: scope, writer: writer, event: &event}, loop
	}
}

// Rewind only the synthetic API publication and loop membership. Native output
// or settlement remains, modeling interrupted observation/reconstruction. Such
// evidence must never allow a previously absent member to be appended late.
func TestVerificationLoopRejectsLateRepairMembership(t *testing.T) {
	t.Parallel()
	fixture := prepareRepairMembership(t)
	for index, role := range []string{"planner", "executor", "task-check", "outcome"} {
		for _, evidence := range []string{"output", "archive"} {
			t.Run(role+"/"+evidence, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				f, loop := fixture(t)
				event := loop.events[index+1]
				for n := event.Sequence; n <= len(loop.events); n++ {
					cohortCheck(t, f.repo.Storer.RemoveReference(verificationLoopReference(event.Stage.UID, event.LoopID, n)))
				}
				var output, archive plumbing.ReferenceName
				var receipt *tidev1.StagePlannerExecution
				if event.Member.Owner.Kind == kindStage {
					if role == "planner" {
						receipt = f.scope.Status.PlannerExecution
						output = retainedOutputReference(plannerOutputScope(f.scope))
						archive = plannerSettlementReference(event.Stage.UID, event.Member.ID)
					} else {
						receipt = &f.scope.Status.VerificationExecution.StagePlannerExecution
						scope, err := outcomeOutputScope(f.scope)
						cohortCheck(t, err)
						output = retainedOutputReference(scope)
						archive = outcomeSettlementReference(event.Stage.UID, event.Member.ID)
					}
					rewindCohortReceipt(receipt)
					cohortCheck(t, f.api.Status().Update(ctx, f.scope))
				} else {
					var task tidev1.Task
					cohortCheck(t, f.api.Get(ctx, client.ObjectKey{Namespace: event.Namespace, Name: event.Member.Owner.Name}, &task))
					if role == "executor" {
						scope, err := taskOutputScope(&task)
						cohortCheck(t, err)
						output, archive = retainedOutputReference(scope), taskSettlementReference(event.Member.Owner.UID, event.Member.ID)
						receipt = taskExecutionReceipt(task.Status.StageExecution)
						rewindCohortReceipt(receipt)
						task.Status.StageExecution.State, task.Status.StageExecution.Reservation, task.Status.StageExecution.JobUID, task.Status.StageExecution.DispatchStartedAt = plannerRequested, nil, "", nil
						task.Status.StageExecution.Output, task.Status.StageExecution.FinishedAt, task.Status.StageExecution.Settled, task.Status.StageExecution.SettledCostCents = nil, nil, false, nil
					} else {
						scope, err := taskCheckOutputScope(&task)
						cohortCheck(t, err)
						output, archive = retainedOutputReference(scope), taskCheckSettlementReference(event.Member.Owner.UID, event.Member.ID)
						task.Status.StageCheckExecution.State, task.Status.StageCheckExecution.Reservation, task.Status.StageCheckExecution.JobUID, task.Status.StageCheckExecution.DispatchStartedAt = plannerRequested, nil, "", nil
						task.Status.StageCheckExecution.Output, task.Status.StageCheckExecution.FinishedAt, task.Status.StageCheckExecution.Settled, task.Status.StageCheckExecution.SettledCostCents = nil, nil, false, nil
					}
					cohortCheck(t, f.api.Status().Update(ctx, &task))
				}
				if evidence == "output" {
					cohortCheck(t, f.repo.Storer.RemoveReference(archive))
				} else {
					cohortCheck(t, f.repo.Storer.RemoveReference(output))
				}
				// Prove identity, retained inputs and the surviving prefix are otherwise
				// valid. A failure here would hide the new-member publication defect.
				_, err := verifyVerificationLoopSource(ctx, f.api, &event, true)
				cohortCheck(t, err)
				prefix, err := ReadVerificationLoop(ctx, f.repo, event.Namespace, event.Project, event.Stage, event.LoopID)
				cohortCheck(t, err)
				cohortCheck(t, validateVerificationLoopNext(ctx, f.repo, prefix, &event))
				ref, err := f.writer.Append(ctx, f.scope, &event)
				if err == nil || ref != nil {
					t.Fatal("late retained work authorized new repair membership", role, evidence, err)
				}
			})
		}
	}
}

func rewindCohortReceipt(e *tidev1.StagePlannerExecution) {
	e.State, e.Reservation, e.JobUID, e.DispatchStartedAt = plannerRequested, nil, "", nil
	e.Output, e.FinishedAt, e.Settled, e.SettledCostCents = nil, nil, false, nil
}

func TestVerificationLoopRepairMemberRetryPreservesChargedHistory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := retainedRepairCohortFixture(t)
	loop, err := ReadVerificationLoop(ctx, f.repo, f.event.Namespace, f.event.Project, f.event.Stage, f.event.LoopID)
	cohortCheck(t, err)
	for index := 1; index < len(loop.events); index++ {
		event := loop.events[index]
		t.Run(event.Member.Role, func(t *testing.T) {
			ref, err := f.writer.Append(ctx, f.scope, &event)
			if err != nil || ref == nil || *ref != loop.artifacts[index] {
				t.Fatal("charged member retry changed retained history", err)
			}
		})
	}
	cost, err := loop.SettledCost(ctx, f.repo)
	if err != nil || cost != 53 {
		t.Fatal("retry changed original cohort cost", cost, err)
	}
}

func TestVerificationLoopRefencesNewMemberAfterAuthority(t *testing.T) {
	t.Parallel()
	fixture := prepareRepairMembership(t)
	for _, boundary := range []int{1, 2} {
		t.Run(fmt.Sprint(boundary), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f, loop := fixture(t)
			event := loop.events[1]
			for n := 2; n <= len(loop.events); n++ {
				cohortCheck(t, f.repo.Storer.RemoveReference(verificationLoopReference(event.Stage.UID, event.LoopID, n)))
			}
			output, archive, err := verificationLoopMemberReferences(event.Member)
			cohortCheck(t, err)
			retained, err := f.repo.Reference(output, false)
			cohortCheck(t, err)
			cohortCheck(t, f.repo.Storer.RemoveReference(output))
			cohortCheck(t, f.repo.Storer.RemoveReference(archive))
			rewindCohortReceipt(f.scope.Status.PlannerExecution)
			cohortCheck(t, f.api.Status().Update(ctx, f.scope))
			calls := 0
			f.writer.Check = func(context.Context, *tidev1.Stage, *VerificationLoopEvent) error {
				calls++
				if calls == boundary {
					return f.repo.Storer.SetReference(retained)
				}
				return nil
			}
			ref, err := f.writer.Append(ctx, f.scope, &event)
			if err == nil || ref != nil || calls != boundary {
				t.Fatal("late output inside authority callback authorized new member", boundary, calls, err)
			}
			if _, err := f.repo.Reference(verificationLoopReference(event.Stage.UID, event.LoopID, 2), false); !errors.Is(err, plumbing.ErrReferenceNotFound) {
				t.Fatal("held callback published late membership", err)
			}
		})
	}
}
