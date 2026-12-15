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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// The input is admitted by the real API/Git fixture. Completion Job and Task
// storage here are fake, allowing receipt corruption without bypassing API CEL.
func assertStageTaskOutputInputBinding(ctx context.Context, scheme *runtime.Scheme, repo *gogit.Repository, original *tidev1.Task, project *tidev1.Project) {
	for _, scenario := range []string{"valid", "unexpected endpoint", "corrupt input"} {
		task := original.DeepCopy()
		task.Finalizers = append(task.Finalizers, budget.StageTaskAccountingFinalizer)
		e := task.Status.StageExecution
		e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
		e.DispatchStartedAt = e.RequestedAt.DeepCopy()
		e.JobUID, e.State = "completion-job", stageExecutionRunning
		job := suspendedStageTaskTestJob(task)
		job.UID = "completion-job"
		job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
		if scenario == "corrupt input" {
			e.Input.SHA256 = strings.Repeat("f", 64)
		}
		c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(task, project, job).WithObjects(task, project, job).Build()
		r := &TaskReconciler{StageWorkspaceRoot: GinkgoT().TempDir(), Deps: TaskReconcilerDeps{CompletionReader: c}}
		path := filepath.Join(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID, "workspace", "envelopes", e.ID, "out.json")
		Expect(os.MkdirAll(filepath.Dir(path), 0755)).To(Succeed())
		out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: e.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Now().UTC(), Usage: dispatch.Usage{EstimatedCostCents: 37}}
		if scenario == "unexpected endpoint" {
			out.Usage.EndpointName = "foreign-endpoint"
		}
		raw, err := json.Marshal(out)
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(path, raw, 0644)).To(Succeed())
		actual, err := r.readStageTaskBoundCompletionOutput(ctx, repo, task)
		if scenario == "corrupt input" {
			Expect(err).To(HaveOccurred())
			continue
		}
		Expect(err).NotTo(HaveOccurred(), scenario)
		if scenario == "unexpected endpoint" {
			Expect(actual.ExitCode).NotTo(BeZero())
			Expect(actual.Usage.CostUnknown).To(BeTrue())
			Expect(actual.Usage.EstimatedCostCents).To(BeNumerically(">=", 250))
			Expect(actual.Usage.EndpointName).To(BeEmpty())
		} else {
			Expect(actual.ExitCode).To(BeZero())
			Expect(actual.Usage.EstimatedCostCents).To(Equal(int64(37)))
		}
	}
}
