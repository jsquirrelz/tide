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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func stageAdmissionLeaseVersions(ctx context.Context, namespace string) map[string]string {
	var leases coordinationv1.LeaseList
	Expect(k8sClient.List(ctx, &leases, client.InNamespace(namespace))).To(Succeed())
	versions := map[string]string{}
	for _, lease := range leases.Items {
		versions[lease.Name] = lease.ResourceVersion
	}
	return versions
}

// Normal Task Reconcile completes a fixture-dispatched attempt whose admitted
// input is real. The fixture supplies Job execution/output, not an executor Pod.
func assertStageTaskCompletionReconcile(ctx context.Context, parent *StageReconciler, task *tidev1.Task, project *tidev1.Project, scenario string) {
	unbound := scenario == "unbound Task output"
	recoverJob := scenario == "recover unbound Task Job" || scenario == "recover started Task Job" || scenario == "recover terminal Task Job" || scenario == "recover deleting Task Job"
	recoverStarted := scenario == "recover started Task Job" || scenario == "recover terminal Task Job"
	recoverDeleting := scenario == "recover deleting Task Job"
	missingOutput := unbound || scenario == "missing Task output"
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	task.Finalizers = append(task.Finalizers, budget.StageTaskAccountingFinalizer)
	Expect(k8sClient.Update(ctx, task)).To(Succeed())
	DeferCleanup(func() {
		var fresh tidev1.Task
		if err := k8sClient.Get(context.Background(), client.ObjectKeyFromObject(task), &fresh); err == nil {
			fresh.Finalizers = slices.DeleteFunc(fresh.Finalizers, func(v string) bool { return v == budget.StageTaskAccountingFinalizer })
			Expect(k8sClient.Update(context.Background(), &fresh)).To(Succeed())
		}
	})
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	project.Spec.Budget.AbsoluteCapCents += 1000
	Expect(k8sClient.Update(ctx, project)).To(Succeed())
	store := budget.NewReservationStore()
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "task-completion-fixture")
	Expect(err).NotTo(HaveOccurred())
	var job *batchv1.Job
	Expect(lease.Run(ctx, func(ctx context.Context) error {
		admission := budget.StageTaskReservationAdmission{Reader: k8sClient, Client: k8sClient, Store: store, Check: func(ctx context.Context, p *tidev1.Project, _ *tidev1.Task) error { return lease.CheckProject(ctx, p) }}
		reserved, err := admission.Reserve(ctx, task, 250)
		if err != nil {
			return err
		}
		*task = *reserved
		binder := stageTaskJobBinder{Reader: k8sClient, Client: k8sClient, Build: func(_ context.Context, current *tidev1.Task, _ *tidev1.Project) (*batchv1.Job, error) {
			return suspendedStageTaskTestJob(current), nil
		}, Create: func(ctx context.Context, job *batchv1.Job) error { return k8sClient.Create(ctx, job) }, Check: func(ctx context.Context, _ *tidev1.Task, p *tidev1.Project, _ *batchv1.Job) error {
			return lease.CheckProject(ctx, p)
		}}
		if unbound || recoverJob {
			lostCreate := errors.New("lost unbound Task Job creation response")
			binder.Create = func(ctx context.Context, candidate *batchv1.Job) error {
				if err := k8sClient.Create(ctx, candidate); err != nil {
					return err
				}
				job = candidate
				return lostCreate
			}
			_, _, err := binder.Ensure(ctx, task)
			Expect(errors.Is(err, lostCreate)).To(BeTrue())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
			Expect(task.Status.StageExecution.JobUID).To(BeEmpty())
			if recoverJob {
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuspended, Status: corev1.ConditionTrue, LastTransitionTime: metav1.Now()}}
				if recoverStarted {
					job.Spec.Suspend = new(false)
					Expect(k8sClient.Update(ctx, job)).To(Succeed())
					job.Status.StartTime = task.Status.StageExecution.DispatchStartedAt.DeepCopy()
					job.Status.Active = 1
					job.Status.Conditions = nil
					if scenario == "recover terminal Task Job" {
						finished := metav1.Now()
						job.Status.Active, job.Status.Succeeded = 0, 1
						job.Status.CompletionTime = &finished
						job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue, LastTransitionTime: finished}, {Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: finished}}
					}
				}
				Expect(k8sClient.Status().Update(ctx, job)).To(Succeed())
				if recoverDeleting {
					job.Finalizers = append(job.Finalizers, "test.tideproject.k8s/retain-deleting-job")
					Expect(k8sClient.Update(ctx, job)).To(Succeed())
					Expect(k8sClient.Delete(ctx, job)).To(Succeed())
					Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(job), job)).To(Succeed())
				}
			}
			return nil
		}
		bound, created, err := binder.Ensure(ctx, task)
		if err != nil {
			return err
		}
		*task = *bound
		job, err = (stageTaskJobStarter{Reader: k8sClient, Writer: k8sClient, Check: binder.Check}).Start(ctx, task, created)
		return err
	})).To(Succeed())
	DeferCleanup(func() {
		var retained batchv1.Job
		if err := k8sClient.Get(context.Background(), client.ObjectKeyFromObject(job), &retained); err == nil {
			retained.Finalizers = slices.DeleteFunc(retained.Finalizers, func(v string) bool { return v == "test.tideproject.k8s/retain-deleting-job" })
			Expect(k8sClient.Update(context.Background(), &retained)).To(Succeed())
		}
		Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), job, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
	})
	tr := &TaskReconciler{Client: k8sClient, StageWorkspaceRoot: parent.WorkspaceRoot, Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: store}}
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
	beforeVersion := task.ResourceVersion
	if !unbound {
		if recoverJob {
			blockedIdentity := errors.New("interrupted Task Job identity before commit")
			preCommit := &stageBindFaultClient{Client: k8sClient, target: 1, after: false, failure: blockedIdentity}
			tr.Client = preCommit
			_, err := tr.Reconcile(ctx, req)
			Expect(errors.Is(err, blockedIdentity)).To(BeTrue())
			Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
			Expect(task.Status.StageExecution.JobUID).To(BeEmpty())
			Expect(task.Status.StageExecution.State).To(Equal(stageExecutionRequested))
			Expect(store.ReservedFor(task.Status.StageExecution.ID)).To(Equal(int64(250)))
			lostIdentity := errors.New("lost recovered Task Job identity response")
			identityWriter := &stageBindFaultClient{Client: k8sClient, target: 1, after: true, failure: lostIdentity}
			tr.Client = identityWriter
			_, err = tr.Reconcile(ctx, req)
			Expect(errors.Is(err, lostIdentity)).To(BeTrue(), "identity recovery must commit before response loss: %v", err)
			Expect(identityWriter.updates).To(Equal(1))
			tr.Client = k8sClient
		}
		if scenario != "recover terminal Task Job" {
			leasesBefore := stageAdmissionLeaseVersions(ctx, task.Namespace)
			result, err := tr.Reconcile(ctx, req)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeNumerically(">", 0))
			if !recoverJob {
				Expect(stageAdmissionLeaseVersions(ctx, task.Namespace)).To(Equal(leasesBefore), "waiting on an active Job must not write the Project Lease")
			}
		}
		Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
		if recoverJob {
			Expect(task.Status.StageExecution.JobUID).To(Equal(string(job.UID)))
			Expect(task.Status.StageExecution.State).To(Equal(stageExecutionRunning))
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(job), job)).To(Succeed())
			Expect(*job.Spec.Suspend).To(Equal(!recoverStarted), "identity recovery must preserve suspension")
			Expect(job.Annotations[stageJobActivatedAnnotation]).To(BeEmpty())
			if !recoverStarted && !recoverDeleting {
				activationLease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "recovered-task-activation-fixture")
				Expect(err).NotTo(HaveOccurred())
				Expect(activationLease.Run(ctx, func(ctx context.Context) error {
					started, err := (stageTaskJobStarter{Reader: k8sClient, Writer: k8sClient, Check: func(ctx context.Context, _ *tidev1.Task, p *tidev1.Project, _ *batchv1.Job) error {
						return activationLease.CheckProject(ctx, p)
					}}).Start(ctx, task, job)
					if err == nil {
						job = started
					}
					return err
				})).To(Succeed())
			}
		} else {
			Expect(task.ResourceVersion).To(Equal(beforeVersion), "active execution must wait without changing status")
		}
	}
	if !unbound && scenario != "recover terminal Task Job" {
		finished := metav1.Now()
		job.Status.StartTime = task.Status.StageExecution.DispatchStartedAt.DeepCopy()
		job.Status.CompletionTime = &finished
		job.Status.Active, job.Status.Succeeded = 0, 1
		job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue, LastTransitionTime: finished}, {Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: finished}}
		Expect(k8sClient.Status().Update(ctx, job)).To(Succeed())
	}
	e := task.Status.StageExecution
	path := filepath.Join(tr.StageWorkspaceRoot, task.Spec.ProjectRef.UID, "workspace", "envelopes", e.ID, "out.json")
	Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: e.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Now().UTC(), Usage: dispatch.Usage{EstimatedCostCents: 37, InputTokens: 100, OutputTokens: 20}}
	raw, err := json.Marshal(out)
	Expect(err).NotTo(HaveOccurred())
	if missingOutput {
		pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{GenerateName: "missing-task-pod-", Namespace: task.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Spec: *job.Spec.Template.Spec.DeepCopy()}
		Expect(k8sClient.Create(ctx, pod)).To(Succeed())
		DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), pod))).To(Succeed()) })
		Expect(k8sClient.Delete(ctx, job, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
		waiting, err := tr.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		Expect(waiting.RequeueAfter).To(BeNumerically(">", 0))
		Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
		Expect(task.ResourceVersion).To(Equal(beforeVersion), "missing Job must not hide its active Pod")
		Expect(k8sClient.Delete(ctx, pod)).To(Succeed())
	} else {
		Expect(os.WriteFile(path, raw, 0644)).To(Succeed())
	}
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	beforeCost := project.Status.Budget.CostSpentCents
	beforeUnknown := project.Status.Budget.UnknownCostDispatches
	lost := errors.New("lost composed Task terminal response")
	fault := &stageBindFaultClient{Client: k8sClient, target: 1, after: true, failure: lost}
	tr.Client = fault
	_, err = tr.Reconcile(ctx, req)
	Expect(errors.Is(err, lost)).To(BeTrue(), "must exercise committed terminal response loss: %v", err)
	Expect(store.ReservedFor(e.ID)).To(Equal(int64(250)))
	if missingOutput {
		replacement := suspendedStageTaskTestJob(task)
		Expect(k8sClient.Create(ctx, replacement)).To(Succeed())
		_, err = tr.Reconcile(ctx, req)
		if unbound {
			Expect(err).NotTo(HaveOccurred(), "authenticated late Job must stop without changing Unknown")
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(replacement), replacement)).NotTo(Succeed())
		} else {
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("unbound Task Job recovery identity changed"))
		}
		Expect(store.ReservedFor(e.ID)).To(Equal(int64(250)))
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, replacement, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
	}
	// Runtime evidence disappears after retained Git/status commit.
	if !missingOutput {
		Expect(os.Remove(path)).To(Succeed())
	}
	if recoverDeleting {
		job.Finalizers = slices.DeleteFunc(job.Finalizers, func(v string) bool { return v == "test.tideproject.k8s/retain-deleting-job" })
		Expect(k8sClient.Update(ctx, job)).To(Succeed())
	}
	Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, job, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
	chargeLoss := errors.New("lost composed Task charge response")
	chargeWriter := &stageTaskCleanupFaultClient{Client: k8sClient, lost: chargeLoss}
	tr.Client = chargeWriter
	_, err = tr.Reconcile(ctx, req)
	Expect(errors.Is(err, chargeLoss)).To(BeTrue(), "must exercise committed charge loss: %v", err)
	Expect(store.ReservedFor(e.ID)).To(Equal(int64(250)))
	clearLoss := errors.New("lost pending usage clear")
	tr.Client = &stageTaskPendingClearFault{Client: k8sClient, lost: clearLoss}
	_, err = tr.Reconcile(ctx, req)
	Expect(errors.Is(err, clearLoss)).To(BeTrue())
	Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
	Expect(task.Status.StageExecution.Settled).To(BeTrue())
	Expect(store.ReservedFor(e.ID)).To(Equal(int64(250)))
	_, err = tr.Reconcile(ctx, req)
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
	wantState, wantCost := stageExecutionCompleted, int64(37)
	wantUnknown := beforeUnknown
	if missingOutput {
		wantState, wantCost = stageExecutionUnknown, 250
		wantUnknown++
		Expect(task.Status.StageExecution.Output).To(BeNil())
		if unbound {
			Expect(task.Status.StageExecution.JobUID).To(BeEmpty())
		}
	}
	Expect(task.Status.StageExecution.State).To(Equal(wantState))
	Expect(task.Status.StageExecution.Settled).To(BeTrue())
	Expect(task.Status.Phase).To(BeEmpty(), "executor success is not accepted Task work")
	Expect(task.Status.LoopStatus.CostCents).To(Equal(wantCost))
	Expect(task.Status.StageExecution.SettledCostCents).To(Equal(new(wantCost)))
	archiveRepo, archiveErr := openStageRepository(parent.WorkspaceRoot, string(project.UID))
	Expect(archiveErr).NotTo(HaveOccurred())
	_, archiveErr = archiveRepo.Reference(plumbing.ReferenceName(fmt.Sprintf("refs/tide/task-settlements/%x/%x", sha256.Sum256([]byte(task.UID)), sha256.Sum256([]byte(e.ID)))), false)
	Expect(archiveErr).NotTo(HaveOccurred(), "settled Task must retain its charged receipt")
	_, retained, archiveErr := stageadmission.ReadTaskSettlement(ctx, archiveRepo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, e.ID)
	Expect(archiveErr).NotTo(HaveOccurred())
	Expect(retained.Execution).To(Equal(*task.Status.StageExecution))
	Expect(retained.Ancestry).NotTo(BeEmpty())

	Expect(store.ReservedFor(e.ID)).To(BeZero())
	_, err = tr.Reconcile(ctx, req)
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(beforeCost + wantCost))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(project.Status.Budget.UnknownCostDispatches).To(Equal(wantUnknown))
	Expect(chargeWriter.charges).To(Equal(1))
	if missingOutput {
		Expect(k8sClient.Get(ctx, req.NamespacedName, task)).To(Succeed())
		ready := meta.FindStatusCondition(task.Status.Conditions, "StageReady")
		Expect(ready.Reason).To(Equal("TaskExecutorUnknown"), ready.Message)
		Expect(ready.Message).To(ContainSubstring(e.ID))
	}
	Expect(fault.updates).To(Equal(1))
	archiveRef, _, captureErr := stageadmission.ReadTaskSettlement(ctx, archiveRepo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, e.ID)
	Expect(captureErr).NotTo(HaveOccurred())
	retainStageTaskRecoveryEvidence(scenario, task, project, job, nil, archiveRef)
	if unbound {
		tr.Client = k8sClient
		assertStageTaskLateUnknownRecovery(ctx, tr, task, project)
	}
	if recoverJob {
		assertStageTaskReplacementArchiveAPI(ctx, archiveRepo, task, project)
	}
}

// Interrupt clearing PendingUsage after the Task acknowledgement commits.
type stageTaskPendingClearFault struct {
	client.Client
	lost error
}

func (c *stageTaskPendingClearFault) Status() client.SubResourceWriter {
	return stageTaskPendingClearStatus{SubResourceWriter: c.Client.Status(), owner: c}
}

type stageTaskPendingClearStatus struct {
	client.SubResourceWriter
	owner *stageTaskPendingClearFault
}

func (w stageTaskPendingClearStatus) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	if project, ok := obj.(*tidev1.Project); ok && project.Status.Budget.PendingUsage == nil && w.owner.lost != nil {
		err := w.owner.lost
		w.owner.lost = nil
		return err
	}
	return w.SubResourceWriter.Patch(ctx, obj, patch, opts...)
}
