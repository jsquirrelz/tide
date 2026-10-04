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

package v1alpha3

import (
	"strings"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

var _ = Describe("Task admission compatibility and Stage boundary", func() {
	fixture := func() *tideprojectv1alpha3.Task {
		return &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{GenerateName: "task-admission-", Namespace: "default"}, Spec: tideprojectv1alpha3.TaskSpec{PlanRef: "legacy-plan", PromptPath: "envelopes/task.json", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"artifacts/result.txt"}}}
	}
	stageOwned := func() *tideprojectv1alpha3.Task {
		obj := fixture()
		obj.Spec.PlanRef = ""
		obj.Spec.ProjectRef = &tideprojectv1alpha3.ScopeRef{Kind: "Project", Name: "project", UID: "project-uid"}
		obj.Spec.StageRef = &tideprojectv1alpha3.TaskStageRef{Name: "stage", UID: "stage-uid", Revision: 2, PlanDigest: strings.Repeat("a", 64), ChildKey: "task"}
		return obj
	}
	It("preserves legacy create and material updates through installed webhooks", func() {
		obj := fixture()
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, obj)).To(Succeed()) })
		obj.Spec.PromptPath = "envelopes/updated.json"
		Expect(k8sClient.Update(ctx, obj)).To(Succeed())
	})
	It("rejects Stage-owned Task creation through installed webhooks", func() {
		err := k8sClient.Create(ctx, stageOwned())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("stage task admission is disabled"))
	})
	It("preserves authored Task values through defaulting", func() {
		obj := stageOwned()
		before := obj.DeepCopy()
		Expect((&TaskCustomDefaulter{}).Default(ctx, obj)).To(Succeed())
		Expect(obj).To(Equal(before))
	})
	It("permits recovery updates while rejecting membership and material edits", func() {
		old := stageOwned()
		old.Name = "task"
		old.UID = "task-uid"
		updated := old.DeepCopy()
		updated.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, Reason: "Recovery", Message: "recovering"}}
		validator := &TaskCustomValidator{}
		_, err := validator.ValidateUpdate(ctx, old, updated)
		Expect(err).NotTo(HaveOccurred())
		updated.Spec.PromptPath = "envelopes/replaced.json"
		_, err = validator.ValidateUpdate(ctx, old, updated)
		Expect(err).To(MatchError("stage task admission is disabled"))
		updated = old.DeepCopy()
		updated.Spec.StageRef.Revision++
		_, err = validator.ValidateUpdate(ctx, old, updated)
		Expect(err).To(MatchError("task identity and parent membership are immutable"))
	})
	It("checks parent revision and freezes admitted material in the enabled validator", func() {
		obj := stageOwned()
		obj.Name = "task"
		obj.GenerateName = ""
		obj.UID = "task-uid"
		scheme := runtime.NewScheme()
		Expect(tideprojectv1alpha3.AddToScheme(scheme)).To(Succeed())
		project := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}, Spec: tideprojectv1alpha3.ProjectSpec{TopologyMode: tideprojectv1alpha3.TopologyModeStages}}
		parent := &tideprojectv1alpha3.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "default", UID: "stage-uid"}, Spec: tideprojectv1alpha3.StageSpec{ProjectRef: *obj.Spec.ProjectRef, ParentRef: *obj.Spec.ProjectRef, Plan: &tideprojectv1alpha3.StagePlanBinding{Revision: 2, Digest: obj.Spec.StageRef.PlanDigest, ChildMode: "tasks"}}}
		parent.Status.AdmittedRevision = &tideprojectv1alpha3.StageAdmissionRecord{Key: tideprojectv1alpha3.StageRevisionKey{Revision: 2, PlanDigest: obj.Spec.StageRef.PlanDigest}}
		reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, parent, obj).Build()
		validator := &TaskCustomValidator{Reader: reader, StageAdmissionEnabled: true, StageAdmissionNamespace: "default"}
		create := obj.DeepCopy()
		create.Name = "new-task"
		create.UID = "assigned-before-create-admission"
		before := create.DeepCopy()
		_, err := validator.ValidateCreate(ctx, create)
		Expect(err).NotTo(HaveOccurred())
		Expect(create).To(Equal(before))
		proposed := obj.DeepCopy()
		proposed.Spec.PromptPath = "envelopes/replacement.json"
		_, err = validator.ValidateUpdate(ctx, obj, proposed)
		Expect(err).To(MatchError("admitted task proposal is immutable; rescope its parent Stage"))
		create.Spec.StageRef.Revision = 3
		_, err = validator.ValidateCreate(ctx, create)
		Expect(err).To(MatchError("task parent Stage proposal revision or child mode changed"))
	})
})
