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
	"strings"
	"testing"

	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func stageCredentialFixture(t *testing.T) (*StageReconciler, client.WithWatch, *tidev1.Project, *batchv1.Job) {
	t.Helper()
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	key := []byte(strings.Repeat("k", 32))
	signing := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: stageSigningSecret, Namespace: "default", UID: "signing"}, Data: map[string][]byte{stageSigningKey: key}}
	provider := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "provider", Namespace: "default", UID: "provider"}, Data: map[string][]byte{"ANTHROPIC_API_KEY": []byte("fixture-provider-value")}}
	second := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "second", Namespace: "default", UID: "second"}, Data: map[string][]byte{"OPENAI_API_KEY": []byte("fixture-secondary-value")}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(signing, provider, second).Build()
	p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project"}, Spec: tidev1.ProjectSpec{ProviderSecretRef: "provider", Providers: []tidev1.ProviderConfig{{Name: "anthropic", SecretRef: "provider"}, {Name: "openai", SecretRef: "second"}}}}
	r := &StageReconciler{APIReader: c, Deps: PlannerReconcilerDeps{SigningKey: key}}
	refs, err := r.jobAuthority().stageCredentialRefs(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(refs)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 3 || strings.Contains(string(raw), "fixture-") {
		t.Fatal("credential receipt contains values or duplicate sources")
	}
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "attempt", Namespace: p.Namespace, Labels: map[string]string{"tideproject.k8s/provider-secret-uid": "provider", "tideproject.k8s/task-uid": "stage"}, Annotations: map[string]string{stageJobCredentialsAnnotation: string(raw)}}}
	proxy := corev1.Container{Name: podjob.ContainerNameCredproxy, Env: []corev1.EnvVar{{Name: "TIDE_TASK_UID", Value: "stage"}}}
	for _, ref := range refs {
		proxy.EnvFrom = append(proxy.EnvFrom, corev1.EnvFromSource{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: ref.Name}}})
	}
	job.Spec.Template.Spec.InitContainers = []corev1.Container{proxy}
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{UID: "stage"}, Status: tidev1.StageStatus{PlannerExecution: &tidev1.StagePlannerExecution{ID: "attempt"}}}
	if err := r.jobAuthority().bindStageJobCredentialAuthority(ctx, string(scope.UID), scope.Status.PlannerExecution.ID, p, job); err != nil {
		t.Fatal(err)
	}
	return r, c, p, job
}

func TestStageCredentialIdentityRecovery(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"unchanged", "rotation", "replacement", "missing", "signing rotation", "provider signing override", "missing receipt", "changed sources", "optional source", "changed during validation", "missing startup flag", "missing binding", "changed binding"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, c, p, job := stageCredentialFixture(t)
			var provider corev1.Secret
			if err := c.Get(ctx, client.ObjectKey{Namespace: p.Namespace, Name: "provider"}, &provider); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "missing startup flag":
				job.Spec.Template.Spec.InitContainers[0].Args = nil
			case "missing binding", "changed binding":
				proxy := &job.Spec.Template.Spec.InitContainers[0]
				for i := range proxy.Env {
					if proxy.Env[i].Name == stageCredentialBindingEnv {
						proxy.Env[i].Value = ""
						if scenario == "changed binding" {
							proxy.Env[i].Value = "different"
						}
					}
				}
			case "rotation", "provider signing override":
				provider.Data["ANTHROPIC_API_KEY"] = []byte("rotated-fixture")
				if scenario == "provider signing override" {
					provider.Data[stageSigningKey] = r.Deps.SigningKey
				}
				if err := c.Update(ctx, &provider); err != nil {
					t.Fatal(err)
				}
			case "replacement", "missing":
				if err := c.Delete(ctx, &provider); err != nil {
					t.Fatal(err)
				}
				if scenario == "replacement" {
					provider.UID = "replacement"
					provider.ResourceVersion = ""
					if err := c.Create(ctx, &provider); err != nil {
						t.Fatal(err)
					}
				}
			case "signing rotation":
				r.Deps.SigningKey = []byte(strings.Repeat("x", 32))
			case "missing receipt":
				delete(job.Annotations, stageJobCredentialsAnnotation)
			case "changed sources":
				job.Spec.Template.Spec.InitContainers[0].EnvFrom[1].SecretRef.Name = "second"
			case "optional source":
				job.Spec.Template.Spec.InitContainers[0].EnvFrom[1].SecretRef.Optional = new(true)
			case "changed during validation":
				reads := 0
				r.APIReader = interceptor.NewClient(c, interceptor.Funcs{Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if key.Name == "provider" {
						reads++
						if reads == 2 {
							provider.Data["ANTHROPIC_API_KEY"] = []byte("changed-during-validation")
							if err := cl.Update(ctx, &provider); err != nil {
								return err
							}
						}
					}
					return cl.Get(ctx, key, obj, opts...)
				}})
			}
			before, _ := json.Marshal(job)
			err := r.jobAuthority().checkStageJobCredentials(ctx, p, job)
			if (err != nil) != (scenario != "unchanged") {
				t.Fatalf("credential check error=%v", err)
			}
			after, _ := json.Marshal(job)
			if string(before) != string(after) {
				t.Fatal("credential check rewrote retained Job")
			}
		})
	}
}

func TestStageEndpointCredentialBinding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, c, p, job := stageCredentialFixture(t)
	raw, err := os.ReadFile("../../pkg/dispatch/testdata/inference_endpoint_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var provider dispatch.ProviderSpec
	if err := json.Unmarshal(raw, &provider); err != nil {
		t.Fatal(err)
	}
	raw, err = json.Marshal(provider.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "endpoint", Namespace: p.Namespace, UID: "endpoint-uid"}, Data: map[string][]byte{"api-key": []byte("endpoint-fixture-key")}}
	if err := c.Create(ctx, secret); err != nil {
		t.Fatal(err)
	}
	proxy := &job.Spec.Template.Spec.InitContainers[0]
	proxy.Args = nil
	proxy.Env = []corev1.EnvVar{{Name: "TIDE_TASK_UID", Value: "stage"}, {Name: "TIDE_INFERENCE_ENDPOINT", Value: string(raw)}, {Name: "TIDE_ENDPOINT_API_KEY", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: secret.Name}, Key: "api-key"}}}}
	refs, err := r.jobAuthority().stageCredentialRefsForJob(ctx, p, job)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 4 || refs[3].UID != string(secret.UID) {
		t.Fatal("endpoint credential identity was omitted")
	}
	raw, err = json.Marshal(refs)
	if err != nil {
		t.Fatal(err)
	}
	job.Annotations[stageJobCredentialsAnnotation] = string(raw)
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{UID: "stage"}, Status: tidev1.StageStatus{PlannerExecution: &tidev1.StagePlannerExecution{ID: job.Name}}}
	if err := r.jobAuthority().bindStageJobCredentialAuthority(ctx, string(scope.UID), scope.Status.PlannerExecution.ID, p, job); err != nil {
		t.Fatal(err)
	}
	if err := r.jobAuthority().checkStageJobCredentials(ctx, p, job); err != nil {
		t.Fatal(err)
	}
	secret.Data["api-key"] = []byte("rotated-endpoint-key")
	if err := c.Update(ctx, secret); err != nil {
		t.Fatal(err)
	}
	if err := r.jobAuthority().checkStageJobCredentialAuthority(ctx, p, job); err == nil {
		t.Fatal("changed endpoint key passed credential authority binding")
	}
}
