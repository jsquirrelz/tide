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
	"errors"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Fixture authorization exercises receipt replacement, not normal dispatch gates.
func assertStageTaskReplacementArchiveAPI(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project) {
	previous := task.Status.StageExecution.DeepCopy()
	beforeCost := project.Status.Budget.CostSpentCents
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "task-replacement-fixture")
	Expect(err).NotTo(HaveOccurred())
	Expect(lease.Run(ctx, func(ctx context.Context) error {
		next, err := stageadmission.NewTaskExecution(task, previous.Input, previous.Attempt+1, metav1.NewTime(time.Now()))
		if err != nil {
			return err
		}
		lost := errors.New("lost archived replacement response")
		fault := &stageBindFaultClient{Client: k8sClient, target: 1, after: true, failure: lost}
		store := stageadmission.TaskExecutionStore{Reader: k8sClient, Status: fault.Status(), Check: func(ctx context.Context, _ *tidev1.Task, _ *tidev1.StageTaskExecution) error {
			return lease.CheckProject(ctx, project)
		}}
		_, err = store.Write(ctx, task, next)
		Expect(err).To(HaveOccurred(), "missing archive repository must block replacement")
		Expect(fault.updates).To(BeZero())
		store.Repository = repo
		_, err = store.Write(ctx, task, next)
		Expect(errors.Is(err, lost)).To(BeTrue())
		observed, err := store.Write(ctx, task, next)
		if err != nil {
			return err
		}
		Expect(fault.updates).To(Equal(1))
		Expect(observed.Status.StageExecution.ID).To(Equal(next.ID))
		Expect(observed.Status.StageExecution.SettledCostCents).To(BeNil())
		Expect(observed.Status.StageExecution.Reservation).To(BeNil())
		Expect(observed.Status.StageExecution.State).To(Equal(stageExecutionRequested))
		_, archived, err := stageadmission.ReadTaskSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, previous.ID)
		if err != nil {
			return err
		}
		Expect(archived.Execution).To(Equal(*previous))
		observed.DeepCopyInto(task)
		return nil
	})).To(Succeed())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(beforeCost))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
}
