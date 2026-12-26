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
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/operator"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	stagePlanSentBackScenario  = "plan sent back"
	filterPlanSentBackScenario = "filter plan sent back"
)

// An independent review panel judges the revised proposals as it judged the
// first ones, and its winner still waits for approval.
func assertPlanningRoundSentBackAPI(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project) {
	GinkgoHelper()
	admission := &repairAdmissionClient{stageDispatchLostCreate: &stageDispatchLostCreate{Client: k8sClient}, root: r.WorkspaceRoot}
	r.Client = admission
	Expect(meta.FindStatusCondition(scope.Status.Conditions, "Ready").Reason).To(Equal("ApprovalRequired"))
	refused := scope.Spec.Plan.DeepCopy()
	Expect(operator.RequestStagePlanChanges(ctx, admission, scope.Namespace, "stage/"+scope.Name, operator.StagePlanChangesOptions{Feedback: "name the file", StageApprovalOptions: operator.StageApprovalOptions{
		Revision: refused.Revision, Digest: refused.Digest, Generation: scope.Generation, Actor: "reviewer", UID: string(scope.UID), ProjectUID: string(project.UID)}})).To(Succeed())
	_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
	runPlanningSlots(ctx, r, scope, project, false)
	Expect(scope.Spec.Plan.Revision).To(Equal(refused.Revision + 1))
	Expect(scope.Status.PendingRevision.Key.Revision).To(Equal(refused.Revision + 1))
	Expect(meta.FindStatusCondition(scope.Status.Conditions, "Ready").Reason).To(Equal("ApprovalRequired"))

	// The panel's last vote is not the plan's author. Its Tasks still belong to
	// no repair, so they start, keep their caps and may repeat like first ones.
	Expect(operator.ApproveStage(ctx, admission, scope.Namespace, "stage/"+scope.Name, operator.StageApprovalOptions{
		Revision: scope.Spec.Plan.Revision, Digest: scope.Spec.Plan.Digest, Generation: scope.Generation, Actor: "reviewer", UID: string(scope.UID), ProjectUID: string(project.UID)})).To(Succeed())
	for range 2 {
		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
		Expect(err).NotTo(HaveOccurred())
	}
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
	Expect(scope.Status.AdmittedRevision).NotTo(BeNil(), "%v", scope.Status.Conditions)
	Expect(scope.Status.PlannerExecution.ID).NotTo(Equal(scope.Spec.Plan.Artifact.ExecutionID))
	repo, err := r.stageRepository(scope)
	Expect(err).NotTo(HaveOccurred())
	var list tidev1.TaskList
	Expect(k8sClient.List(ctx, &list, client.InNamespace(scope.Namespace))).To(Succeed())
	tasks := &TaskReconciler{Deps: TaskReconcilerDeps{CompletionReader: k8sClient}}
	checked := 0
	for i := range list.Items {
		task := &list.Items[i]
		if task.Spec.StageRef == nil || task.Spec.StageRef.UID != string(scope.UID) {
			continue
		}
		checked++
		Expect(tasks.stageTaskRepairAdmission(ctx, repo, task, project, nil, scope.Spec.Plan, false, false, 0)).To(Succeed())
		caps := dispatch.Caps{WallClockSeconds: 900}
		kept, err := tasks.stageRepairTaskWindowCaps(ctx, repo, task, caps, time.Now(), "Task executor")
		Expect(err).NotTo(HaveOccurred())
		Expect(kept).To(Equal(caps))
		Expect(tasks.stageTaskRevisionRepairs(ctx, repo, task)).To(BeTrue())
	}
	Expect(checked).To(Equal(1))
}

// The first plan waits for approval and an operator sends it back. The first
// planner that answers fails, the second one writes revision 2, and only the
// approval of revision 2 creates Tasks. Every Stage write passes the webhook.
func assertStagePlanSentBackAPI(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project) {
	GinkgoHelper()
	repo, err := r.stageRepository(scope)
	Expect(err).NotTo(HaveOccurred())
	admission := &repairAdmissionClient{stageDispatchLostCreate: &stageDispatchLostCreate{Client: k8sClient}, root: r.WorkspaceRoot}
	r.Client = admission
	project.Spec.Budget.AbsoluteCapCents = 2000
	Expect(k8sClient.Update(ctx, project)).To(Succeed())
	reconcile := func() {
		GinkgoHelper()
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	}
	ready := func() string { return meta.FindStatusCondition(scope.Status.Conditions, "Ready").Reason }
	members := func() []tidev1.Task {
		GinkgoHelper()
		var list tidev1.TaskList
		Expect(k8sClient.List(ctx, &list, client.InNamespace(scope.Namespace))).To(Succeed())
		var found []tidev1.Task
		for _, task := range list.Items {
			if task.Spec.StageRef != nil && task.Spec.StageRef.UID == string(scope.UID) {
				found = append(found, task)
			}
		}
		return found
	}
	reviewed := func() operator.StageApprovalOptions {
		return operator.StageApprovalOptions{Revision: scope.Spec.Plan.Revision, Digest: scope.Spec.Plan.Digest, Generation: scope.Generation, Actor: "reviewer", UID: string(scope.UID), ProjectUID: string(project.UID)}
	}
	sendBack := func(feedback string) error {
		return operator.RequestStagePlanChanges(ctx, admission, scope.Namespace, "stage/"+scope.Name, operator.StagePlanChangesOptions{StageApprovalOptions: reviewed(), Feedback: feedback})
	}

	for range 2 {
		reconcile()
	}
	Expect(ready()).To(Equal("ApprovalRequired"))
	Expect(scope.Spec.Plan.Revision).To(Equal(int64(1)))
	Expect(members()).To(BeEmpty())
	first := scope.DeepCopy()
	refused, err := stageadmission.ReadPlannerOutput(ctx, repo, first, *first.Status.PlannerExecution.Output)
	Expect(err).NotTo(HaveOccurred())

	Expect(sendBack("check reads what work writes")).To(Succeed())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
	Expect(operator.ApproveStage(ctx, admission, scope.Namespace, "stage/"+scope.Name, reviewed())).To(MatchError(ContainSubstring("sent back")))

	var jobs []*batchv1.Job
	defer func() {
		for _, job := range jobs {
			Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, job, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
		}
	}()
	// A held planner start says that the plan was sent back, not that it waits
	// for an approval nobody can give.
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "FixtureHold", Message: "fixture hold"})
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	reconcile()
	Expect(ready()).To(Equal(stageadmission.PlanChangesRequestedReason))
	Expect(scope.Status.PlannerExecution.ID).To(Equal(first.Status.PlannerExecution.ID))
	meta.RemoveStatusCondition(&project.Status.Conditions, tidev1.ConditionBillingHalt)
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())

	// startPlanner reconciles until the planner that answers the request runs.
	startPlanner := func(attempt int32) *batchv1.Job {
		GinkgoHelper()
		reconcile()
		e := scope.Status.PlannerExecution
		Expect(e.Attempt).To(Equal(attempt), "%v", scope.Status.Conditions)
		Expect(e.TargetRevision).To(Equal(int64(2)))
		Expect(ready()).To(Equal(stageadmission.PlanChangesRequestedReason))
		input, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
		Expect(err).NotTo(HaveOccurred())
		Expect(stageadmission.AnswersPlanChanges(scope, input)).To(BeTrue())
		Expect(input.BaseCommit).To(Equal(project.Status.Git.BaseSHA))
		Expect(input.Scope.PriorPlan).To(Equal(first.Spec.Plan))
		Expect(input.Changes.Refused.Proposal).To(MatchJSON(refused.StageProposal))
		r.Deps.Reservations = budget.NewReservationStore()
		reconcile()
		e = scope.Status.PlannerExecution
		Expect(e.Attempt).To(Equal(attempt), "a second planner started for the same request")
		Expect(e.JobUID).NotTo(BeEmpty(), "%v", scope.Status.Conditions)
		job := &batchv1.Job{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, job)).To(Succeed())
		jobs = append(jobs, job)
		Expect(sendBack("again")).To(MatchError(ContainSubstring("already requested")))
		Expect(scope.Spec.Plan).To(Equal(first.Spec.Plan))
		Expect(members()).To(BeEmpty())
		return job
	}
	report := func(out dispatch.EnvelopeOut) metav1.Time {
		GinkgoHelper()
		finished := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
		out.APIVersion, out.Kind, out.TaskUID = dispatch.APIVersionV1Alpha1, dispatch.KindTaskEnvelopeOut, string(scope.UID)
		out.AttemptID, out.CompletedAt = scope.Status.PlannerExecution.ID, finished.Time
		out.Usage = dispatch.Usage{EstimatedCostCents: 17, InputTokens: 12, OutputTokens: 8}
		data, err := json.Marshal(out)
		Expect(err).NotTo(HaveOccurred())
		dir := filepath.Join(r.WorkspaceRoot, string(project.UID), "workspace", "envelopes", string(scope.UID)+"-"+out.AttemptID)
		Expect(os.MkdirAll(dir, 0750)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, "out.json"), data, 0600)).To(Succeed())
		return finished
	}

	job := startPlanner(first.Status.PlannerExecution.Attempt + 1)
	finished := report(dispatch.EnvelopeOut{ExitCode: 1, Reason: "agent-error: no complete plan", TerminalReason: dispatch.TerminalReasonToolFailure})
	failStageTaskJobFixture(job, scope.Status.PlannerExecution.DispatchStartedAt, finished)
	for range 2 {
		reconcile()
	}
	Expect(ready()).To(Equal(stagePlannerFailedReason))
	Expect(meta.FindStatusCondition(scope.Status.Conditions, "Ready").Message).To(ContainSubstring("tide request-changes stage/" + scope.Name))
	Expect(scope.Spec.Plan).To(Equal(first.Spec.Plan))

	Expect(sendBack("declare that check depends on work")).To(Succeed())
	job = startPlanner(first.Status.PlannerExecution.Attempt + 2)
	envelope := func() string {
		input, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
		Expect(err).NotTo(HaveOccurred())
		in, err := input.Envelope(scope.Status.PlannerExecution)
		Expect(err).NotTo(HaveOccurred())
		return in.Prompt
	}()
	Expect(envelope).To(HavePrefix("Revise the Stage proposal in changes.refused."))
	Expect(envelope).To(ContainSubstring("declare that check depends on work"))
	_, input, _ := strings.Cut(envelope, "\n")
	Expect(json.Valid([]byte(input))).To(BeTrue(), "the worker reads the planning input after the first line")
	var wire map[string]json.RawMessage
	Expect(json.Unmarshal(refused.StageProposal, &wire)).To(Succeed())
	wire["planningMarkdown"] = json.RawMessage(`"# Revised plan\n\nThe check waits for the work it reads."`)
	proposal, err := json.Marshal(wire)
	Expect(err).NotTo(HaveOccurred())
	finished = report(dispatch.EnvelopeOut{TerminalReason: dispatch.TerminalReasonCompleted, Result: "revised", StageProposal: proposal})
	job.Status.StartTime = scope.Status.PlannerExecution.DispatchStartedAt.DeepCopy()
	job.Status.CompletionTime, job.Status.Succeeded = &finished, 1
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: "True", LastTransitionTime: finished}, {Type: batchv1.JobComplete, Status: "True", LastTransitionTime: finished}}
	Expect(k8sClient.Status().Update(ctx, job)).To(Succeed())
	for range 3 {
		reconcile()
	}
	Expect(scope.Spec.Plan.Revision).To(Equal(int64(2)), "%v", scope.Status.Conditions)
	Expect(scope.Status.PendingRevision.Key).To(Equal(tidev1.StageRevisionKey{Revision: 2, PlanDigest: scope.Spec.Plan.Digest}))
	Expect(scope.Status.AdmittedRevision).To(BeNil())
	Expect(ready()).To(Equal("ApprovalRequired"), "revision 2 needs its own approval")
	Expect(members()).To(BeEmpty())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(37 + 17 + 17)))

	Expect(operator.ApproveStage(ctx, admission, scope.Namespace, "stage/"+scope.Name, reviewed())).To(Succeed())
	for range 3 {
		reconcile()
	}
	Expect(scope.Status.AdmittedRevision).NotTo(BeNil(), "%v", scope.Status.Conditions)
	Expect(scope.Status.AdmittedRevision.Key.Revision).To(Equal(int64(2)))
	tasks := members()
	Expect(tasks).To(HaveLen(2))
	for _, task := range tasks {
		Expect(task.Spec.StageRef.Revision).To(Equal(int64(2)))
	}
	Expect(sendBack("too late")).To(MatchError(ContainSubstring("tide rescope")))

	// The new revision's Tasks run and are accepted like those of a first plan.
	r.Client = k8sClient
	assertStageTaskNormalDispatch(ctx, r, scope, project, true)
}
