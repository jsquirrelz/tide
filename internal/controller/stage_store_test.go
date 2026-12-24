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
	"strings"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type pendingStoreLostResponse struct {
	client.Client
	creates int
	cause   error
}

func (w *pendingStoreLostResponse) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	w.creates++
	if err := w.Client.Create(ctx, obj, opts...); err != nil {
		return err
	}
	return w.cause
}

type pendingStoreLostUpdate struct {
	client.Client
	updates int
	cause   error
}

func (w *pendingStoreLostUpdate) Update(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
	w.updates++
	if err := w.Client.Update(ctx, obj, opts...); err != nil {
		return err
	}
	return w.cause
}

var _ = Describe("Pending child API storage", Label("envtest", "stage-storage"), func() {
	It("recovers a committed Task without duplicating it and rejects changed content", func() {
		ctx := context.Background()
		project := &tidev1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "storage-project", Namespace: "default", UID: uuid.NewUUID()}, Spec: tidev1alpha3.ProjectSpec{TopologyMode: tidev1alpha3.TopologyModeStages}}
		key := tidev1alpha3.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("a", 64)}
		parent := &tidev1alpha3.Stage{ObjectMeta: metav1.ObjectMeta{Name: "storage-parent", Namespace: "default", UID: uuid.NewUUID()}, Spec: tidev1alpha3.StageSpec{
			ProjectRef: tidev1alpha3.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)},
			Plan:       &tidev1alpha3.StagePlanBinding{Revision: 1, Digest: key.PlanDigest, ChildMode: "tasks"},
		}, Status: tidev1alpha3.StageStatus{PendingRevision: &tidev1alpha3.StageAdmissionRecord{Key: key, ChildMode: "tasks"}}}
		desired, err := stageadmission.BuildPendingTask(project, parent, key, stageadmission.ManifestChild[stageadmission.TaskProposal]{ChildKey: "work", Spec: &stageadmission.TaskProposal{PromptPath: "envelopes/work.json", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"out/result.txt"}}})
		Expect(err).NotTo(HaveOccurred())
		// This verifies API storage/defaulting, not live parent admission. The shared
		// test server excludes this explicit schema-only label from referential hooks.
		desired.Labels = map[string]string{"test.tideproject.k8s/schema-only": "true"}
		lost := errors.New("response lost after API commit")
		writer := &pendingStoreLostResponse{Client: k8sClient, cause: lost}
		store := stageadmission.PendingChildStore{Writer: writer, Reader: k8sClient, CheckPending: func(context.Context, client.Object) error { return nil }}
		got, err := store.Ensure(ctx, desired)
		Expect(got).To(BeNil())
		Expect(errors.Is(err, lost)).To(BeTrue())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, desired)).To(Succeed()) })
		var committed tidev1alpha3.Task
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(desired), &committed)).To(Succeed())
		Expect(committed.UID).NotTo(BeEmpty())
		recovered, err := store.Ensure(ctx, desired)
		Expect(err).NotTo(HaveOccurred())
		Expect(recovered.GetUID()).To(Equal(committed.UID))
		Expect(writer.creates).To(Equal(1))
		Expect(desired.UID).To(BeEmpty())
		lostUpdate := errors.New("response lost after dependency commit")
		updater := &pendingStoreLostUpdate{Client: k8sClient, cause: lostUpdate}
		store.Writer = updater
		refs := []tidev1alpha3.StagePrerequisite{{Target: tidev1alpha3.ScopeRef{Kind: "Task", Name: "dependency", UID: "dependency-uid"}, Revision: 1, Evidence: "accepted"}}
		got, err = store.FinalizeDependencies(ctx, desired, committed.UID, nil, refs)
		Expect(got).To(BeNil())
		Expect(errors.Is(err, lostUpdate)).To(BeTrue())
		finalized, err := store.FinalizeDependencies(ctx, desired, committed.UID, nil, refs)
		Expect(err).NotTo(HaveOccurred())
		Expect(finalized.GetUID()).To(Equal(committed.UID))
		Expect(finalized.(*tidev1alpha3.Task).Spec.ExecutionDependencies).To(Equal(refs))
		Expect(updater.updates).To(Equal(1))
		verified, err := store.VerifyPendingBatch(ctx, []stageadmission.PendingChildIntent{{Pending: desired, UID: committed.UID, Execution: refs}})
		Expect(err).NotTo(HaveOccurred())
		Expect(verified).To(HaveLen(1))
		Expect(verified[0].Binding.Scope.UID).To(Equal(string(committed.UID)))
		Expect(verified[0].ResourceVersion).To(Equal(finalized.GetResourceVersion()))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(desired), &committed)).To(Succeed())
		committed.Spec.PromptPath = "envelopes/tampered.json"
		Expect(k8sClient.Update(ctx, &committed)).To(Succeed())
		got, err = store.Ensure(ctx, desired)
		Expect(got).To(BeNil())
		Expect(err).To(MatchError("pending child material content collision"))
		Expect(writer.creates).To(Equal(1))
	})
})
