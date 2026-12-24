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
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("Stage endpoint Job defaulting", func() {
	It("preserves the authorized CA volume through actual API storage", func() {
		ctx := context.Background()
		namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{GenerateName: "stage-endpoint-defaults-"}}
		Expect(k8sClient.Create(ctx, namespace)).To(Succeed())
		defer func() { Expect(k8sClient.Delete(ctx, namespace)).To(Succeed()) }()
		raw, err := os.ReadFile("../../pkg/dispatch/testdata/inference_endpoint_golden.json")
		Expect(err).NotTo(HaveOccurred())
		var provider dispatch.ProviderSpec
		Expect(json.Unmarshal(raw, &provider)).To(Succeed())
		provider.Endpoint.Namespaces = []string{namespace.Name}
		provider.Endpoint.CASecretName = "endpoint-ca"
		*provider.Endpoint = provider.Endpoint.WithDigest()
		project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: namespace.Name, UID: "project"}}
		task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: namespace.Name, UID: "task"}}
		raw, err = json.Marshal(dispatch.EnvelopeIn{Provider: provider, SignedToken: "fixture-token", TaskUID: string(task.UID)})
		Expect(err).NotTo(HaveOccurred())
		job, err := podjob.BuildJobSpecChecked(podjob.BuildOptions{Kind: podjob.JobKindPlanner, Project: project, Task: task, ParentObj: task, Level: "stage", PVCName: "workspace", ProjectUID: string(project.UID), SignedToken: "fixture-token", EnvelopeInJSON: raw, SubagentImage: "native:test", CredproxyImage: "proxy:test"})
		Expect(err).NotTo(HaveOccurred())
		job.Spec.Suspend = new(true)
		setStageJobDefaults(job)
		expected := job.DeepCopy()
		Expect(k8sClient.Create(ctx, job)).To(Succeed())
		defer func() { Expect(k8sClient.Delete(ctx, job)).To(Succeed()) }()
		normalized, err := normalizedStageJobSpec(job)
		Expect(err).NotTo(HaveOccurred())
		Expect(apiequality.Semantic.DeepEqual(normalized, &expected.Spec)).To(BeTrue(), "authorized endpoint Job must survive Kubernetes defaulting without widening normalization")
	})
})

func TestStageNamedEndpointCredentialTransport(t *testing.T) {
	t.Parallel()
	for _, role := range []podjob.JobKind{podjob.JobKindPlanner, podjob.JobKindExecutor, podjob.JobKindVerifier} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, c, project, _ := stageCredentialFixture(t)
			// Named endpoints select their own credential; unrelated Project
			// provider Secrets must neither be required nor reach the sidecar.
			project.Spec.ProviderSecretRef = "unavailable-legacy-provider"
			project.Spec.Providers = nil
			raw, err := os.ReadFile("../../pkg/dispatch/testdata/inference_endpoint_golden.json")
			if err != nil {
				t.Fatal(err)
			}
			var provider dispatch.ProviderSpec
			if err := json.Unmarshal(raw, &provider); err != nil {
				t.Fatal(err)
			}
			provider.Endpoint.Namespaces = []string{project.Namespace}
			provider.Endpoint.SecretName = "endpoint"
			provider.Endpoint.CASecretName = "endpoint-ca"
			*provider.Endpoint = provider.Endpoint.WithDigest()
			for _, secret := range []*corev1.Secret{
				{ObjectMeta: metav1.ObjectMeta{Name: "endpoint", Namespace: project.Namespace, UID: "endpoint-uid"}, Data: map[string][]byte{"api-key": []byte("fixture-endpoint")}},
				{ObjectMeta: metav1.ObjectMeta{Name: "endpoint-ca", Namespace: project.Namespace, UID: "ca-uid"}, Data: map[string][]byte{"ca.crt": []byte("fixture-ca")}},
			} {
				if err := c.Create(ctx, secret); err != nil {
					t.Fatal(err)
				}
			}
			task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: project.Namespace, UID: "task"}}
			raw, err = json.Marshal(dispatch.EnvelopeIn{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeIn, TaskUID: string(task.UID), Provider: provider, SignedToken: "fixture-token"})
			if err != nil {
				t.Fatal(err)
			}
			job, err := podjob.BuildJobSpecChecked(podjob.BuildOptions{Kind: role, Level: "task", Project: project, Task: task, ParentObj: task, ProjectUID: string(project.UID), SignedToken: "fixture-token", EnvelopeInJSON: raw, SecretUID: "endpoint-uid", EstimatedCostCents: 10, SubagentImage: "native:test", CredproxyImage: "proxy:test"})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.jobAuthority().bindCredentials(ctx, string(task.UID), job.Name, project, job); err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(job)
			if err := r.jobAuthority().checkStageJobCredentials(ctx, project, job); err != nil {
				t.Fatal(err)
			}
			after, _ := json.Marshal(job)
			if string(before) != string(after) {
				t.Fatal("read-only credential validation changed retained transport")
			}
			for _, scenario := range []string{"legacy envFrom", "optional signing", "different signing", "duplicate signing", "literal signing", "different endpoint key", "missing endpoint profile", "different endpoint env"} {
				t.Run(scenario, func(t *testing.T) {
					changed := job.DeepCopy()
					proxy, err := stageJobContainer(changed.Spec.Template.Spec.InitContainers, podjob.ContainerNameCredproxy)
					if err != nil {
						t.Fatal(err)
					}
					tamperStageEndpointCredential(scenario, changed, proxy)
					if err := r.jobAuthority().checkStageJobCredentials(ctx, project, changed); err == nil {
						t.Fatal("changed endpoint credential transport passed recovery")
					}
				})
			}
			var ca corev1.Secret
			if err := c.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: "endpoint-ca"}, &ca); err != nil {
				t.Fatal(err)
			}
			ca.Data["ca.crt"] = []byte("rotated-ca")
			if err := c.Update(ctx, &ca); err != nil {
				t.Fatal(err)
			}
			if err := r.jobAuthority().checkStageJobCredentials(ctx, project, job); err == nil {
				t.Fatal("rotated endpoint CA passed immutable credential provenance")
			}
		})
	}
}

func tamperStageEndpointCredential(scenario string, job *batchv1.Job, proxy *corev1.Container) {
	if scenario == "legacy envFrom" {
		proxy.EnvFrom = []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "provider"}}}}
	}
	if scenario == "missing endpoint profile" {
		delete(job.Annotations, podjob.EndpointAnnotation)
	}
	for i := range proxy.Env {
		env := &proxy.Env[i]
		if env.Name == stageSigningKey {
			switch scenario {
			case "optional signing":
				env.ValueFrom.SecretKeyRef.Optional = new(true)
			case "different signing":
				env.ValueFrom.SecretKeyRef.Name = "provider"
			case "duplicate signing":
				proxy.Env = append(proxy.Env, *env)
			case "literal signing":
				env.ValueFrom = nil
				env.Value = "fixture-literal-signing"
			}
		}
		if env.Name == "TIDE_ENDPOINT_API_KEY" && scenario == "different endpoint key" {
			env.ValueFrom.SecretKeyRef.Key = "missing-key"
		}
		if env.Name == "TIDE_INFERENCE_ENDPOINT" && scenario == "different endpoint env" {
			env.Value = "{}"
		}
	}
}
