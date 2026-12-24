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
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// The real API must reject changed public dispatch identity before entering
// any native or financial callback. This uses the established cleanup fixture:
// its containing Stage is deliberately unavailable, so it is not a valid happy
// admission fixture and its no-op setup writers supply no dispatch authority.
var _ = Describe("Complete Stage Task admission native work", Label("envtest", "complete-task-admission-native-work"), func() {
	for _, role := range []string{"executor", "check"} {
		It("rejects changed "+role+" identity before native admission", func() {
			ctx := context.Background()
			root, _, project, task, _ := newStageTaskCheckCleanupAPIFixture()
			r := &TaskReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), StageWorkspaceRoot: root,
				Deps: TaskReconcilerDeps{CompletionReader: k8sClient, Reservations: budget.NewReservationStore(), ReserveEstimateCents: 100,
					EndpointAdmission: &podjob.EndpointAdmission{Reader: k8sClient, ExecutorCapacity: 4096, ReadyForDispatch: func() bool { return true }}}}
			original := task.DeepCopy()
			expected := task.DeepCopy()
			expected.UID = "changed-complete-admission-fixture"
			var scope *tidev1.Task
			var job *batchv1.Job
			var err error
			if role == "executor" {
				scope, job, err = r.dispatchStageTask(ctx, expected)
			} else {
				scope, job, err = r.dispatchStageTaskCheck(ctx, expected)
			}
			Expect(err).To(HaveOccurred())
			Expect(scope).To(BeNil())
			Expect(job).To(BeNil())
			Expect(strings.Contains(err.Error(), "identity changed")).To(BeTrue())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
			Expect(task.ResourceVersion).To(Equal(original.ResourceVersion))
			Expect(task.Status).To(Equal(original.Status))
			Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
			var jobs batchv1.JobList
			Expect(k8sClient.List(ctx, &jobs, client.InNamespace(project.Namespace), client.MatchingLabels{"tideproject.k8s/project-uid": string(project.UID)})).To(Succeed())
			Expect(jobs.Items).To(BeEmpty())
			Expect(task.Status.Phase).To(BeEmpty())
		})
	}
})
