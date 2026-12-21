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
	"fmt"
	"os"
	"reflect"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func assertStageTaskAcceptedAPI(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project) {
	// Accounting recovery above completed under a billing hold. Acceptance is a
	// separate effect and must recheck the current gates after that hold clears.
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	Expect(err).NotTo(HaveOccurred())
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	Expect(err).NotTo(HaveOccurred())
	executor, check := task.Status.StageExecution.DeepCopy(), task.Status.StageCheckExecution.DeepCopy()
	spent := project.Status.Budget.CostSpentCents
	r.StageTaskDispatchEnabled = true
	// A declared hold polls without an error; a changed runtime or a suspended Job is a failure.
	assertHeld := func(declared bool) {
		result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		if declared {
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(BeNumerically(">", 0))
		} else {
			Expect(err).To(HaveOccurred())
		}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		_, _, err = stageadmission.ReadTaskAcceptance(ctx, repo, task.Namespace, *task.Spec.ProjectRef, input.Subject.Task, executor.ID)
		Expect(errors.Is(err, stageadmission.ErrTaskAcceptanceMissing)).To(BeTrue())
		branch, err := repo.Reference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), false)
		Expect(err).NotTo(HaveOccurred())
		Expect(branch.Hash().String()).To(Equal(input.BaseCommit))
	}
	assertHeld(true) // Existing Project billing halt holds publication, not settlement.
	meta.RemoveStatusCondition(&project.Status.Conditions, tidev1.ConditionBillingHalt)
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold acceptance"})
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	assertHeld(true)
	meta.RemoveStatusCondition(&task.Status.Conditions, tidev1.ConditionVerifyHalt)
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	model := r.Deps.VerifyDefaults.Model
	r.Deps.VerifyDefaults.Model = "changed-check-runtime"
	assertHeld(false)
	r.Deps.VerifyDefaults.Model = model
	checkJob := &batchv1.Job{}
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Status.StageCheckExecution.JobName}, checkJob)).To(Succeed())
	checkJob.Spec.Suspend = new(true)
	Expect(k8sClient.Update(ctx, checkJob)).To(Succeed())
	assertHeld(false)
	checkJob.Spec.Suspend = new(false)
	Expect(k8sClient.Update(ctx, checkJob)).To(Succeed())
	lost := errors.New("lost accepted effect response")
	injected := false
	// Fail the first Task read after the actual compare-and-set. The checkpoint
	// is promoted but supplies no accepted prerequisite until receipt recovery.
	r.Deps.CompletionReader = &stageTaskAcceptanceReadFault{Reader: k8sClient, get: func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		if _, ok := obj.(*tidev1.Task); ok && key == client.ObjectKeyFromObject(task) && !injected {
			branch, err := repo.Reference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), false)
			if err == nil && branch.Hash().String() == input.CandidateCommit {
				injected = true
				return lost
			}
		}
		return k8sClient.Get(ctx, key, obj, opts...)
	}}
	_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
	Expect(errors.Is(err, lost)).To(BeTrue())
	Expect(injected).To(BeTrue())
	r.Deps.CompletionReader = k8sClient
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	_, _, err = stageadmission.VerifyAcceptedTask(ctx, k8sClient, repo, task)
	Expect(errors.Is(err, stageadmission.ErrTaskAcceptanceMissing)).To(BeTrue())
	interruptions := make([]map[string]any, 1, 3)
	interruptions[0] = map[string]any{"boundary": "integration-promotion", "taskResourceVersion": task.ResourceVersion, "accepted": false}
	injected = false
	r.Deps.CompletionReader = &stageTaskAcceptanceReadFault{Reader: k8sClient, get: func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		if _, ok := obj.(*tidev1.Task); ok && key == client.ObjectKeyFromObject(task) && !injected {
			_, _, err := stageadmission.ReadTaskAcceptance(ctx, repo, task.Namespace, *task.Spec.ProjectRef, input.Subject.Task, executor.ID)
			if err == nil {
				injected = true
				return lost
			}
		}
		return k8sClient.Get(ctx, key, obj, opts...)
	}}
	_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
	Expect(errors.Is(err, lost)).To(BeTrue())
	Expect(injected).To(BeTrue())
	r.Deps.CompletionReader = k8sClient
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	retained, _, err := stageadmission.VerifyAcceptedTask(ctx, k8sClient, repo, task)
	Expect(err).NotTo(HaveOccurred())
	interruptions = append(interruptions, map[string]any{"boundary": "acceptance-retention", "taskResourceVersion": task.ResourceVersion, "acceptance": retained})
	previousClient := r.Client
	conditionFault := &stageTaskAcceptanceConditionFault{Client: previousClient, cause: lost}
	r.Client = conditionFault
	_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
	Expect(errors.Is(err, lost)).To(BeTrue())
	Expect(conditionFault.injected).To(BeTrue())
	r.Client = previousClient
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	interruptions = append(interruptions, map[string]any{"boundary": "accepted-condition", "taskResourceVersion": task.ResourceVersion, "acceptance": retained, "conditions": task.Status.Conditions})
	for range 2 {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	}
	ref, record, err := stageadmission.VerifyAcceptedTask(ctx, k8sClient, repo, task)
	Expect(err).NotTo(HaveOccurred(), "complete independent evidence must be published through Task reconciliation")
	Expect(record.Verification.ID).To(Equal(task.Status.StageCheckExecution.ID))
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady")).To(BeTrue())
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageCheckReady")).To(BeTrue())
	assertStageTaskAcceptedReadObservationAPI(ctx, r, task)
	assertStageTaskAcceptedObservationWithoutLeaseAPI(ctx, r, task, project)
	assertStageTaskAcceptedConditionsAPI(ctx, r, task)
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold future work after acceptance"})
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	r.Deps.VerifyDefaults.Model = "future-check-model"
	_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
	Expect(err).NotTo(HaveOccurred(), "future admission configuration and billing must not revoke retained accepted work")
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady")).To(BeTrue())
	// Retained acceptance stays readable when new dispatch is disabled and its
	// original check Job is gone. No new charge or execution identity is created.
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: task.Status.StageCheckExecution.JobName, Namespace: task.Namespace}}
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(job), job)).To(Succeed())
	Expect(k8sClient.Delete(ctx, job, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
	r.StageTaskDispatchEnabled = false
	_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady")).To(BeTrue())
	recovered, _, err := stageadmission.VerifyAcceptedTask(ctx, k8sClient, repo, task)
	Expect(err).NotTo(HaveOccurred())
	Expect(recovered).To(Equal(ref))
	Expect(reflect.DeepEqual(task.Status.StageExecution, executor)).To(BeTrue())
	Expect(reflect.DeepEqual(task.Status.StageCheckExecution, check)).To(BeTrue())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(spent))
	if path := os.Getenv("TIDE_STAGE_TASK_ACCEPTANCE_EVIDENCE"); path != "" {
		branch, err := repo.Reference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), false)
		Expect(err).NotTo(HaveOccurred())
		raw, err := json.MarshalIndent(map[string]any{"qualification": "actual envtest Task reconciliation, Lease, integration publication and immutable acceptance; fixture worker outcomes, commands and artifact hashes; no inference/Kind/browser runtime qualification", "task": task, "project": project, "acceptance": ref, "record": record, "projectBranchHead": branch.Hash().String(), "interruptions": interruptions}, "", "  ")
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(path, append(raw, '\n'), 0600)).To(Succeed())
	}
}

// Completed accepted work is an observation. Another writer's Project Lease
// must not turn that observation into one-second admission contention retries.
func assertStageTaskAcceptedObservationWithoutLeaseAPI(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project) {
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).AcquireForCleanup(ctx, project, "accepted-observation-fixture")
	Expect(err).NotTo(HaveOccurred())
	defer func() { Expect(lease.Release(ctx)).To(Succeed()) }()
	var before coordinationv1.LeaseList
	Expect(k8sClient.List(ctx, &before, client.InNamespace(task.Namespace))).To(Succeed())
	conditions := append([]metav1.Condition(nil), task.Status.Conditions...)
	executor, check := task.Status.StageExecution.DeepCopy(), task.Status.StageCheckExecution.DeepCopy()
	budget := project.Status.Budget.DeepCopy()
	reader := r.Deps.CompletionReader
	leaseReads := 0
	r.Deps.CompletionReader = &stageTaskAcceptanceReadFault{Reader: reader, get: func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		if _, ok := obj.(*coordinationv1.Lease); ok {
			leaseReads++
		}
		return reader.Get(ctx, key, obj, opts...)
	}}
	defer func() { r.Deps.CompletionReader = reader }()
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
	Expect(err).NotTo(HaveOccurred())
	Expect(result.RequeueAfter).To(Equal(acceptedRevalidationBackstop), "verified accepted observation must keep its revalidation backstop while another writer owns the Project Lease")
	Expect(leaseReads).To(BeZero(), "observation must not acquire or renew the Project Lease")
	Expect(lease.Check(ctx)).To(Succeed())
	var after coordinationv1.LeaseList
	Expect(k8sClient.List(ctx, &after, client.InNamespace(task.Namespace))).To(Succeed())
	Expect(after.Items).To(Equal(before.Items))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	Expect(task.Status.Conditions).To(Equal(conditions))
	Expect(task.Status.StageExecution).To(Equal(executor))
	Expect(task.Status.StageCheckExecution).To(Equal(check))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(&project.Status.Budget).To(Equal(budget))
	for scenario, change := range map[string]func(){
		"current verification hold": func() {
			meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold accepted observation"})
		},
		"independent checker output mismatch": func() {
			task.Status.StageCheckExecution.Output.SHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
		},
	} {
		saved := task.DeepCopy()
		change()
		// Holds are live, mutable conditions. Terminal receipts are immutable:
		// present inconsistent checker data only in the observed snapshot and
		// require the read path to reject it against the retained proof.
		persisted := scenario == "current verification hold"
		if persisted {
			Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		}
		handled, _, err := r.reconcileStageTaskAcceptance(ctx, task)
		Expect(handled).To(BeTrue())
		Expect(err).To(HaveOccurred(), scenario+" must invalidate observation despite a prior accepted condition")
		Expect(leaseReads).To(BeZero(), "failed observation must not acquire publication authority")
		task.Status = saved.Status
		if persisted {
			Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
		}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	}
	Expect(lease.Check(ctx)).To(Succeed())
	Expect(k8sClient.List(ctx, &after, client.InNamespace(task.Namespace))).To(Succeed())
	Expect(after.Items).To(Equal(before.Items))
}

// Cleanup observations must not revoke current accepted evidence merely because
// another operation holds the Lease. The retained condition is only a hint:
// missing proof and current execution holds must still invalidate observation.
func assertStageTaskAcceptedConditionsAPI(ctx context.Context, r *TaskReconciler, task *tidev1.Task) {
	accepted := *meta.FindStatusCondition(task.Status.Conditions, "StageReady")
	for _, record := range []func(context.Context, *tidev1.Task, error) error{
		r.recordStageTaskDispatchCondition,
		r.recordStageTaskCheckCondition,
	} {
		for _, workErr := range []error{nil, stageadmission.ErrAdmissionLeaseBusy} {
			Expect(record(ctx, task, workErr)).To(Succeed())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
			Expect(meta.FindStatusCondition(task.Status.Conditions, "StageReady")).To(Equal(&accepted), "cleanup observations must retain verified current acceptance without a Ready transition")
		}
	}
	restoreAccepted := func() {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady")).To(BeTrue())
	}
	Expect(meta.IsStatusConditionFalse(task.Status.Conditions, "StageCheckReady")).To(BeTrue())
	restoreAccepted()
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageCheckReady")).To(BeTrue())
	Expect(meta.FindStatusCondition(task.Status.Conditions, "StageReady")).To(Equal(&accepted))
	version := task.ResourceVersion
	restoreAccepted()
	Expect(task.ResourceVersion).To(Equal(version), "unchanged verified check must not be rewritten")
	assertStageTaskAcceptedObservationRaceAPI(ctx, r, task)
	restoreAccepted()
	// A second authoritative Task read fails at the native observation fence,
	// after the initial condition writer read. Blindly retaining True misses it.
	reads := 0
	lost := errors.New("accepted proof observation unavailable")
	r.Deps.CompletionReader = &stageTaskAcceptanceReadFault{Reader: k8sClient, get: func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		if _, ok := obj.(*tidev1.Task); ok && key == client.ObjectKeyFromObject(task) {
			reads++
			if reads == 2 {
				return lost
			}
		}
		return k8sClient.Get(ctx, key, obj, opts...)
	}}
	Expect(r.recordStageTaskCheckCondition(ctx, task, stageadmission.ErrAdmissionLeaseBusy)).To(Succeed())
	r.Deps.CompletionReader = k8sClient
	Expect(reads).To(Equal(2), "current native proof must be observed before preserving an accepted condition")
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	Expect(meta.IsStatusConditionFalse(task.Status.Conditions, "StageReady")).To(BeTrue())
	restoreAccepted()
	root := r.StageWorkspaceRoot
	r.StageWorkspaceRoot = root + "/unavailable-native-proof"
	Expect(r.recordStageTaskDispatchCondition(ctx, task, nil)).To(Succeed())
	r.StageWorkspaceRoot = root
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	Expect(meta.IsStatusConditionFalse(task.Status.Conditions, "StageReady")).To(BeTrue(), "a prior accepted condition cannot replace readable native proof")
	restoreAccepted()
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold current accepted observation"})
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	Expect(r.recordStageTaskCheckCondition(ctx, task, nil)).To(Succeed())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	Expect(meta.IsStatusConditionFalse(task.Status.Conditions, "StageReady")).To(BeTrue(), "immutable acceptance cannot waive a current Task verification hold")
	meta.RemoveStatusCondition(&task.Status.Conditions, tidev1.ConditionVerifyHalt)
	Expect(k8sClient.Status().Update(ctx, task)).To(Succeed())
	restoreAccepted()
}

// A07-merge at 66da4702: every Task status write woke the parent Stage, whose
// own status write raced the Task's containing-admission fence. A race is an
// inconclusive observation, not evidence against retained acceptance: StageReady
// and the operation condition keep their last conclusive value and the race
// returns as its own outcome, so the reconcile polls the observation again.
func assertStageTaskAcceptedObservationRaceAPI(ctx context.Context, r *TaskReconciler, task *tidev1.Task) {
	accepted := *meta.FindStatusCondition(task.Status.Conditions, "StageReady")
	Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageCheckReady")).To(BeTrue())
	parent := client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.StageRef.Name}
	writes := 0
	reader := r.Deps.CompletionReader
	defer func() { r.Deps.CompletionReader = reader }()
	r.Deps.CompletionReader = &stageTaskAcceptanceReadFault{Reader: reader, get: func(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		if _, ok := obj.(*tidev1.Stage); ok && key == parent {
			var stage tidev1.Stage
			if err := k8sClient.Get(ctx, key, &stage); err != nil {
				return err
			}
			writes++
			meta.SetStatusCondition(&stage.Status.Conditions, metav1.Condition{Type: "FixtureObservationRace", Status: metav1.ConditionTrue, Reason: "Fixture", Message: fmt.Sprintf("parent status write %d", writes)})
			if err := k8sClient.Status().Update(ctx, &stage); err != nil {
				return err
			}
		}
		return reader.Get(ctx, key, obj, opts...)
	}}
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	Expect(err).NotTo(HaveOccurred())
	_, _, err = stageadmission.ObserveAcceptedTask(ctx, r.Deps.CompletionReader, repo, task)
	Expect(errors.Is(err, stageadmission.ErrObservationChanged)).To(BeTrue(), "the fixture must reproduce the containing-admission race: %v", err)
	race := stageadmission.ObservationChanged("task containing admission changed during verification")
	for _, record := range []struct {
		name    string
		observe func(context.Context, *tidev1.Task, error) error
	}{{"dispatch", r.recordStageTaskDispatchCondition}, {"check", r.recordStageTaskCheckCondition}} {
		name := record.name
		for _, workErr := range []error{nil, race} {
			observed := *meta.FindStatusCondition(task.Status.Conditions, "StageCheckReady")
			err := record.observe(ctx, task, workErr)
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
			Expect(meta.FindStatusCondition(task.Status.Conditions, "StageReady")).To(Equal(&accepted), "%s observation race must not revoke retained acceptance", name)
			if workErr == nil {
				Expect(errors.Is(err, stageadmission.ErrObservationChanged)).To(BeTrue(), "%s observation must return the race for polling: %v", name, err)
				_, outcome := stageadmission.OutcomeOf(err)
				Expect(outcome).To(BeTrue(), "%s observation race must stay a typed outcome: %v", name, err)
			} else {
				// The caller joins its own work outcome, which polls; a second race would make the join an error.
				Expect(err).NotTo(HaveOccurred(), name)
			}
			if workErr != nil {
				Expect(meta.FindStatusCondition(task.Status.Conditions, "StageCheckReady")).To(Equal(&observed), "%s observation race must not publish a held operation", name)
			}
			Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "StageCheckReady")).To(BeTrue(), name)
		}
	}
	Expect(writes).To(BeNumerically(">", 0))
	r.Deps.CompletionReader = reader
	var stage tidev1.Stage
	Expect(k8sClient.Get(ctx, parent, &stage)).To(Succeed())
	meta.RemoveStatusCondition(&stage.Status.Conditions, "FixtureObservationRace")
	Expect(k8sClient.Status().Update(ctx, &stage)).To(Succeed())
}

// Only the observed read boundary is interrupted; all writes remain real API writes.
type stageTaskAcceptanceReadFault struct {
	client.Reader
	get func(context.Context, client.ObjectKey, client.Object, ...client.GetOption) error
}

func (r *stageTaskAcceptanceReadFault) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	return r.get(ctx, key, obj, opts...)
}

type stageTaskAcceptanceConditionFault struct {
	client.Client
	cause    error
	injected bool
}

func (c *stageTaskAcceptanceConditionFault) Status() client.SubResourceWriter {
	return &stageTaskAcceptanceStatusFault{SubResourceWriter: c.Client.Status(), owner: c}
}

type stageTaskAcceptanceStatusFault struct {
	client.SubResourceWriter
	owner *stageTaskAcceptanceConditionFault
}

func (w *stageTaskAcceptanceStatusFault) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	if err := w.SubResourceWriter.Patch(ctx, obj, patch, opts...); err != nil {
		return err
	}
	if task, ok := obj.(*tidev1.Task); ok && meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady") && !w.owner.injected {
		w.owner.injected = true
		return w.owner.cause
	}
	return nil
}
