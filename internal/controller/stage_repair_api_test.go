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
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	webhook "github.com/jsquirrelz/tide/internal/webhook/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageRepairCommandFindings(t *testing.T) {
	t.Parallel()
	check := dispatch.StageTaskCommandResult{
		Command: "format", ExitCode: 1, OutputTail: strings.Repeat("noise ", 100) + "line 8 needs indentation",
	}
	gate := dispatch.StageTaskCommandResult{Command: "build", ExitCode: 2, OutputTail: "missing module"}
	legacy := dispatch.StageTaskCommandResult{Command: "lint", ExitCode: 3}
	if got := stageCommandFinding("Failed check", legacy).Evidence; got != "Failed check: lint" {
		t.Fatalf("changed the finding of a retained repair: %q", got)
	}
	out := dispatch.EnvelopeOut{
		Verdict: &dispatch.GateDecision{},
		StageOutcomeCheck: &dispatch.StageOutcomeCheckResult{
			Commands:              []dispatch.StageTaskCommandResult{{Command: "passed"}, check},
			IntegrationGateResult: &gate,
		},
	}
	got := stageRepairFindings(out)
	if len(got) != 2 {
		t.Fatalf("want only the failed check and gate, got %+v", got)
	}
	if s := got[0].Summary; len(s) > repairFindingsMaxSummaryBytes || !strings.HasPrefix(s, "Failed check (exit 1)") || !strings.Contains(s, "line 8 needs indentation") {
		t.Fatalf("lost the end of the failed check: %q", s)
	}
	if s := got[1].Summary; !strings.HasPrefix(s, "Failed integration gate (exit 2)") || !strings.Contains(s, "missing module") {
		t.Fatalf("lost the integration failure: %q", s)
	}
}

func repairRoundScenario(scenario string) bool {
	return scenario == "Stage quality filter" || scenario == "Stage quality tournament"
}

// Both run in the A05 qualification window; the late one settles its
// evaluation after the window's activation headroom has passed.
func lateRepairWindowScenario(scenario string) bool {
	return scenario == "Stage quality repair" || scenario == "Stage quality late repair"
}

func stageRepairScenario(scenario string) bool {
	return strings.HasPrefix(scenario, "Stage quality ")
}

func assertStageRepairAPI(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, scenario string) {
	repo, err := r.stageRepository(scope)
	Expect(err).NotTo(HaveOccurred())
	tip := plumbing.NewHash(project.Status.Git.BaseSHA)
	if scenario == "Stage quality task" {
		tip = acceptedWorkFixture(repo, tip)
	}
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), tip))).To(Succeed())
	round := repairRoundScenario(scenario)
	initialCost := int64(37)
	repairCost := int64(17)
	if round {
		initialCost *= int64(scope.Status.PlannerExecution.Attempt)
		repairCost = initialCost
	} else {
		project.Spec.Budget.AbsoluteCapCents = 2000
	}
	Expect(k8sClient.Update(ctx, project)).To(Succeed())
	r.Deps.VerifierImage = "example.invalid/verifier@sha256:" + strings.Repeat("b", 64)
	r.Deps.VerifyDefaults = VerifyDefaults{Vendor: "openai", Model: "fixture-check-model"}
	r.OutcomeDispatchEnabled = true
	original := scope.Status.PlannerExecution.DeepCopy()
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
	reconcile := func() error {
		_, err := r.Reconcile(ctx, request)
		Expect(k8sClient.Get(ctx, request.NamespacedName, scope)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		return err
	}
	Expect(reconcile()).To(Succeed())
	e := scope.Status.VerificationExecution
	Expect(e).NotTo(BeNil(), "%v", scope.Status.Conditions)
	Expect(e.JobUID).NotTo(BeEmpty())
	job := &batchv1.Job{}
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, job)).To(Succeed())
	remove := func(job *batchv1.Job) {
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, job, client.PropagationPolicy(metav1.DeletePropagationBackground), client.Preconditions{UID: &job.UID}))).To(Succeed())
	}
	defer remove(job)
	Expect(*job.Spec.Suspend).To(BeFalse())
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	in, err := input.Envelope(e)
	Expect(err).NotTo(HaveOccurred())
	result := &dispatch.StageOutcomeCheckResult{StageOutcomeCheckContext: *in.StageOutcomeCheck, Artifacts: []dispatch.StageTaskArtifactCheck{}, JobUID: string(job.UID), CheckedCommit: input.Subject.BaseCommit,
		NoWork: &dispatch.StageOutcomeNoWorkResult{Verdict: dispatch.VerdictRepairable, Reason: "The file does not meet the requested outcome"}}
	for _, criterion := range input.Subject.Scope.PriorPlan.Acceptance {
		result.Criteria = append(result.Criteria, dispatch.StageOutcomeCriterionResult{ID: criterion.ID, Verdict: dispatch.VerdictRepairable, Reason: "Implement the missing content"})
	}
	// A narrative alone must stay held. The positive workflow gives the
	// reviewer a concrete mismatch in the fixture's retained evidence.
	if scenario != "Stage quality unsupported" {
		criterion := input.Subject.Scope.PriorPlan.Acceptance[0]
		result.Requirements = []dispatch.StageCheckRequirement{{
			ID: criterion.ID, Sentences: []string{criterion.Description},
			Observations: []dispatch.StageCheckObservation{{
				Kind: "content", Path: "children.json", Quote: "base repository fixture",
				Sentences: []int{1}, Sentence: 1, Outcome: dispatch.StageCheckConflicts,
				Situation: "Reading the proposed completed document", Result: "The file contains only the placeholder base repository fixture",
			}},
		}}
	}
	for _, command := range in.Verify.Commands {
		result.Commands = append(result.Commands, dispatch.StageTaskCommandResult{Command: command})
	}
	finished := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), LoopRunID: in.LoopRunID, AttemptID: e.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: finished.Time, Usage: dispatch.Usage{EstimatedCostCents: 13, InputTokens: 16, OutputTokens: 4}, Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictRepairable, Findings: []dispatch.Finding{{Severity: "blocker", Evidence: "Document is missing"}}}, Git: &dispatch.GitOutput{HeadSHA: result.CheckedCommit}, StageOutcomeCheck: result}
	data, err := json.Marshal(out)
	Expect(err).NotTo(HaveOccurred())
	dir := filepath.Join(r.WorkspaceRoot, string(project.UID), "workspace", "envelopes", e.ID)
	Expect(os.MkdirAll(dir, 0750)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(dir, "out.json"), data, 0600)).To(Succeed())
	_, err = stageadmission.ReadRuntimeOutcomeOutput(ctx, r.WorkspaceRoot, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	job.Status.StartTime = e.DispatchStartedAt.DeepCopy()
	job.Status.CompletionTime = &finished
	job.Status.Succeeded = 1
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: "True", LastTransitionTime: finished}, {Type: batchv1.JobComplete, Status: "True", LastTransitionTime: finished}}
	Expect(k8sClient.Status().Update(ctx, job)).To(Succeed())
	if scenario == "Stage quality unsupported" {
		for range 3 {
			Expect(reconcile()).To(Succeed())
		}
		Expect(scope.Status.VerificationExecution.Settled).To(BeTrue())
		Expect(meta.FindStatusCondition(scope.Status.Conditions, "Ready").Reason).To(Equal("RepairEvidenceHeld"))
		Expect(scope.Status.PlannerExecution).To(Equal(original))
		Expect(project.Status.Budget.CostSpentCents).To(Equal(initialCost + 13))
		return
	}
	if scenario == "Stage quality late repair" {
		// A05 reached the repair slot 146 s after the evaluation finished, past
		// its 144 s activation headroom. A repair requested that late still fits
		// the window from its own request, as a Task check does, rather than parking.
		late := finished.Add(4 * time.Minute)
		r.OutcomeNow = func() time.Time { return late }
		defer func() { r.OutcomeNow = nil }()
		for range 2 {
			Expect(reconcile()).To(Succeed())
		}
		p := scope.Status.PlannerExecution
		Expect(p.TargetRevision).To(Equal(int64(2)), "%v", scope.Status.Conditions)
		Expect(p.RequestedAt.Time).To(BeTemporally("==", late))
		repair, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
		Expect(err).NotTo(HaveOccurred())
		remaining := int(e.RequestedAt.Add(12*time.Minute).Sub(late) / time.Second)
		Expect(repair.Caps.WallClockSeconds).To(Equal(remaining - int(podjob.DefaultWallClockGraceSeconds) - remaining/4))
		return
	}
	estimate := r.Deps.ReserveEstimateCents
	if scenario == "Stage quality repair" {
		r.Deps.ReserveEstimateCents = 1000
	}
	for range 2 {
		Expect(reconcile()).To(Succeed())
	}
	if scenario == "Stage quality repair" {
		// A repair slot beyond the settled loop remainder parks, named, rather than failing.
		Expect(scope.Status.PlannerExecution).To(Equal(original))
		Expect(meta.FindStatusCondition(scope.Status.Conditions, stageWaitingCondition).Reason).To(Equal("VerificationLoopExhausted"))
		r.Deps.ReserveEstimateCents = estimate
		Expect(reconcile()).To(Succeed())
	}
	Expect(scope.Status.VerificationExecution.Settled).To(BeTrue())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(initialCost + 13))
	Expect(meta.IsStatusConditionTrue(scope.Status.Conditions, "Ready")).To(BeFalse())
	loop := scope.Status.LoopStatus
	Expect(loop).NotTo(BeNil())
	Expect(loop.Iteration).To(Equal(int32(1)))
	Expect(loop.EffectiveMaxIterations).To(Equal(input.Subject.Policy.VerificationAttempts()))
	Expect(loop.ParentRunID).To(Equal(e.ID))
	Expect(scope.Status.LoopStartedAt).To(Equal(&e.RequestedAt))
	Expect(loop.LastEvaluation.Decision).To(Equal(string(dispatch.VerdictRepairable)))
	Expect(loop.LastEvaluation.HighSeverityCount).To(Equal(int32(1)))
	Expect(loop.CostCents).To(Equal(int64(13)))
	taskRepair := scenario == "Stage quality task"
	bounded := scenario == "Stage quality bounded"
	failing := scenario == "Stage quality planner failed"
	rejected := scope.Status.VerificationExecution.DeepCopy()
	if !round && !taskRepair && !bounded && !failing && scenario != "Stage quality repair" {
		Expect(loop.ExitReason).To(Equal(tidev1.ExitIterationsExhausted))
		version := scope.ResourceVersion
		Expect(reconcile()).To(Succeed())
		Expect(scope.ResourceVersion).To(Equal(version))
		Expect(scope.Status.PlannerExecution).To(Equal(original))
		reason := "StageRepairExhausted"
		if scenario == "Stage quality approval" {
			reason = "StageRepairApprovalRequired"
		}
		Expect(meta.FindStatusCondition(scope.Status.Conditions, "Ready").Reason).To(Equal(reason))
		retainRepairEvidence(ctx, r, scope, project, scenario, rejected, original)
		return
	}
	Expect(scope.Status.PlannerExecution.TargetRevision).To(Equal(int64(2)))
	Expect(scope.Status.PlannerExecution.Attempt).To(Equal(original.Attempt + 1))
	Expect(scope.Status.PlannerExecution.Reservation).To(BeNil())
	repair, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	Expect(repair.Repair).NotTo(BeNil())
	Expect(repair.Repair.Outcome).To(Equal(*scope.Status.VerificationExecution.Output))
	Expect(repair.Repair.LoopID).To(Equal(e.ID))
	if scenario == "Stage quality repair" {
		// The planner fits what the evaluation left of the 12-minute window,
		// keeping Job grace and a quarter of the window for activation.
		Expect(repair.Caps.WallClockSeconds).To(BeNumerically("<=", 12*60-int(podjob.DefaultWallClockGraceSeconds)-12*60/4))
	}
	Expect(repair.Repair.Findings).To(HaveLen(1))
	cause := repair.Repair.Findings[0].Cause
	Expect(cause).NotTo(BeNil())
	Expect(cause.Criterion).To(Equal(result.Criteria[0].ID))
	Expect(cause.Paths).To(Equal([]string{"children.json"}))
	Expect(cause.CheckedCommit).To(Equal(input.Subject.BaseCommit))
	Expect(cause.Owner).To(Equal(string(scope.UID)))
	Expect(cause.Preserve).NotTo(BeEmpty())
	Expect(repair.Repair.Findings[0].Summary).NotTo(ContainSubstring("Document is missing"))
	intent := scope.Status.PlannerExecution.DeepCopy()
	Expect(intent.ID).NotTo(Equal(original.ID))
	r.Deps.Reservations = budget.NewReservationStore()
	r.StageAdmissionEnabled = false
	Expect(reconcile()).To(Succeed())
	Expect(scope.Status.PlannerExecution).To(Equal(intent))
	r.StageAdmissionEnabled = true
	r.OutcomeNow = func() time.Time { return e.RequestedAt.Add(time.Hour) }
	// The original loop window is durably exhausted: parked and named, not a failure.
	Expect(reconcile()).To(Succeed())
	Expect(meta.FindStatusCondition(scope.Status.Conditions, stageWaitingCondition).Reason).To(Equal("VerificationLoopExhausted"))
	Expect(scope.Status.PlannerExecution).To(Equal(intent))
	r.OutcomeNow = nil
	// An estimate beyond the settled remainder cannot clear with time either.
	r.Deps.ReserveEstimateCents = 1000
	Expect(reconcile()).To(Succeed())
	Expect(meta.FindStatusCondition(scope.Status.Conditions, stageWaitingCondition).Reason).To(Equal("VerificationLoopExhausted"))
	Expect(scope.Status.PlannerExecution).To(Equal(intent))
	r.Deps.ReserveEstimateCents = 250
	if round {
		runPlanningSlots(ctx, r, scope, project, true)
		Expect(scope.Spec.Plan.Revision).To(Equal(int64(2)))
		Expect(scope.Status.AdmittedRevision.Key.Revision).To(Equal(int64(2)))
	} else {
		Expect(reconcile()).To(Succeed())
		p := scope.Status.PlannerExecution
		Expect(p.JobUID).NotTo(BeEmpty())
		plannerJob := &batchv1.Job{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: p.JobName}, plannerJob)).To(Succeed())
		defer remove(plannerJob)
		Expect(string(plannerJob.UID)).To(Equal(p.JobUID))
		Expect(plannerJob.Annotations[stageJobActivatedAnnotation]).To(Equal(string(plannerJob.UID)))
		if failing {
			finished = metav1.NewTime(time.Now().UTC().Truncate(time.Second))
			failure := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), AttemptID: p.ID, ExitCode: 1, Reason: "agent-error: the same plan was refused three times", TerminalReason: dispatch.TerminalReasonToolFailure, CompletedAt: finished.Time, Usage: dispatch.Usage{EstimatedCostCents: 17, InputTokens: 12, OutputTokens: 8}}
			dir = filepath.Join(r.WorkspaceRoot, string(project.UID), "workspace", "envelopes", string(scope.UID)+"-"+p.ID)
			data, err = json.Marshal(failure)
			Expect(err).NotTo(HaveOccurred())
			Expect(os.MkdirAll(dir, 0750)).To(Succeed())
			Expect(os.WriteFile(filepath.Join(dir, "out.json"), data, 0600)).To(Succeed())
			failStageTaskJobFixture(plannerJob, p.DispatchStartedAt, finished)
			for range 2 {
				Expect(reconcile()).To(Succeed())
			}
			expectPlannerFailureParked(ctx, r, scope, "replace revision 1 with tide rescope stage/"+scope.Name)
			return
		}
		prior := scope.DeepCopy()
		prior.Status.PlannerExecution = original
		old, err := stageadmission.ReadPlannerOutput(ctx, repo, prior, *original.Output)
		Expect(err).NotTo(HaveOccurred())
		var wire map[string]json.RawMessage
		Expect(json.Unmarshal(old.StageProposal, &wire)).To(Succeed())
		wire["planningMarkdown"] = json.RawMessage(`"Inspect the existing children.json content against the original criterion"`)
		noWork := scope.Spec.Plan.NoWork.DeepCopy()
		noWork.Reason = "The committed children.json contains the required base repository fixture text"
		wire["noWork"], err = json.Marshal(noWork)
		Expect(err).NotTo(HaveOccurred())
		finished = metav1.NewTime(time.Now().UTC().Truncate(time.Second))
		proposal, err := json.Marshal(wire)
		Expect(err).NotTo(HaveOccurred())
		if taskRepair {
			fixture, err := os.ReadFile("../../pkg/dispatch/testdata/stage_planner_envelope.json")
			Expect(err).NotTo(HaveOccurred())
			var taskPlan dispatch.EnvelopeOut
			Expect(json.Unmarshal(fixture, &taskPlan)).To(Succeed())
			var revised map[string]json.RawMessage
			Expect(json.Unmarshal(taskPlan.StageProposal, &revised)).To(Succeed())
			var manifest stageadmission.ChildManifest[stageadmission.TaskProposal]
			Expect(json.Unmarshal(revised["manifest"], &manifest)).To(Succeed())
			manifest.Children[0].Spec.Verification.GateCommand = "test -f out.txt"
			revised["manifest"], err = json.Marshal(manifest)
			Expect(err).NotTo(HaveOccurred())
			proposal, err = json.Marshal(revised)
			Expect(err).NotTo(HaveOccurred())
		}
		planned := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), AttemptID: p.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: finished.Time, Result: "Revised plan after independent verification", Usage: dispatch.Usage{EstimatedCostCents: 17, InputTokens: 12, OutputTokens: 8}, StageProposal: proposal}
		dir = filepath.Join(r.WorkspaceRoot, string(project.UID), "workspace", "envelopes", string(scope.UID)+"-"+p.ID)
		data, err = json.Marshal(planned)
		Expect(err).NotTo(HaveOccurred())
		Expect(os.MkdirAll(dir, 0750)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, "out.json"), data, 0600)).To(Succeed())
		plannerJob.Status.StartTime = p.DispatchStartedAt.DeepCopy()
		plannerJob.Status.CompletionTime = &finished
		plannerJob.Status.Succeeded = 1
		plannerJob.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: "True", LastTransitionTime: finished}, {Type: batchv1.JobComplete, Status: "True", LastTransitionTime: finished}}
		Expect(k8sClient.Status().Update(ctx, plannerJob)).To(Succeed())
		r.OutcomeDispatchEnabled = false
		r.StageAdmissionEnabled = false
		r.PlannerDispatchEnabled = false
		Expect(reconcile()).To(Succeed())
		Expect(scope.Status.PlannerExecution.Settled).To(BeTrue())
		Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(67)))
		Expect(scope.Spec.Plan.Revision).To(Equal(int64(1)))
		Expect(reconcile()).To(Succeed())
		Expect(scope.Spec.Plan.Revision).To(Equal(int64(1)))
		failed := scope.DeepCopy()
		pending := &repairAdmissionClient{stageDispatchLostCreate: &stageDispatchLostCreate{Client: k8sClient, losePlan: true}, root: r.WorkspaceRoot}
		r.Client = pending
		r.StageAdmissionEnabled = true
		r.PlannerDispatchEnabled = true
		r.OutcomeDispatchEnabled = true
		Expect(reconcile()).To(MatchError(ContainSubstring(errStagePlanLostResponse.Error())))
		Expect(scope.Status.AdmittedRevision.Key.Revision).To(Equal(int64(1)))
		Expect(reconcile()).To(Succeed())
		Expect(pending.planPatches).To(Equal(1))
		r.Client = k8sClient
		Expect(scope.Spec.Plan.Revision).To(Equal(int64(2)))
		Expect(scope.Status.AdmittedRevision.Key.Revision).To(Equal(int64(2)))
		Expect(scope.Status.AdmittedRevision.Seal).NotTo(BeEmpty())
		Expect(scope.Status.VerificationExecution.ID).To(Equal(e.ID))
		Expect(stageadmission.ValidateRepairPlanUpdate(ctx, repo, failed, scope.Spec.Plan)).To(Succeed())
		forged := scope.Spec.Plan.DeepCopy()
		forged.Artifact.SHA256 = strings.Repeat("f", 64)
		Expect(stageadmission.ValidateRepairPlanUpdate(ctx, repo, failed, forged)).NotTo(Succeed())
	}
	p := scope.Status.PlannerExecution
	additional := int64(0)
	if taskRepair {
		exerciseStageRepairTask(ctx, r, scope, project, remove)
		additional = 54
	}
	r.Deps.Reservations = budget.NewReservationStore()
	Expect(reconcile()).To(Succeed())
	second := scope.Status.VerificationExecution
	Expect(second.Attempt).To(Equal(int32(2)), "%v", scope.Status.Conditions)
	Expect(second.JobUID).NotTo(BeEmpty(), "%v", scope.Status.Conditions)
	Expect(second.JobUID).NotTo(Equal(e.JobUID))
	Expect(second.Revision).To(Equal(scope.Status.AdmittedRevision.Key))
	Expect(scope.Status.LoopStartedAt).To(Equal(&e.RequestedAt))
	check := &batchv1.Job{}
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: second.JobName}, check)).To(Succeed())
	defer remove(check)
	acceptedInput, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	in, err = acceptedInput.Envelope(second)
	Expect(err).NotTo(HaveOccurred())
	result.Requirements = nil
	result.StageOutcomeCheckContext = *in.StageOutcomeCheck
	result.JobUID = string(check.UID)
	result.NoWork = &dispatch.StageOutcomeNoWorkResult{Verdict: dispatch.VerdictApproved, Reason: "Verified children.json against the retained criterion"}
	if taskRepair {
		result.NoWork = nil
		result.CheckedCommit = acceptedInput.Subject.BaseCommit
		out.Git.HeadSHA = result.CheckedCommit
		Expect(result.CheckedCommit).NotTo(Equal(input.Subject.BaseCommit))
	}
	for i := range result.Criteria {
		result.Criteria[i].Verdict = dispatch.VerdictApproved
		result.Criteria[i].Reason = "Confirmed the required content"
	}
	finished = metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	out.AttemptID = second.ID
	out.CompletedAt = finished.Time
	out.Verdict = &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}
	if bounded {
		out.Verdict.Verdict = dispatch.VerdictRepairable
		result.NoWork.Verdict = dispatch.VerdictRepairable
		result.NoWork.Reason = "Still lacks required proof"
		result.Criteria[0].Verdict = dispatch.VerdictRepairable
		result.Criteria[0].Reason = "Missing independent evidence"
	}
	out.Usage.EstimatedCostCents = 19
	dir = filepath.Join(r.WorkspaceRoot, string(project.UID), "workspace", "envelopes", second.ID)
	data, err = json.Marshal(out)
	Expect(err).NotTo(HaveOccurred())
	Expect(os.MkdirAll(dir, 0750)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(dir, "out.json"), data, 0600)).To(Succeed())
	_, err = stageadmission.ReadRuntimeOutcomeOutput(ctx, r.WorkspaceRoot, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	check.Status.StartTime = second.DispatchStartedAt.DeepCopy()
	check.Status.CompletionTime = &finished
	check.Status.Succeeded = 1
	check.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: "True", LastTransitionTime: finished}, {Type: batchv1.JobComplete, Status: "True", LastTransitionTime: finished}}
	Expect(k8sClient.Status().Update(ctx, check)).To(Succeed())
	for range 2 {
		Expect(reconcile()).To(Succeed())
	}
	Expect(project.Status.Budget.CostSpentCents).To(Equal(initialCost + 13 + repairCost + 19 + additional))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(scope.Status.LoopStatus.Iteration).To(Equal(int32(2)))
	if bounded {
		Expect(scope.Status.LoopStatus.ExitReason).To(Equal(tidev1.ExitIterationsExhausted))
		Expect(scope.Status.LoopStatus.CostCents).To(Equal(int64(49)))
		Expect(meta.FindStatusCondition(scope.Status.Conditions, "Ready").Reason).To(Equal("StageRepairExhausted"))
		version := scope.ResourceVersion
		Expect(reconcile()).To(Succeed())
		Expect(scope.ResourceVersion).To(Equal(version))
		Expect(scope.Status.PlannerExecution.ID).To(Equal(p.ID))
		retainRepairEvidence(ctx, r, scope, project, scenario, rejected, original)
		return
	}
	Expect(scope.Status.LoopStatus.ExitReason).To(Equal(tidev1.ExitApproved))
	Expect(scope.Status.LoopStatus.CostCents).To(Equal(13 + repairCost + 19 + additional))
	Expect(meta.IsStatusConditionTrue(scope.Status.Conditions, "Ready")).To(BeTrue())
	_, accepted, err := stageadmission.VerifyAcceptedStage(ctx, r.APIReader, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	Expect(accepted.Execution.ID).To(Equal(second.ID))
	Expect(accepted.LoopMember.ExecutionID).To(Equal(e.ID))
	version := scope.ResourceVersion
	Expect(reconcile()).To(Succeed())
	Expect(scope.ResourceVersion).To(Equal(version))
	Expect(project.Status.Budget.CostSpentCents).To(Equal(initialCost + 13 + repairCost + 19 + additional))
	retainRepairEvidence(ctx, r, scope, project, scenario, rejected, original)
}

// acceptedWorkFixture commits work on top of base, as an accepted Task leaves on
// the run branch, so that the judged commit is not the Project base.
func acceptedWorkFixture(repo *gogit.Repository, base plumbing.Hash) plumbing.Hash {
	GinkgoHelper()
	parent, err := repo.CommitObject(base)
	Expect(err).NotTo(HaveOccurred())
	author := object.Signature{Name: "Fixture", Email: "fixture@example.invalid", When: time.Unix(1000, 0).UTC()}
	encoded := &plumbing.MemoryObject{}
	Expect((&object.Commit{Author: author, Committer: author, TreeHash: parent.TreeHash, ParentHashes: []plumbing.Hash{base}, Message: "fixture accepted work"}).Encode(encoded)).To(Succeed())
	tip, err := repo.Storer.SetEncodedObject(encoded)
	Expect(err).NotTo(HaveOccurred())
	return tip
}

func exerciseStageRepairTask(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, remove func(*batchv1.Job)) {
	var tasks tidev1.TaskList
	Expect(k8sClient.List(ctx, &tasks, client.InNamespace(scope.Namespace))).To(Succeed())
	var task *tidev1.Task
	for i := range tasks.Items {
		ref := tasks.Items[i].Spec.StageRef
		if ref != nil && ref.UID == string(scope.UID) && ref.Revision == 2 {
			Expect(task).To(BeNil())
			task = &tasks.Items[i]
		}
	}
	Expect(task).NotTo(BeNil())
	DeferCleanup(func() {
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		task.Finalizers = slices.DeleteFunc(task.Finalizers, func(v string) bool { return v == budget.StageTaskAccountingFinalizer })
		Expect(k8sClient.Update(ctx, task)).To(Succeed())
		Expect(k8sClient.Delete(ctx, task, client.Preconditions{UID: &task.UID})).To(Succeed())
	})
	tr := &TaskReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), StageWorkspaceRoot: r.WorkspaceRoot, SharedPVCName: r.SharedPVCName, StageTaskDispatchEnabled: true,
		Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: budget.NewReservationStore(), ReserveEstimateCents: 250, SigningKey: r.Deps.SigningKey, CredproxyImage: "proxy:fixture", TidePushImage: "push:fixture", VerifierImage: r.Deps.VerifierImage, VerifyDefaults: r.Deps.VerifyDefaults,
			HelmProviderDefaults: ProviderDefaults{Image: "example.invalid/executor@sha256:" + strings.Repeat("a", 64)},
			EndpointAdmission:    &podjob.EndpointAdmission{Reader: k8sClient, ExecutorCapacity: 100, ReadyForDispatch: func() bool { return true }}}}
	reconcile := func() (*batchv1.Job, error) {
		_, job, err := stageTaskCheckReconcileFixture(ctx, tr, task)
		return job, err
	}
	_, err := reconcile()
	Expect(err).NotTo(HaveOccurred())
	e := task.Status.StageExecution
	Expect(e).NotTo(BeNil(), "%v", task.Status.Conditions)
	var job batchv1.Job
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job)).To(Succeed(), "%v", task.Status.Conditions)
	defer remove(&job)
	repo, err := r.stageRepository(scope)
	Expect(err).NotTo(HaveOccurred())
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	loop, err := stageadmission.ReadVerificationLoop(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, input.Subject.Stage, scope.Status.VerificationExecution.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(loop.Members()).To(HaveLen(3))
	Expect(loop.Members()[2].ID).To(Equal(e.ID))
	// The repair executor fits what its intent left of the 12-minute window,
	// keeping Job grace and a quarter of the window for activation.
	executor, err := stageadmission.ReadTaskExecutionInput(ctx, repo, task)
	Expect(err).NotTo(HaveOccurred())
	// The repair edits the work that was judged, which the Project base lacks.
	judged := input.Subject.BaseCommit
	Expect(judged).NotTo(Equal(project.Status.Git.BaseSHA))
	Expect(executor.BaseCommit).To(Equal(judged))
	checkout := slices.IndexFunc(job.Spec.Template.Spec.InitContainers, func(c corev1.Container) bool { return c.Name == "worktree-checkout" })
	Expect(checkout).To(BeNumerically(">=", 0))
	Expect(job.Spec.Template.Spec.InitContainers[checkout].Args).To(ContainElement("--branch=" + judged))
	Expect(executor.Caps.WallClockSeconds).To(BeNumerically("<=", 12*60-int(podjob.DefaultWallClockGraceSeconds)-12*60/4))
	finishStageExecutorFixture(ctx, r, project, task, &job)
	_, err = reconcile()
	Expect(err).NotTo(HaveOccurred())
	Expect(task.Status.StageExecution.Settled).To(BeTrue())
	repairs, err := tr.stageTaskRevisionRepairs(ctx, repo, task)
	Expect(err).NotTo(HaveOccurred())
	Expect(repairs).To(BeFalse(), "this loop records one executor for each Task")
	// A check requested after a slow executor, with six minutes of the loop
	// window left, starts its own infrastructure window afresh. Its cap must
	// still fit what remains of the original loop window, or loop admission
	// parks it as VerificationLoopExhausted.
	late := loop.Members()[0].RequestedAt.Add(6 * time.Minute)
	lateCaps, err := tr.stageTaskCheckRuntimeCaps(ctx, repo, task, &stageTaskCheckWindow{started: late, deadline: late.Add(12 * time.Minute)}, dispatch.Caps{WallClockSeconds: 900}, late)
	Expect(err).NotTo(HaveOccurred())
	Expect(lateCaps.WallClockSeconds).To(Equal(360 - int(podjob.DefaultWallClockGraceSeconds) - 360/4))
	check, err := reconcile()
	Expect(err).NotTo(HaveOccurred())
	Expect(check).NotTo(BeNil(), "%v", task.Status.Conditions)
	defer remove(check)
	checkInput, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	Expect(err).NotTo(HaveOccurred())
	remaining := int(loop.Members()[0].RequestedAt.Add(12*time.Minute).Sub(task.Status.StageCheckExecution.RequestedAt.Time) / time.Second)
	Expect(checkInput.Caps.WallClockSeconds).To(BeNumerically("<=", remaining-int(podjob.DefaultWallClockGraceSeconds)-remaining/4))
	envelope, err := checkInput.Envelope(task.Status.StageCheckExecution)
	Expect(err).NotTo(HaveOccurred())
	fixtureStageTaskCheckTerminalOutput(r.WorkspaceRoot, task, check, *envelope.StageTaskCheck, checkInput.CandidateCommit, dispatch.VerdictApproved)
	for range 3 {
		_, err = reconcile()
		Expect(err).NotTo(HaveOccurred())
	}
	_, _, err = stageadmission.VerifyAcceptedTask(ctx, k8sClient, repo, task)
	Expect(err).NotTo(HaveOccurred())
}

// The suite manager intentionally denies all Stage creates. Exercise the
// enabled validators against live parent objects before the fixture's schema
// client writes the plan and children.
type repairAdmissionClient struct {
	*stageDispatchLostCreate
	root string
}

func (c *repairAdmissionClient) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	if next, ok := obj.(*tidev1.Stage); ok && next.Spec.Plan != nil {
		previous := &tidev1.Stage{}
		if err := c.Get(ctx, client.ObjectKeyFromObject(next), previous); err != nil {
			return err
		}
		v := webhook.StageCustomValidator{Reader: k8sClient, WorkspaceRoot: c.root, StageAdmissionEnabled: true, StageAdmissionNamespace: next.Namespace}
		if _, err := v.ValidateUpdate(ctx, previous, next); err != nil {
			return err
		}
		changed := next.DeepCopy()
		changed.Spec.Goal = "weaker goal"
		_, err := v.ValidateUpdate(ctx, previous, changed)
		Expect(err).To(HaveOccurred())
	}
	return c.stageDispatchLostCreate.Patch(ctx, obj, patch, opts...)
}
func (c *repairAdmissionClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if child, ok := obj.(*tidev1.Task); ok {
		v := webhook.TaskCustomValidator{Reader: k8sClient, StageAdmissionEnabled: true, StageAdmissionNamespace: child.Namespace}
		if _, err := v.ValidateCreate(ctx, child); err != nil {
			return err
		}
	}
	return c.stageDispatchLostCreate.Create(ctx, obj, opts...)
}

func retainRepairEvidence(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, scenario string, rejected *tidev1.StageOutcomeExecution, original *tidev1.StagePlannerExecution) {
	dir := os.Getenv("TIDE_STAGE_REPAIR_EVIDENCE")
	if dir == "" {
		return
	}
	repo, err := r.stageRepository(scope)
	Expect(err).NotTo(HaveOccurred())
	stage := tidev1.ScopeRef{Kind: "Stage", Name: scope.Name, UID: string(scope.UID)}
	loop, err := stageadmission.ReadVerificationLoop(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, stage, rejected.ID)
	Expect(err).NotTo(HaveOccurred())
	var members []map[string]any
	for _, member := range loop.Members() {
		cost, err := loop.MemberCharge(ctx, repo, member.ID)
		Expect(err).NotTo(HaveOccurred())
		members = append(members, map[string]any{"member": member, "settledCents": cost})
	}
	total, err := loop.SettledCost(ctx, repo)
	Expect(err).NotTo(HaveOccurred())
	Expect(total).To(Equal(scope.Status.LoopStatus.CostCents))
	Expect(total + *original.SettledCostCents*int64(original.Attempt)).To(Equal(project.Status.Budget.CostSpentCents))
	record := map[string]any{"scenario": scenario, "environment": "Kubernetes test API and Git with fixture Job status and output, no Pod or paid request", "project": scope.Spec.ProjectRef, "budget": project.Status.Budget, "stage": stage, "initialPlan": original, "firstEvaluation": rejected, "planner": scope.Status.PlannerExecution, "admission": scope.Status.AdmittedRevision, "evaluation": scope.Status.VerificationExecution, "loop": scope.Status.LoopStatus, "startedAt": scope.Status.LoopStartedAt, "charges": members, "ready": meta.FindStatusCondition(scope.Status.Conditions, "Ready")}
	if meta.IsStatusConditionTrue(scope.Status.Conditions, "Ready") {
		ref, _, err := stageadmission.VerifyAcceptedStage(ctx, k8sClient, repo, scope)
		Expect(err).NotTo(HaveOccurred())
		record["acceptance"] = ref
	}
	data, err := json.MarshalIndent(record, "", "  ")
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(filepath.Join(dir, strings.TrimPrefix(scenario, "Stage quality ")+".json"), append(data, '\n'), 0600)).To(Succeed())
}
