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
	"slices"
	"strings"
	"time"

	"github.com/jsquirrelz/tide/internal/budget"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type stageTaskExecutionFault struct {
	client.SubResourceWriter
	lost   error
	writes int
}

func (w *stageTaskExecutionFault) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	w.writes++
	if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
		return err
	}
	return w.lost
}

// Storage qualification only: the Task and containing seal come from normal
// reconciliation, while this fixture drives the new execution store directly.
func assertStageTaskExecutionStorage(ctx context.Context, r *StageReconciler, task *tidev1.Task, project *tidev1.Project) {
	if !slices.Contains(task.Finalizers, budget.StageTaskAccountingFinalizer) {
		task.Finalizers = append(task.Finalizers, budget.StageTaskAccountingFinalizer)
		Expect(k8sClient.Update(ctx, task)).To(Succeed())
	}
	repo, err := openStageRepository(r.WorkspaceRoot, string(project.UID))
	Expect(err).NotTo(HaveOccurred())
	defaults := ProviderDefaults{Image: "example.invalid/executor@sha256:" + strings.Repeat("a", 64), Models: map[string]string{"task": "gpt-5.4-mini"}, PerLevelVendors: map[string]string{"task": "openai"}}
	provider, image, caps, err := resolveStageTaskRuntime(project, task, defaults)
	Expect(err).NotTo(HaveOccurred())
	input, err := stageadmission.NewTaskInput(ctx, k8sClient, repo, task, provider, image, caps)
	Expect(err).NotTo(HaveOccurred())
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "task-storage-fixture")
	Expect(err).NotTo(HaveOccurred())
	Expect(lease.Run(ctx, func(ctx context.Context) error {
		fault := &stageTaskExecutionFault{SubResourceWriter: k8sClient.Status(), lost: errors.New("lost Task intent response")}
		writer := stageadmission.TaskIntentWriter{Reader: k8sClient, Status: fault, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(ctx context.Context, current *tidev1.Task, _ *stageadmission.TaskInput) error {
			if err := stageadmission.VerifyTaskContainingAdmission(ctx, k8sClient, repo, current); err != nil {
				return err
			}
			if err := stageadmission.VerifyTaskRequiredApprovals(ctx, k8sClient, current); err != nil {
				return err
			}
			return lease.Check(ctx)
		}}
		_, err := writer.Ensure(ctx, task, input, 1, metav1.Now())
		Expect(errors.Is(err, fault.lost)).To(BeTrue())
		fault.lost = nil
		observed, err := writer.Ensure(ctx, task, input, 1, metav1.NewTime(time.Now().Add(time.Hour)))
		if err != nil {
			return err
		}
		ref := observed.Status.StageExecution.Input
		_, err = stageadmission.ReadTaskInputArtifact(ctx, repo, input.Task, ref)
		if err != nil {
			return err
		}
		envelope, err := input.Envelope(observed.Status.StageExecution)
		if err != nil {
			return err
		}
		Expect(envelope.Prompt).To(Equal(input.Prompt))
		Expect(envelope.PromptPath).To(BeEmpty())
		Expect(envelope.AttemptID).To(Equal(observed.Status.StageExecution.ID))
		Expect(envelope.SignedToken).To(BeEmpty())
		assertCurrentStageTaskInput(ctx, repo, observed, input)
		input = assertStageTaskDispatchInput(ctx, repo, observed, defaults, lease)
		assertStageTaskJobConstruction(r.Scheme, observed, project, input)
		assertStageTaskOutputInputBinding(ctx, r.Scheme, repo, observed, project)
		Expect(fault.writes).To(Equal(1))
		Expect(observed.Status.Phase).To(BeEmpty())
		Expect(observed.Status.StageExecution.State).To(Equal("Requested"))
		for _, mutation := range []string{"erase", "parent", "running", "input", "retry"} {
			invalid := observed.DeepCopy()
			switch mutation {
			case "erase":
				invalid.Status.StageExecution = nil
			case "parent":
				invalid.Status.StageExecution.Parent.Revision++
			case "running":
				invalid.Status.StageExecution.State = "Running"
				invalid.Status.StageExecution.JobUID = "job-uid"
			case "input":
				invalid.Status.StageExecution.Input.SHA256 = strings.Repeat("f", 64)
			case "retry":
				invalid.Status.StageExecution, err = stageadmission.NewTaskExecution(observed, ref, 2, metav1.NewTime(time.Now().Add(time.Second)))
			}
			Expect(err).NotTo(HaveOccurred())
			Expect(k8sClient.Status().Update(ctx, invalid)).NotTo(Succeed(), mutation)
		}
		return k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)
	})).To(Succeed())
}
