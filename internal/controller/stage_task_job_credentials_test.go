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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func assertStageTaskCredentialConstruction(r *TaskReconciler, task *tidev1.Task, project *tidev1.Project, input *stageadmission.TaskInput) {
	ctx := context.Background()
	parent := project.DeepCopy()
	parent.Spec.ProviderSecretRef = "provider"
	parent.Spec.Providers = nil
	signing := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: stageSigningSecret, Namespace: parent.Namespace, UID: "signing"}, Data: map[string][]byte{stageSigningKey: r.Deps.SigningKey}}
	provider := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "provider", Namespace: parent.Namespace, UID: "provider"}, Data: map[string][]byte{"OPENAI_API_KEY": []byte("fixture-provider-value")}}
	pvc := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "workspace", Namespace: parent.Namespace, UID: "workspace"}, Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound}}
	c := fake.NewClientBuilder().WithScheme(r.Scheme).WithObjects(signing, provider, pvc).Build()
	r.Deps.CompletionReader = c
	job, err := r.buildStageTaskJobWithCredentials(ctx, task, parent, input, pvc.Name)
	Expect(err).NotTo(HaveOccurred())
	Expect(job.Annotations[stageJobWorkspaceAnnotation]).To(Equal(string(pvc.UID)))
	Expect(r.checkStageTaskJobCredentials(ctx, parent, job, pvc.Name)).To(Succeed())
	assertStageTaskJobSpecification(ctx, r, task, parent, input, pvc.Name, job)
	changed := job.DeepCopy()
	changed.Labels["tideproject.k8s/task-uid"] = "different-owner"
	Expect(r.checkStageTaskJobCredentials(ctx, parent, changed, pvc.Name)).NotTo(Succeed())
	r.Deps.CompletionReader = interceptor.NewClient(c, interceptor.Funcs{Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		if err := cl.Get(ctx, key, obj, opts...); err != nil {
			return err
		}
		if claim, ok := obj.(*corev1.PersistentVolumeClaim); ok {
			claim.UID = "replacement"
		}
		return nil
	}})
	Expect(r.checkStageTaskJobCredentials(ctx, parent, job, pvc.Name)).NotTo(Succeed())
	r.Deps.CompletionReader = c
	Expect(c.Get(ctx, client.ObjectKeyFromObject(provider), provider)).To(Succeed())
	provider.Data["OPENAI_API_KEY"] = []byte("rotated-fixture")
	Expect(c.Update(ctx, provider)).To(Succeed())
	Expect(r.checkStageTaskJobCredentials(ctx, parent, job, pvc.Name)).NotTo(Succeed())
	Expect(job.Annotations[stageJobCredentialsAnnotation]).NotTo(ContainSubstring("fixture"))
}
