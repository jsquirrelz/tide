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
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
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

type stageTaskDispatchFault struct {
	client.Client
	lane     string
	boundary string
	failure  error
	creates  int
}

func (c *stageTaskDispatchFault) Status() client.SubResourceWriter {
	return &stageTaskDispatchStatusFault{SubResourceWriter: c.Client.Status(), owner: c}
}

type stageTaskDispatchStatusFault struct {
	client.SubResourceWriter
	owner *stageTaskDispatchFault
}

func (w *stageTaskDispatchStatusFault) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
		return err
	}
	task, ok := obj.(*tidev1.Task)
	if !ok || task.Status.StageExecution == nil {
		return nil
	}
	e := task.Status.StageExecution
	if w.owner.lane == "verifier" {
		check := task.Status.StageCheckExecution
		if check == nil {
			return nil
		}
		e = &tidev1.StageTaskExecution{JobUID: check.JobUID, Reservation: check.Reservation}
		if w.owner.boundary == "check-output" && check.Output != nil {
			w.owner.boundary = ""
			return w.owner.failure
		}
	}
	boundary := "intent"
	if e.JobUID != "" {
		boundary = "binding"
	} else if e.Reservation != nil {
		boundary = "reservation"
	}
	if w.owner.boundary == boundary {
		w.owner.boundary = ""
		return w.owner.failure
	}
	return nil
}

func (w *stageTaskDispatchStatusFault) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	if err := w.SubResourceWriter.Patch(ctx, obj, patch, opts...); err != nil {
		return err
	}
	if w.owner.lane != "verifier" {
		return nil
	}
	boundary := ""
	switch current := obj.(type) {
	case *tidev1.Task:
		if current.Status.StageCheckExecution != nil && current.Status.StageCheckExecution.Settled {
			boundary = "check-settlement"
		}
	case *tidev1.Project:
		if current.Status.Budget.PendingUsage != nil {
			boundary = "project-pending"
		} else {
			boundary = "project-clear"
		}
	}
	if boundary != "" && w.owner.boundary == boundary {
		w.owner.boundary = ""
		return w.owner.failure
	}
	return nil
}

func (c *stageTaskDispatchFault) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if err := c.Client.Create(ctx, obj, opts...); err != nil {
		return err
	}
	if _, ok := obj.(*batchv1.Job); ok {
		c.creates++
		if c.boundary == "create" {
			c.boundary = ""
			return c.failure
		}
	}
	return nil
}

func (c *stageTaskDispatchFault) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	if err := c.Client.Patch(ctx, obj, patch, opts...); err != nil {
		return err
	}
	if job, ok := obj.(*batchv1.Job); ok && c.boundary == "activation" && job.Annotations[stageJobActivatedAnnotation] != "" {
		c.boundary = ""
		return c.failure
	}
	return nil
}

// Real admission/Git/API/transport composition with write-boundary response
// loss. Envtest supplies no Job controller, executor or inference provider.
func assertStageTaskNormalDispatch(ctx context.Context, parent *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, accept bool) {
	var tasks tidev1.TaskList
	Expect(k8sClient.List(ctx, &tasks, client.InNamespace(scope.Namespace))).To(Succeed())
	var work, dependent *tidev1.Task
	for n := range tasks.Items {
		task := &tasks.Items[n]
		if task.Spec.StageRef == nil || task.Spec.StageRef.UID != string(scope.UID) {
			continue
		}
		if len(task.Spec.ExecutionDependencies) == 0 {
			work = task
		} else {
			dependent = task
		}
	}
	Expect(work).NotTo(BeNil())
	Expect(dependent).NotTo(BeNil())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	project.Spec.Budget.AbsoluteCapCents = 1
	if project.Annotations == nil {
		project.Annotations = map[string]string{}
	}
	project.Annotations["tideproject.k8s/bypass-budget"] = "true"
	Expect(k8sClient.Update(ctx, project)).To(Succeed())
	fault := &stageTaskDispatchFault{Client: k8sClient, failure: errors.New("lost composed Task dispatch response")}
	ready := false
	store := budget.NewReservationStore()
	// This suite shares an API server with legacy fixtures. Retain their
	// worker occupancy and give this composition exactly one additional slot.
	prior := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{GenerateName: "prior-executor-", Namespace: scope.Namespace, Labels: map[string]string{"tideproject.k8s/role": "executor", "tideproject.k8s/project-uid": "other-fixture"}}, Spec: batchv1.JobSpec{Suspend: new(true), Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{RestartPolicy: corev1.RestartPolicyNever, Containers: []corev1.Container{{Name: "executor", Image: "example.invalid/prior:fixture"}}}}}}
	Expect(k8sClient.Create(ctx, prior)).To(Succeed())
	DeferCleanup(func() {
		Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), prior, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
	})
	var initialJobs batchv1.JobList
	Expect(k8sClient.List(ctx, &initialJobs, client.MatchingLabels{"tideproject.k8s/role": "executor"}, client.Limit(4097))).To(Succeed())
	Expect(initialJobs.Continue).To(BeEmpty())
	Expect(len(initialJobs.Items)).To(BeNumerically("<=", 4096))
	initialOccupancy := 0
	for n := range initialJobs.Items {
		job := &initialJobs.Items[n]
		if !isJobSucceeded(job) && !isJobFailed(job) || job.Status.Active > 0 {
			initialOccupancy++
		}
	}
	tr := &TaskReconciler{Client: fault, Scheme: k8sClient.Scheme(), StageWorkspaceRoot: parent.WorkspaceRoot, SharedPVCName: parent.SharedPVCName,
		Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: store, ReserveEstimateCents: 250, SigningKey: []byte(strings.Repeat("k", 32)), CredproxyImage: "proxy:fixture", TidePushImage: "push:fixture",
			HelmProviderDefaults: ProviderDefaults{Image: "example.invalid/executor@sha256:" + strings.Repeat("a", 64)},
			EndpointAdmission:    &podjob.EndpointAdmission{Reader: k8sClient, ExecutorCapacity: initialOccupancy + 1, ReadyForDispatch: func() bool { return ready }},
		},
	}
	probe := stageTaskAdmissionReadProbe(tr)
	var lastResult ctrl.Result
	reconcileCtx := ctx
	reconcile := func(task *tidev1.Task) error {
		finishProbe := probe(task)
		var err error
		lastResult, err = tr.Reconcile(reconcileCtx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		finishProbe(err)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		return err
	}
	Expect(reconcile(work)).To(Succeed(), "production gate must retain observation without intent")
	Expect(work.Status.StageExecution).To(BeNil())
	tr.StageTaskDispatchEnabled = true
	Expect(reconcile(work)).NotTo(Succeed(), "recovery readiness gates preparation")
	Expect(work.Status.StageExecution).To(BeNil())
	ready = true
	Expect(reconcile(dependent)).To(Succeed(), "unaccepted prerequisite must hold without an error retry")
	Expect(lastResult.RequeueAfter).To(Equal(30 * time.Second))
	waiting := meta.FindStatusCondition(dependent.Status.Conditions, stageWaitingCondition)
	Expect(waiting).NotTo(BeNil(), "a held prerequisite must be visible on the Task")
	Expect(waiting.Status).To(Equal(metav1.ConditionTrue))
	Expect(waiting.Reason).To(BeElementOf("TaskAcceptancePending", "TaskAcceptanceMissing", "StageAcceptancePending", "StageAcceptanceMissing", "PrerequisiteRevisionChanged"))
	Expect(dependent.Status.StageExecution).To(BeNil())
	Expect(store.TotalReservedForProject(project)).To(BeZero())
	assertStageTaskWorkHeld(ctx, project, func() {
		Expect(reconcile(work)).To(Succeed(), "a Project hold must stop executor admission without an error retry")
		Expect(lastResult.RequeueAfter).To(Equal(30 * time.Second))
		held := meta.FindStatusCondition(work.Status.Conditions, stageWaitingCondition)
		Expect(held).NotTo(BeNil(), "a Project hold must be visible on the Task")
		Expect(held.Status).To(Equal(metav1.ConditionTrue))
		Expect(held.Reason).To(BeElementOf("ExecutionHeld", "VerificationHalted"))
		Expect(work.Status.StageExecution).To(BeNil())
		Expect(fault.creates).To(BeZero())
		Expect(store.TotalReservedForProject(project)).To(BeZero())
	})
	interruptions := make([]map[string]any, 0, 5)
	// Guards between two writes share one full input verification.
	fullVerifications := map[string]int{"create": 1, "binding": 1}
	for _, boundary := range []string{"intent", "reservation", "create", "binding", "activation"} {
		fault.boundary = boundary
		var verifications *admissionVerifications
		reconcileCtx, verifications = countAdmissionVerifications(ctx, "executor")
		err := reconcile(work)
		reconcileCtx = ctx
		if want, ok := fullVerifications[boundary]; ok {
			Expect(verifications.full()).To(Equal(want), "%s: %d guards verified input", boundary, verifications.guards)
		}
		Expect(errors.Is(err, fault.failure)).To(BeTrue(), "%s: %v", boundary, err)
		Expect(fault.boundary).To(BeEmpty(), boundary)
		Expect(work.Status.StageExecution).NotTo(BeNil())
		interruptions = append(interruptions, map[string]any{"boundary": boundary, "taskResourceVersion": work.ResourceVersion, "execution": work.Status.StageExecution.DeepCopy(), "jobCreates": fault.creates})
		if boundary == "intent" {
			Expect(work.Status.StageExecution.Reservation).To(BeNil())
		}
		if boundary == "reservation" {
			Expect(work.Status.StageExecution.Reservation.Cents).To(Equal(int64(250)))
			Expect(work.Status.StageExecution.DispatchStartedAt).To(BeNil())
			// A known shared-worker refusal must not become an uncertain
			// creation attempt, even after repeated production reconciliation.
			tr.Deps.EndpointAdmission.ExecutorCapacity = initialOccupancy
			for range 2 {
				Expect(reconcile(work)).To(Succeed(), "full executor capacity is a polled hold")
				Expect(lastResult.RequeueAfter).To(Equal(10 * time.Second))
				Expect(meta.FindStatusCondition(work.Status.Conditions, stageWaitingCondition).Reason).To(Equal("ExecutorCapacityFull"))
				Expect(work.Status.StageExecution.DispatchStartedAt).To(BeNil(), "capacity refusal recorded Job creation intent")
				Expect(work.Status.StageExecution.JobUID).To(BeEmpty())
				Expect(work.Status.StageExecution.Settled).To(BeFalse())
				Expect(work.Status.StageExecution.SettledCostCents).To(BeZero())
				Expect(fault.creates).To(BeZero())
			}
			tr.Deps.EndpointAdmission.ExecutorCapacity = initialOccupancy + 1
			// Restart with an empty local store; durable receipt recovers coverage.
			store = budget.NewReservationStore()
			tr.Deps.Reservations = store
		}
	}
	Expect(fault.creates).To(Equal(1))
	Expect(work.Status.StageExecution.JobUID).NotTo(BeEmpty())
	var job batchv1.Job
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: work.Namespace, Name: work.Status.StageExecution.JobName}, &job)).To(Succeed())
	Expect(*job.Spec.Suspend).To(BeFalse())
	Expect(job.Annotations[stageJobActivatedAnnotation]).To(Equal(string(job.UID)))
	Expect(reconcile(work)).To(Succeed(), "activated execution must reach completion observation")
	Expect(fault.creates).To(Equal(1))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Annotations[budget.StageBypassClaimAnnotation]).To(Equal(string(project.UID) + "/" + string(work.UID) + "/" + work.Status.StageExecution.ID))
	Expect(project.Annotations["tideproject.k8s/bypass-budget"]).To(BeEmpty())
	if project.Annotations["test.tideproject.k8s/executor-failure"] == "true" {
		assertStageTaskExecutorFailedAPI(ctx, tr, scope, project, work, dependent, &job, reconcile)
		Expect(fault.creates).To(Equal(1), "a failed executor must not start another attempt")
		return
	}
	// Hold new admission and disable dispatch while completing this original Job.
	tr.StageTaskDispatchEnabled = false
	ready = false
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold"})
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	finishStageExecutorFixture(ctx, parent, project, work, &job)
	Expect(reconcile(work)).To(Succeed())
	Expect(work.Status.StageExecution.State).To(Equal(stageExecutionCompleted))
	Expect(work.Status.StageExecution.Settled).To(BeTrue())
	Expect(*work.Status.StageExecution.SettledCostCents).To(Equal(int64(41)))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(78)))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(store.TotalReservedForProject(project)).To(BeZero())
	repo, err := openStageRepository(parent.WorkspaceRoot, string(project.UID))
	Expect(err).NotTo(HaveOccurred())
	Expect(readStageTaskSettlement(ctx, repo, work)).To(Succeed())
	if evidencePath := os.Getenv("TIDE_STAGE_TASK_DISPATCH_EVIDENCE"); evidencePath != "" {
		evidence := map[string]any{
			"qualification": "envtest admission composition; fixture terminal status/output; no Pod or inference execution",
			"workers":       map[string]any{"initialOccupancy": initialOccupancy, "capacity": initialOccupancy + 1, "retainedPriorJobUID": prior.UID},
			"project":       map[string]any{"name": project.Name, "namespace": project.Namespace, "uid": project.UID, "resourceVersion": project.ResourceVersion, "budget": project.Status.Budget},
			"stage":         map[string]any{"name": scope.Name, "uid": scope.UID, "admission": scope.Status.AdmittedRevision},
			"task":          map[string]any{"name": work.Name, "uid": work.UID, "resourceVersion": work.ResourceVersion, "execution": work.Status.StageExecution},
			"dependent":     map[string]any{"name": dependent.Name, "uid": dependent.UID, "prerequisites": dependent.Spec.ExecutionDependencies, "execution": dependent.Status.StageExecution},
			"job":           map[string]any{"name": job.Name, "uid": job.UID, "resourceVersion": job.ResourceVersion, "status": job.Status, "suspend": job.Spec.Suspend, "activatedUID": job.Annotations[stageJobActivatedAnnotation]},
			"interruptions": interruptions,
		}
		raw, err := json.MarshalIndent(evidence, "", "  ")
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(evidencePath, append(raw, '\n'), 0600)).To(Succeed())
	}
	Expect(k8sClient.Delete(ctx, &job, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
	Expect(reconcile(work)).To(Succeed())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(78)))
	Expect(dependent.Status.StageExecution).To(BeNil())
	assertStageTaskCheckNormalDispatch(ctx, tr, work, project, &ready, accept)
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(work), work)).To(Succeed())
	work.Finalizers = slices.DeleteFunc(work.Finalizers, func(value string) bool { return value == budget.StageTaskAccountingFinalizer })
	Expect(k8sClient.Update(ctx, work)).To(Succeed())
	_, _, err = stageadmission.RecoverTaskOutput(ctx, repo, work)
	Expect(err).NotTo(HaveOccurred())
}

// Executor and verifier work pass through the same Project holds as planning.
// Neither a verification nor a failure halt may leave an attempt behind.
func assertStageTaskWorkHeld(ctx context.Context, project *tidev1.Project, refused func()) {
	GinkgoHelper()
	for _, hold := range []string{tidev1.ConditionVerifyHalt, tidev1.ConditionFailureHalt} {
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: hold, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold new work"})
		Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
		refused()
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		meta.RemoveStatusCondition(&project.Status.Conditions, hold)
		Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	}
}

// Dispatch stays enabled throughout. The original Job stops with an authentic
// failed result, so the Task needs a reviewed replacement, not another attempt.
func assertStageTaskExecutorFailedAPI(ctx context.Context, tr *TaskReconciler, scope *tidev1.Stage, project *tidev1.Project, work, dependent *tidev1.Task, job *batchv1.Job, reconcile func(*tidev1.Task) error) {
	GinkgoHelper()
	attempt := work.Status.StageExecution.DeepCopy()
	finished := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	writeStageTaskCheckFixture(tr.StageWorkspaceRoot, work, dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(work.UID), AttemptID: attempt.ID, ExitCode: 1, TerminalReason: dispatch.TerminalReasonToolFailure, CompletedAt: finished.Time, Usage: dispatch.Usage{EstimatedCostCents: 41, InputTokens: 100, OutputTokens: 20}})
	failStageTaskJobFixture(job, attempt.DispatchStartedAt, finished)
	for range 2 {
		Expect(reconcile(work)).To(Succeed())
	}
	failed := work.Status.StageExecution.DeepCopy()
	Expect(failed.ID).To(Equal(attempt.ID))
	Expect(failed.Attempt).To(Equal(int32(1)))
	Expect(failed.State).To(Equal(stageExecutionFailed))
	Expect(failed.Settled).To(BeTrue())
	Expect(failed.SettledCostCents).To(HaveValue(Equal(int64(41))))
	Expect(k8sClient.Delete(ctx, job, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
	// A restarted manager recovers the failure from the API and Git alone.
	tr.Deps.Reservations = budget.NewReservationStore()
	var version string
	for range 3 {
		Expect(reconcile(work)).To(Succeed())
		ready := meta.FindStatusCondition(work.Status.Conditions, "StageReady")
		Expect(ready.Status).To(Equal(metav1.ConditionFalse))
		Expect(ready.Reason).To(Equal("TaskExecutorFailed"), ready.Message)
		for _, want := range []string{attempt.ID, string(dispatch.TerminalReasonToolFailure), "tide rescope stage/" + scope.Name} {
			Expect(ready.Message).To(ContainSubstring(want))
		}
		Expect(work.Status.StageExecution).To(Equal(failed))
		Expect(work.Status.StageCheckExecution).To(BeNil(), "failed work must not reach an independent check")
		if version != "" {
			Expect(work.ResourceVersion).To(Equal(version), "an unchanged failure must not rewrite status")
		}
		version = work.ResourceVersion
	}
	Expect(reconcile(dependent)).To(Succeed())
	Expect(dependent.Status.StageExecution).To(BeNil(), "a failed prerequisite must hold its dependent")
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
	Expect(meta.IsStatusConditionTrue(scope.Status.Conditions, "Ready")).To(BeFalse())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(78)))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(project.Status.Budget.UnknownCostDispatches).To(BeZero())
	Expect(tr.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
	work.Finalizers = slices.DeleteFunc(work.Finalizers, func(value string) bool { return value == budget.StageTaskAccountingFinalizer })
	Expect(k8sClient.Update(ctx, work)).To(Succeed())
}

func finishStageExecutorFixture(ctx context.Context, parent *StageReconciler, project *tidev1.Project, work *tidev1.Task, job *batchv1.Job) {
	candidate := stageTaskCheckCandidateFixture(parent.WorkspaceRoot, project, work)
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(work.UID), AttemptID: work.Status.StageExecution.ID, ExitCode: 0, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Now().UTC().Truncate(time.Second), Git: &dispatch.GitOutput{HeadSHA: candidate}, Usage: dispatch.Usage{EstimatedCostCents: 41, InputTokens: 100, OutputTokens: 20}}
	raw, err := json.Marshal(out)
	Expect(err).NotTo(HaveOccurred())
	path := filepath.Join(parent.WorkspaceRoot, string(project.UID), "workspace", "envelopes", out.AttemptID, "out.json")
	Expect(os.MkdirAll(filepath.Dir(path), 0750)).To(Succeed())
	Expect(os.WriteFile(path, raw, 0600)).To(Succeed())
	job.Status.Succeeded = 1
	job.Status.StartTime = work.Status.StageExecution.DispatchStartedAt.DeepCopy()
	job.Status.CompletionTime = new(metav1.NewTime(out.CompletedAt))
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: "True", LastTransitionTime: *job.Status.CompletionTime}, {Type: batchv1.JobComplete, Status: "True", LastTransitionTime: *job.Status.CompletionTime}}
	Expect(k8sClient.Status().Update(ctx, job)).To(Succeed())

}
