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
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/operator"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	stagePlanSentBackScenario  = "plan sent back"
	nestedPlanSentBackScenario = "nested plan sent back"
	nestedCorrectionScenario   = "nested work corrected"
	nestedRecoveryScenario     = "nested work recovered"
	filterPlanSentBackScenario = "filter plan sent back"
)

func nestedReplanScenario(scenario string) bool {
	return scenario == nestedPlanSentBackScenario || scenario == nestedCorrectionScenario || scenario == nestedRecoveryScenario
}

// reportPlannerFixture leaves the output that the scope's current planner run
// would have written, and returns when it finished.
func reportPlannerFixture(r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, out dispatch.EnvelopeOut) metav1.Time {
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

// completePlannerFixture reports the proposal and completes the planner's Job.
func completePlannerFixture(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, job *batchv1.Job, proposal []byte) {
	GinkgoHelper()
	finished := reportPlannerFixture(r, scope, project, dispatch.EnvelopeOut{TerminalReason: dispatch.TerminalReasonCompleted, Result: "planned", StageProposal: proposal})
	job.Status.StartTime = scope.Status.PlannerExecution.DispatchStartedAt.DeepCopy()
	job.Status.CompletionTime, job.Status.Succeeded = &finished, 1
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: "True", LastTransitionTime: finished}, {Type: batchv1.JobComplete, Status: "True", LastTransitionTime: finished}}
	Expect(k8sClient.Status().Update(ctx, job)).To(Succeed())
}

// nestedRun drives the Stages of one nested Project through the reconciler. Every
// write of a plan, a request, an approval or a rescope passes the webhook.
type nestedRun struct {
	r         *StageReconciler
	admission *repairAdmissionClient
	project   *tidev1.Project
	children  map[string]*tidev1.Stage
	// jobs stay after they finish, as they do in a cluster.
	jobs []*batchv1.Job
}

func startNestedRun(ctx context.Context, r *StageReconciler, parent *tidev1.Stage, project *tidev1.Project) *nestedRun {
	GinkgoHelper()
	n := &nestedRun{r: r, project: project, children: map[string]*tidev1.Stage{},
		admission: &repairAdmissionClient{stageDispatchLostCreate: &stageDispatchLostCreate{Client: k8sClient}, root: r.WorkspaceRoot}}
	r.Client = n.admission
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	project.Spec.Budget.AbsoluteCapCents = 10000
	Expect(k8sClient.Update(ctx, project)).To(Succeed())
	n.reconcile(ctx, parent, 2)
	n.approve(ctx, parent)
	var list tidev1.StageList
	Expect(k8sClient.List(ctx, &list, client.InNamespace(parent.Namespace))).To(Succeed())
	for i := range list.Items {
		if child := &list.Items[i]; child.Spec.ParentRef.UID == string(parent.UID) {
			n.children[child.Spec.ParentAdmission.ChildKey] = child
		}
	}
	return n
}

func (n *nestedRun) reconcile(ctx context.Context, scope *tidev1.Stage, times int) {
	GinkgoHelper()
	for range times {
		_, err := n.r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
		Expect(err).NotTo(HaveOccurred(), "%v", scope.Status.Conditions)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
	}
}

func (n *nestedRun) reviewed(scope *tidev1.Stage) operator.StageApprovalOptions {
	return operator.StageApprovalOptions{Revision: scope.Spec.Plan.Revision, Digest: scope.Spec.Plan.Digest, Generation: scope.Generation, Actor: "reviewer", UID: string(scope.UID), ProjectUID: string(n.project.UID)}
}

func (n *nestedRun) approve(ctx context.Context, scope *tidev1.Stage) {
	GinkgoHelper()
	Expect(meta.FindStatusCondition(scope.Status.Conditions, "Ready").Reason).To(Equal("ApprovalRequired"), "%v", scope.Status.Conditions)
	Expect(operator.ApproveStage(ctx, n.admission, scope.Namespace, "stage/"+scope.Name, n.reviewed(scope))).To(Succeed())
	n.reconcile(ctx, scope, 3)
	Expect(scope.Status.AdmittedRevision).NotTo(BeNil(), "%v", scope.Status.Conditions)
}

func (n *nestedRun) sendBack(ctx context.Context, scope *tidev1.Stage) error {
	return operator.RequestStagePlanChanges(ctx, n.admission, scope.Namespace, "stage/"+scope.Name, operator.StagePlanChangesOptions{StageApprovalOptions: n.reviewed(scope), Feedback: "name the file"})
}

// plan runs the scope's next planner and returns the input it worked from.
func (n *nestedRun) plan(ctx context.Context, scope *tidev1.Stage, attempt int32, proposal func(*stageadmission.PlannerInput) []byte) *stageadmission.PlannerInput {
	GinkgoHelper()
	n.r.Deps.Reservations = budget.NewReservationStore()
	n.reconcile(ctx, scope, 2)
	e := scope.Status.PlannerExecution
	Expect(e).NotTo(BeNil(), "%v", scope.Status.Conditions)
	Expect(e.Attempt).To(Equal(attempt), "%v", scope.Status.Conditions)
	Expect(e.JobUID).NotTo(BeEmpty(), "%v", scope.Status.Conditions)
	job := &batchv1.Job{}
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, job)).To(Succeed())
	n.jobs = append(n.jobs, job)
	repo, err := n.r.stageRepository(scope)
	Expect(err).NotTo(HaveOccurred())
	input, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	checkout := slices.IndexFunc(job.Spec.Template.Spec.InitContainers, func(c corev1.Container) bool { return c.Name == "worktree-checkout" })
	Expect(checkout).To(BeNumerically(">=", 0))
	Expect(job.Spec.Template.Spec.InitContainers[checkout].Args).To(ContainElement("--branch=" + input.BaseCommit))
	completePlannerFixture(ctx, n.r, scope, n.project, job, proposal(input))
	n.reconcile(ctx, scope, 3)
	return input
}

// finish asserts that every charge is settled and removes the finished Jobs. A
// restarted manager derives its reservations from those Jobs.
func (n *nestedRun) finish(ctx context.Context) {
	GinkgoHelper()
	Expect(n.jobs).NotTo(BeEmpty())
	kept := make([]batchv1.Job, 0, len(n.jobs))
	for _, job := range n.jobs {
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(job), job)).To(Succeed())
		kept = append(kept, *job)
	}
	Expect(budget.OutstandingObligations(ctx, k8sClient, kept)).To(BeEmpty())
	for _, job := range n.jobs {
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, job, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
	}
}

// A nested Stage with a dependent sibling is sent back. The sibling named
// revision 1 before any plan existed, in a manifest that is sealed since. It
// has to wait for revision 2 and plan from that, and nothing else may stop.
func assertNestedPlanSentBackAPI(ctx context.Context, r *StageReconciler, parent *tidev1.Stage, project *tidev1.Project, tasks []byte) {
	GinkgoHelper()
	n := startNestedRun(ctx, r, parent, project)
	work, check := n.children["work"], n.children["check"]
	pins := check.Spec.DeepCopy()
	Expect(pins.PlanningPrerequisites[0].Revision).To(Equal(int64(1)))
	proposal := func(*stageadmission.PlannerInput) []byte { return tasks }

	n.plan(ctx, work, 1, proposal)
	Expect(work.Spec.Plan.Revision).To(Equal(int64(1)), "%v", work.Status.Conditions)
	Expect(n.sendBack(ctx, work)).To(Succeed())
	n.plan(ctx, work, 2, proposal)
	Expect(work.Spec.Plan.Revision).To(Equal(int64(2)), "%v", work.Status.Conditions)
	n.reconcile(ctx, check, 1)
	Expect(check.Status.PlannerExecution).To(BeNil(), "the dependent plans only from an approved plan")
	n.approve(ctx, work)
	Expect(work.Status.AdmittedRevision.Key.Revision).To(Equal(int64(2)))

	n.reconcile(ctx, check, 1)
	Expect(check.Status.PlannerExecution).NotTo(BeNil(), "%v", check.Status.Conditions)
	Expect(check.Spec.PlanningPrerequisites).To(Equal(pins.PlanningPrerequisites), "the sealed pin stays as it was reviewed")
	Expect(check.Spec.ExecutionDependencies).To(Equal(pins.ExecutionDependencies))
	n.reconcile(ctx, parent, 1)
	Expect(r.verifyContainingAdmission(ctx, check)).To(Succeed())
	n.finish(ctx)
}

// Accepted work turns out to be wrong while one consumer waits with a plan and
// another has none. The operator replaces it and sends the waiting plan back.
// Both consumers then plan from the corrected commit, the plan written before
// cannot be approved, and the parent accepts the result.
func assertNestedCorrectionAPI(ctx context.Context, r *StageReconciler, parent *tidev1.Stage, project *tidev1.Project, tasks []byte) {
	GinkgoHelper()
	repo, err := r.stageRepository(parent)
	Expect(err).NotTo(HaveOccurred())
	branch := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
	base := plumbing.NewHash(project.Status.Git.BaseSHA)
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(branch, base))).To(Succeed())
	r.Deps.VerifierImage = "example.invalid/verifier@sha256:" + strings.Repeat("b", 64)
	r.Deps.VerifyDefaults = VerifyDefaults{Vendor: "openai", Model: "fixture-check-model"}
	r.OutcomeDispatchEnabled = true
	n := startNestedRun(ctx, r, parent, project)
	work, check, late := n.children["work"], n.children["check"], n.children["apart"]
	// deliver stands for the accepted Tasks of a Stage: the run branch moves on.
	deliver := func() string {
		GinkgoHelper()
		tip, err := repo.Reference(branch, false)
		Expect(err).NotTo(HaveOccurred())
		next := acceptedWorkFixture(repo, tip.Hash())
		Expect(repo.Storer.SetReference(plumbing.NewHashReference(branch, next))).To(Succeed())
		return next.String()
	}
	// A planner cites a file at the commit that it read.
	proposal := func(input *stageadmission.PlannerInput) []byte {
		GinkgoHelper()
		var wire map[string]json.RawMessage
		Expect(json.Unmarshal(tasks, &wire)).To(Succeed())
		read := project.DeepCopy()
		read.Status.Git.BaseSHA = input.BaseCommit
		setNoWorkProposal(wire, read, "")
		raw, err := json.Marshal(wire)
		Expect(err).NotTo(HaveOccurred())
		return raw
	}

	n.plan(ctx, work, 1, proposal)
	// Work without Tasks is checked as soon as it is approved.
	first := deliver()
	n.approve(ctx, work)
	n.reconcile(ctx, check, 1)
	Expect(check.Status.PlannerExecution).To(BeNil(), "a consumer planned before the work it waits for was accepted")
	n.accept(ctx, work, repo)
	Expect(n.plan(ctx, check, 1, proposal).BaseCommit).To(Equal(first), "the consumer's planner reads the accepted work")
	Expect(check.Spec.Plan).NotTo(BeNil(), "%v", check.Status.Conditions)
	Expect(meta.FindStatusCondition(check.Status.Conditions, "Ready").Reason).To(Equal("ApprovalRequired"))
	n.expectPublishable(ctx, repo, check, map[string]bool{
		first: true,
		// An earlier manager planned every Stage from the Project base.
		base.String(): true,
		commitFilesFixture(repo, base, map[string][]byte{"other.md": []byte("unrelated work")}).String(): false,
	})

	n.propose(ctx, work, repo, nil)
	corrected := deliver()
	n.approve(ctx, work)
	n.reconcile(ctx, work, 1)
	Expect(work.Status.Rescope.State).To(Equal("Complete"), "%v", work.Status.Conditions)
	Expect(operator.ApproveStage(ctx, n.admission, check.Namespace, "stage/"+check.Name, n.reviewed(check))).To(MatchError(ContainSubstring("request-changes")), "a plan written from replaced work was approved")
	n.reconcile(ctx, check, 1)
	outdated := meta.FindStatusCondition(check.Status.Conditions, "Ready")
	Expect(outdated.Reason).To(Equal(stageadmission.PlanOutdatedReason))
	Expect(outdated.Message).To(ContainSubstring("tide request-changes stage/" + check.Name))
	Expect(check.Status.AdmittedRevision).To(BeNil())
	Expect(check.Spec.PlanningPrerequisites[0].Revision).To(Equal(int64(1)), "a plan that waits keeps the pins it was written for")

	// The operator may send the plan back before the correction is accepted.
	Expect(n.sendBack(ctx, check)).To(Succeed())
	n.reconcile(ctx, check, 3)
	Expect(check.Spec.PlanningPrerequisites[0].Revision).To(Equal(int64(2)), "%v", check.Status.Conditions)
	Expect(check.Spec.ExecutionDependencies[0].Revision).To(Equal(int64(2)))
	Expect(check.Status.PlannerExecution.Attempt).To(Equal(int32(1)), "the planner started before the correction was accepted")
	n.accept(ctx, work, repo)
	Expect(work.Status.VerificationExecution.Revision.Revision).To(Equal(int64(2)))
	revised := n.plan(ctx, check, 2, proposal)
	Expect(revised.BaseCommit).To(Equal(corrected), "the planner reads the correction")
	Expect(revised.Scope.PlanningPrerequisites[0].Revision).To(Equal(int64(2)))
	Expect(check.Spec.Plan.Revision).To(Equal(int64(2)), "%v", check.Status.Conditions)
	n.approve(ctx, check)
	n.accept(ctx, check, repo)

	// This one had no plan, so it needed nobody.
	n.reconcile(ctx, late, 2)
	revisions := map[string]int64{}
	for _, pin := range late.Spec.PlanningPrerequisites {
		revisions[pin.Target.Name] = pin.Revision
	}
	Expect(revisions).To(Equal(map[string]int64{work.Name: 2, check.Name: 1}), "%v", late.Status.Conditions)
	Expect(n.plan(ctx, late, 1, proposal).BaseCommit).To(Equal(corrected))
	n.approve(ctx, late)
	n.accept(ctx, late, repo)

	n.reconcile(ctx, parent, 1)
	n.accept(ctx, parent, repo)
	accepted, err := stageadmission.ReadOutcomeSubject(ctx, k8sClient, repo, parent)
	Expect(err).NotTo(HaveOccurred())
	recorded := map[string]int64{}
	for _, child := range accepted.Children {
		recorded[child.Binding.ChildKey] = child.Binding.Revision
	}
	Expect(recorded).To(Equal(map[string]int64{"work": 2, "check": 2, "apart": 1}))
	n.finish(ctx)
}

// A nested Stage was accepted and is replaced by a revision with a Task. The
// Task's first attempt runs out of time after the accepted work moved the run
// branch. It continues in the same revision, on the accepted work, and the
// Project's approvals, the earlier acceptance and the branch stay as they were.
func assertNestedRecoveryAPI(ctx context.Context, r *StageReconciler, parent *tidev1.Stage, project *tidev1.Project, tasks []byte) {
	GinkgoHelper()
	repo, err := r.stageRepository(parent)
	Expect(err).NotTo(HaveOccurred())
	branch := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
	base := plumbing.NewHash(project.Status.Git.BaseSHA)
	r.Deps.VerifierImage = "example.invalid/verifier@sha256:" + strings.Repeat("b", 64)
	r.Deps.VerifyDefaults = VerifyDefaults{Vendor: "openai", Model: "fixture-check-model"}
	r.OutcomeDispatchEnabled = true
	n := startNestedRun(ctx, r, parent, project)
	scope := n.children["work"]
	n.plan(ctx, scope, 1, func(input *stageadmission.PlannerInput) []byte {
		GinkgoHelper()
		var wire map[string]json.RawMessage
		Expect(json.Unmarshal(tasks, &wire)).To(Succeed())
		setNoWorkProposal(wire, project, "")
		raw, err := json.Marshal(wire)
		Expect(err).NotTo(HaveOccurred())
		return raw
	})
	delivered := acceptedWorkFixture(repo, base)
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(branch, delivered))).To(Succeed())
	n.approve(ctx, scope)
	n.accept(ctx, scope, repo)
	first := scope.Status.VerificationExecution.DeepCopy()

	n.propose(ctx, scope, repo, tasks)
	n.approve(ctx, scope)
	n.reconcile(ctx, scope, 1)
	Expect(scope.Status.AdmittedRevision.Key.Revision).To(Equal(int64(2)), "%v", scope.Status.Conditions)
	approved := scope.Status.AdmittedRevision.DeepCopy()
	var list tidev1.TaskList
	Expect(k8sClient.List(ctx, &list, client.InNamespace(scope.Namespace))).To(Succeed())
	members := slices.DeleteFunc(list.Items, func(task tidev1.Task) bool {
		return task.Spec.StageRef == nil || task.Spec.StageRef.UID != string(scope.UID)
	})
	Expect(members).To(HaveLen(1), "%v", scope.Status.Conditions)
	work := &members[0]
	Expect(work.Spec.StageRef.Revision).To(Equal(int64(2)))

	tr := &TaskReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), StageWorkspaceRoot: r.WorkspaceRoot, SharedPVCName: r.SharedPVCName, StageTaskDispatchEnabled: true,
		Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: budget.NewReservationStore(), ReserveEstimateCents: 250, SigningKey: []byte(strings.Repeat("k", 32)), CredproxyImage: "proxy:fixture", TidePushImage: "push:fixture",
			HelmProviderDefaults: ProviderDefaults{Image: "example.invalid/executor@sha256:" + strings.Repeat("a", 64)}, VerifierImage: r.Deps.VerifierImage, VerifyDefaults: r.Deps.VerifyDefaults,
			EndpointAdmission: &podjob.EndpointAdmission{Reader: k8sClient, ExecutorCapacity: 4096, ReadyForDispatch: func() bool { return true }}}}
	run := &taskAttempts{parent: r, tr: tr, project: project, work: work, repo: repo, reconcile: func(task *tidev1.Task) error {
		_, err := tr.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		return err
	}}
	job := run.started(ctx, 1)
	n.jobs = append(n.jobs, job)
	Expect(taskJobCheckout(job)).To(ContainElement("--branch="+delivered.String()), "the Task builds on the accepted work")
	half := run.save(ctx, "out.txt", "first half\n")
	run.outOfTime(job)
	run.restart()
	job = run.started(ctx, 2)
	n.jobs = append(n.jobs, job)
	run.expectContinues(job, half, 1)
	n.reconcile(ctx, scope, 1)
	Expect(scope.Status.AdmittedRevision).To(Equal(approved), "a recovery must not touch the approved revision")
	tip, err := repo.Reference(branch, false)
	Expect(err).NotTo(HaveOccurred())
	Expect(tip.Hash()).To(Equal(delivered), "unfinished work moved the run branch")

	candidate := run.save(ctx, "out.txt", "finished\n")
	finishStageExecutorFixture(ctx, r, project, work, job)
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(branch, delivered))).To(Succeed())
	accepted := run.check(ctx, 1, delivered.String(), dispatch.VerdictApproved)
	n.jobs = append(n.jobs, run.job(ctx, work.Status.StageCheckExecution.JobName))
	Expect(accepted).NotTo(BeElementOf(half, candidate))
	run.until("acceptance", func() bool { return meta.IsStatusConditionTrue(work.Status.Conditions, "StageReady") })
	_, record, err := stageadmission.VerifyAcceptedTask(ctx, k8sClient, repo, work)
	Expect(err).NotTo(HaveOccurred())
	Expect(record.Execution.Attempt).To(Equal(int32(2)))
	Expect(record.Integration.BaseCommit).To(Equal(delivered.String()))
	Expect(first.Revision.Revision).To(Equal(int64(1)), "the first revision's acceptance stays its own")
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	n.finish(ctx)
	run.release(ctx)
}

// expectPublishable asks whether the scope's waiting plan may still be published
// if its planner had read each of the commits.
func (n *nestedRun) expectPublishable(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, read map[string]bool) {
	GinkgoHelper()
	input, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(n.project), n.project)).To(Succeed())
	for commit, publishable := range read {
		input.BaseCommit = commit
		err := n.r.checkStagePlanPublication(ctx, repo, scope, n.project, input)
		Expect(err == nil).To(Equal(publishable), "planner read %s: %v", commit, err)
	}
}

// accept runs the scope's independent check, which approves it.
func (n *nestedRun) accept(ctx context.Context, scope *tidev1.Stage, repo *gogit.Repository) {
	GinkgoHelper()
	n.r.Deps.Reservations = budget.NewReservationStore()
	n.reconcile(ctx, scope, 2)
	e := scope.Status.VerificationExecution
	Expect(e).NotTo(BeNil(), "%v", scope.Status.Conditions)
	Expect(e.Revision).To(Equal(scope.Status.AdmittedRevision.Key), "%v", scope.Status.Conditions)
	Expect(e.JobUID).NotTo(BeEmpty(), "%v", scope.Status.Conditions)
	job := &batchv1.Job{}
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, job)).To(Succeed())
	n.jobs = append(n.jobs, job)
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope)
	Expect(err).NotTo(HaveOccurred())
	in, err := input.Envelope(e)
	Expect(err).NotTo(HaveOccurred())
	result := &dispatch.StageOutcomeCheckResult{StageOutcomeCheckContext: *in.StageOutcomeCheck, Artifacts: []dispatch.StageTaskArtifactCheck{}, JobUID: string(job.UID), CheckedCommit: input.Subject.BaseCommit}
	if input.Subject.Scope.PriorPlan.NoWork != nil {
		result.NoWork = &dispatch.StageOutcomeNoWorkResult{Verdict: dispatch.VerdictApproved, Reason: "The committed file holds the outcome"}
	}
	for _, criterion := range input.Subject.Scope.PriorPlan.Acceptance {
		result.Criteria = append(result.Criteria, dispatch.StageOutcomeCriterionResult{ID: criterion.ID, Verdict: dispatch.VerdictApproved, Reason: "Confirmed the content"})
	}
	for _, command := range in.Verify.Commands {
		result.Commands = append(result.Commands, dispatch.StageTaskCommandResult{Command: command})
	}
	finished := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	data, err := json.Marshal(dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), LoopRunID: in.LoopRunID, AttemptID: e.ID,
		TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: finished.Time, Usage: dispatch.Usage{EstimatedCostCents: 13, InputTokens: 16, OutputTokens: 4},
		Verdict: &dispatch.GateDecision{Verdict: dispatch.VerdictApproved}, Git: &dispatch.GitOutput{HeadSHA: result.CheckedCommit}, StageOutcomeCheck: result})
	Expect(err).NotTo(HaveOccurred())
	dir := filepath.Join(n.r.WorkspaceRoot, string(n.project.UID), "workspace", "envelopes", e.ID)
	Expect(os.MkdirAll(dir, 0750)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(dir, "out.json"), data, 0600)).To(Succeed())
	job.Status.StartTime = e.DispatchStartedAt.DeepCopy()
	job.Status.CompletionTime, job.Status.Succeeded = &finished, 1
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: "True", LastTransitionTime: finished}, {Type: batchv1.JobComplete, Status: "True", LastTransitionTime: finished}}
	Expect(k8sClient.Status().Update(ctx, job)).To(Succeed())
	n.reconcile(ctx, scope, 2)
	Expect(meta.IsStatusConditionTrue(scope.Status.Conditions, "Ready")).To(BeTrue(), "%v", scope.Status.Conditions)
}

// propose rescopes the scope's accepted work to a proposal that the Project
// supplies, which then waits for approval. The proposal has the one Task of
// tasks, or says that the work is there already.
func (n *nestedRun) propose(ctx context.Context, scope *tidev1.Stage, repo *gogit.Repository, tasks []byte) {
	GinkgoHelper()
	chain, err := stageadmission.ReadAncestry(ctx, k8sClient, scope)
	Expect(err).NotTo(HaveOccurred())
	owner := string(n.project.UID)
	goal := scope.Spec.Goal + ", with the reported faults corrected"
	manifest := &stageadmission.ChildManifest[stageadmission.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stageadmission.ManifestChild[stageadmission.StageProposal]{}}
	children, err := json.Marshal(manifest)
	Expect(err).NotTo(HaveOccurred())
	document := []byte("# Correct the reported faults\n")
	files := map[string][]byte{"plan.md": document}
	var work *stageadmission.ChildManifest[stageadmission.TaskProposal]
	if tasks != nil {
		var wire struct {
			Manifest    *stageadmission.ChildManifest[stageadmission.TaskProposal] `json:"manifest"`
			TaskPrompts map[string]string                                          `json:"taskPrompts"`
		}
		Expect(json.Unmarshal(tasks, &wire)).To(Succeed())
		work = wire.Manifest
		work.Children = slices.DeleteFunc(work.Children, func(child stageadmission.ManifestChild[stageadmission.TaskProposal]) bool {
			return child.ChildKey != "work"
		})
		Expect(work.Children).To(HaveLen(1))
		work.Children[0].Spec.PromptPath = "work.md"
		files["work.md"] = []byte("Correct the output")
		children, err = json.Marshal(work)
		Expect(err).NotTo(HaveOccurred())
	}
	files["manifest.json"] = children
	planned := commitFilesFixture(repo, plumbing.NewHash(n.project.Status.Git.BaseSHA), files)
	supplied := func(commit plumbing.Hash, path string, data []byte) tidev1.StageArtifactRef {
		return tidev1.StageArtifactRef{Path: path, Commit: commit.String(), SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), SourceUID: owner}
	}
	plan := &tidev1.StagePlanBinding{Revision: scope.Spec.Plan.Revision + 1, ChildMode: "stages", Artifact: supplied(planned, "plan.md", document), ChildrenManifest: supplied(planned, "manifest.json", children),
		Acceptance: scope.Spec.Plan.Acceptance, NoWork: &tidev1.StageNoWork{Reason: "The correction is committed", EvidenceRefs: []tidev1.StageArtifactRef{supplied(plumbing.NewHash(n.project.Status.Git.BaseSHA), "children.json", []byte("base repository fixture"))}}}
	if work != nil {
		plan.ChildMode, plan.NoWork = work.ChildMode, nil
	}
	policy := stageadmission.ResolvePolicy(chain.PolicyLayers()...)
	replaced := &tidev1.Stage{Spec: tidev1.StageSpec{Goal: goal, Plan: plan}}
	if work != nil {
		plan.Digest, err = stageadmission.ManifestPlanDigest(replaced, work, policy)
	} else {
		plan.Digest, err = stageadmission.ManifestPlanDigest(replaced, manifest, policy)
	}
	Expect(err).NotTo(HaveOccurred())
	review, err := json.Marshal(stageadmission.StageProposal{Title: "Corrected", Goal: goal, Plan: plan})
	Expect(err).NotTo(HaveOccurred())
	proposed := commitFilesFixture(repo, planned, map[string][]byte{"review.json": review})
	Expect(repo.Storer.SetReference(plumbing.NewHashReference(pkggit.RescopeProposalReference(owner, proposed.String()), proposed))).To(Succeed())

	request := scope.DeepCopy()
	request.Spec.Rescope = &tidev1.StageRescope{RequestID: "correct-" + scope.Name[:12], From: scope.Status.AdmittedRevision.Key, ToRevision: plan.Revision, Mode: "drain", Reason: "correct the reported faults",
		RequestedAt: metav1.NewTime(time.Now().UTC().Truncate(time.Second)), Replacement: supplied(proposed, "review.json", review)}
	Expect(n.admission.Patch(ctx, request, client.MergeFromWithOptions(scope, client.MergeFromWithOptimisticLock{}))).To(Succeed())
	for range 8 {
		n.reconcile(ctx, scope, 1)
		if pending := scope.Status.PendingRevision; pending != nil && pending.Key.Revision == plan.Revision {
			break
		}
	}
	Expect(scope.Status.PendingRevision.Key.Revision).To(Equal(plan.Revision), "%v", scope.Status.Conditions)
	// The person who approves it has to be able to read what was recorded.
	chain, err = stageadmission.ReadAncestry(ctx, k8sClient, scope)
	Expect(err).NotTo(HaveOccurred())
	shown, err := stageadmission.ReadPlanRevision(ctx, repo, chain, *scope.Spec.Plan)
	Expect(err).NotTo(HaveOccurred())
	Expect(shown.Document).To(Equal(string(document)))
	Expect(shown.Planner).To(BeNil())
}

// commitFilesFixture commits files at the root of a tree on top of parent.
func commitFilesFixture(repo *gogit.Repository, parent plumbing.Hash, files map[string][]byte) plumbing.Hash {
	GinkgoHelper()
	store := func(value interface {
		Encode(plumbing.EncodedObject) error
	}) plumbing.Hash {
		GinkgoHelper()
		encoded := &plumbing.MemoryObject{}
		Expect(value.Encode(encoded)).To(Succeed())
		hash, err := repo.Storer.SetEncodedObject(encoded)
		Expect(err).NotTo(HaveOccurred())
		return hash
	}
	tree := &object.Tree{}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		blob := &plumbing.MemoryObject{}
		blob.SetType(plumbing.BlobObject)
		_, err := blob.Write(files[name])
		Expect(err).NotTo(HaveOccurred())
		hash, err := repo.Storer.SetEncodedObject(blob)
		Expect(err).NotTo(HaveOccurred())
		tree.Entries = append(tree.Entries, object.TreeEntry{Name: name, Mode: filemode.Regular, Hash: hash})
	}
	author := object.Signature{Name: "Fixture", Email: "fixture@example.invalid", When: time.Unix(1000, 0).UTC()}
	return store(&object.Commit{Author: author, Committer: author, TreeHash: store(tree), ParentHashes: []plumbing.Hash{parent}, Message: "fixture supplied files"})
}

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

	job := startPlanner(first.Status.PlannerExecution.Attempt + 1)
	finished := reportPlannerFixture(r, scope, project, dispatch.EnvelopeOut{ExitCode: 1, Reason: "agent-error: no complete plan", TerminalReason: dispatch.TerminalReasonToolFailure})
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
	completePlannerFixture(ctx, r, scope, project, job, proposal)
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
