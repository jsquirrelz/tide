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

// project_vendor_cel_test.go — Phase 54 MIG-03 Task 1: envtest-backed
// admission proof that the SubagentConfig.Vendor / LevelConfig.Vendor
// kubebuilder Enum (D-05 tier 1) rejects unrecognized strings at
// `kubectl apply` while admitting every recognized-but-not-yet-enabled
// value (D-06 — the enabled gate is resolution-time, not admission-time).
//
// Runs against the real API server envtest.Environment spins up in
// suite_test.go's shared BeforeSuite, using k8sClient (the direct,
// uncached client) — enum/OpenAPI-schema validation, like CEL
// XValidation, does NOT run under the fake client (RESEARCH Pitfall 2;
// mirrors verification_immutability_test.go's harness shape).
package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// newVendorCELProject builds a minimal, otherwise-admission-valid Project
// with the given subagent Vendor + optional Task-level Vendor override.
func newVendorCELProject(name, subagentVendor, taskLevelVendor string) *tideprojectv1alpha3.Project {
	spec := tideprojectv1alpha3.ProjectSpec{
		SchemaRevision: "v1alpha3",
		TopologyMode:   tideprojectv1alpha3.TopologyModeStages,
		TargetRepo:     "https://github.com/example/tide.git",
		Subagent: tideprojectv1alpha3.SubagentConfig{
			Vendor: subagentVendor,
		},
	}
	if taskLevelVendor != "" {
		spec.Subagent.Levels.Task = &tideprojectv1alpha3.LevelConfig{Vendor: taskLevelVendor}
	}
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}},
		Spec:       spec,
	}
}

var _ = Describe("Project.Spec.Subagent.Vendor — CEL enum admission (Phase 54 MIG-03 D-05)", Label("envtest", "phase54", "vendor-cel"), func() {
	ctx := context.Background()

	It("rejects an unrecognized subagent.vendor string at admission", func() {
		project := newVendorCELProject("vendor-cel-reject-subagent", "notavendor", "")
		err := k8sClient.Create(ctx, project)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected enum-validation rejection of an unrecognized subagent.vendor, got: %v", err)
	})

	It("rejects an unrecognized subagent.levels.task.vendor string at admission", func() {
		project := newVendorCELProject("vendor-cel-reject-level", "", "notavendor")
		err := k8sClient.Create(ctx, project)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected enum-validation rejection of an unrecognized levels.task.vendor, got: %v", err)
	})

	It("accepts a recognized-but-not-yet-enabled vendor (D-06: enabled gate is resolution-time, not admission-time)", func() {
		project := newVendorCELProject("vendor-cel-accept-openai", "openai", "")
		Expect(k8sClient.Create(ctx, project)).To(Succeed())
		Expect(k8sClient.Delete(ctx, project)).To(Succeed())
	})

	It("accepts a Project with vendor omitted entirely (optional field, no regression for existing Projects)", func() {
		project := newVendorCELProject("vendor-cel-accept-unset", "", "")
		Expect(k8sClient.Create(ctx, project)).To(Succeed())
		Expect(k8sClient.Delete(ctx, project)).To(Succeed())
	})
})

var _ = Describe("Project legacy credential admission", Label("envtest", "credential-hardening"), func() {
	It("rejects each obsolete credential field with migration guidance", func() {
		for _, legacy := range []tideprojectv1alpha3.SecretRefs{
			{AnthropicAPIKey: "obsolete"}, {GitCredentials: "obsolete"},
		} {
			project := newVendorCELProject("legacy-credential-reject", "", "")
			project.Spec.SecretRefs = legacy
			err := k8sClient.Create(context.Background(), project)
			if err == nil {
				Expect(k8sClient.Delete(context.Background(), project)).To(Succeed())
			}
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "obsolete credentials must be rejected: %v", err)
			Expect(err.Error()).To(ContainSubstring("use spec."))
		}
	})

	It("accepts empty legacy fields and current credentials, and rejects obsolete updates", func() {
		project := newVendorCELProject("legacy-credential-empty", "", "")
		project.Spec.ProviderSecretRef = "provider-creds"
		Expect(k8sClient.Create(context.Background(), project)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(context.Background(), project)).To(Succeed()) })
		project.Spec.SecretRefs.GitCredentials = "obsolete"
		err := k8sClient.Update(context.Background(), project)
		Expect(apierrors.IsInvalid(err)).To(BeTrue())
	})
})
