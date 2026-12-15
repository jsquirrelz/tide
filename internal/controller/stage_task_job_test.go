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
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/runtime"
)

// Pure construction from real API/Git fixture input; no Job is submitted.
func assertStageTaskJobConstruction(scheme *runtime.Scheme, task *tidev1.Task, project *tidev1.Project, input *stageadmission.TaskInput) {
	protected := task.DeepCopy()
	protected.Finalizers = append(protected.Finalizers, budget.StageTaskAccountingFinalizer)
	protected.Status.StageExecution.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: protected.Status.StageExecution.RequestedAt}
	original := protected.DeepCopy()
	owner := project.DeepCopy()
	owner.Finalizers = append(owner.Finalizers, budget.ProjectAccountingFinalizer)
	r := &TaskReconciler{Scheme: scheme, Deps: TaskReconcilerDeps{SigningKey: []byte(strings.Repeat("k", 32)), CredproxyImage: "proxy:test", TidePushImage: "checkout:test"}}
	job, err := r.buildStageTaskJob(protected, owner, input, "secret-uid", "workspace")
	Expect(err).NotTo(HaveOccurred())
	Expect(job.Name).To(Equal(protected.Status.StageExecution.ID))
	Expect(job.Spec.Suspend).NotTo(BeNil())
	Expect(*job.Spec.Suspend).To(BeTrue())
	Expect(*job.Spec.ActiveDeadlineSeconds).To(Equal(int64(input.Caps.WallClockSeconds) + podjob.DefaultWallClockGraceSeconds))
	Expect(job.OwnerReferences).To(HaveLen(1))
	Expect(job.OwnerReferences[0].UID).To(Equal(task.UID))
	envelope, err := stageJobEnvelope(job)
	Expect(err).NotTo(HaveOccurred())
	Expect(envelope.Prompt).To(Equal(input.Prompt))
	Expect(envelope.Caps).To(Equal(input.Caps))
	Expect(envelope.SignedToken).NotTo(BeEmpty())
	Expect(equality.Semantic.DeepEqual(original, protected)).To(BeTrue())
	for _, mutation := range []string{"Task protection", "Project protection", "Project UID", "Task spec", "reservation", "bound Job", "settled", "input", "runtime"} {
		candidate := protected.DeepCopy()
		parent := owner.DeepCopy()
		cfg := *r
		switch mutation {
		case "Task protection":
			candidate.Finalizers = nil
		case "Project protection":
			parent.Finalizers = nil
		case "Project UID":
			parent.UID = "replaced"
		case "Task spec":
			candidate.Spec.PromptPath = "changed"
		case "reservation":
			candidate.Status.StageExecution.Reservation = nil
		case "bound Job":
			candidate.Status.StageExecution.JobUID = "already-bound"
		case "settled":
			candidate.Status.StageExecution.Settled = true
		case "input":
			candidate.Status.StageExecution.Input.SHA256 = strings.Repeat("f", 64)
		case "runtime":
			cfg.Deps.TidePushImage = ""
		}
		_, err := cfg.buildStageTaskJob(candidate, parent, input, "secret-uid", "workspace")
		Expect(err).To(HaveOccurred(), mutation)
	}
	for _, mutation := range []string{"deadline", "credential env", "signing key", "owner"} {
		actual := job.DeepCopy()
		candidate := protected.DeepCopy()
		cfg := *r
		switch mutation {
		case "deadline":
			*actual.Spec.ActiveDeadlineSeconds++
		case "signing key":
			cfg.Deps.SigningKey = []byte(strings.Repeat("x", 32))
		case "owner":
			candidate.UID = "replaced"
		case "credential env":
			for i := range actual.Spec.Template.Spec.Containers {
				for j := range actual.Spec.Template.Spec.Containers[i].Env {
					if actual.Spec.Template.Spec.Containers[i].Env[j].Name == "ANTHROPIC_API_KEY" {
						actual.Spec.Template.Spec.Containers[i].Env[j].Value = "changed"
					}
				}
			}
		}
		Expect(cfg.checkStageTaskJobToken(candidate, input, actual)).NotTo(Succeed(), mutation)
	}

	assertStageTaskCredentialConstruction(r, protected, owner, input)

}
