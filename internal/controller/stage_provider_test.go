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
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageProviderUsesDedicatedConfiguration(t *testing.T) {
	t.Parallel()
	var project tidev1.Project
	if err := json.Unmarshal([]byte(`{"spec":{"subagent":{"model":"global-model","image":"global-image","levels":{"stage":{"model":"stage-model","image":"stage-image","vendor":"openai","params":{"temperature":"0"}},"plan":{"model":"legacy-model","image":"legacy-image"}}}}}`), &project); err != nil {
		t.Fatal(err)
	}
	provider := ResolveProvider(&project, "stage", ProviderDefaults{})
	if provider.Model != "stage-model" || provider.Vendor != "openai" || provider.Params["temperature"] != "0" {
		t.Fatalf("Stage configuration ignored: %+v", provider)
	}
	if image := resolveImage(&project, "stage", ProviderDefaults{}); image != "stage-image" {
		t.Fatalf("Stage image = %q", image)
	}
	project.Spec.Subagent.Model = ""
	if !vendorOverrideModelSatisfied(&project, "stage", "openai", ProviderDefaults{}) {
		t.Fatal("explicit Stage model not recognized by vendor gate")
	}
	if legacy := ResolveProvider(&project, "plan", ProviderDefaults{}); legacy.Model != "legacy-model" {
		t.Fatalf("legacy resolution changed: %+v", legacy)
	}
}

func TestStageProviderEndpointAndFallback(t *testing.T) {
	t.Parallel()
	profile := pkgdispatch.InferenceEndpoint{Name: "stage-profile", Model: "profile-model", Protocol: "openai-chat", Revision: "v1"}
	defaults := ProviderDefaults{Endpoints: map[string]pkgdispatch.InferenceEndpoint{"stage-profile": profile}, Models: map[string]string{"stage": "stage-default", "plan": "legacy-default"}, Image: "default-image"}
	project := &tidev1.Project{}
	project.Spec.Subagent.Levels.Plan = &tidev1.LevelConfig{Model: "legacy-model", Image: "legacy-image", Endpoint: "legacy-profile"}
	project.Spec.Subagent.Levels.Stage = &tidev1.LevelConfig{Endpoint: "stage-profile"}
	resolved := ResolveProvider(project, "stage", defaults)
	if resolved.EndpointRef != "stage-profile" || resolved.Endpoint == nil || resolved.Model != "profile-model" || resolved.Vendor != "openai" {
		t.Fatalf("incorrect Stage profile: %+v", resolved)
	}
	project.Spec.Subagent.Levels.Stage.Model = "stage-override"
	if resolved := ResolveProvider(project, "stage", defaults); resolved.Model != "stage-override" {
		t.Fatalf("Stage model override lost: %+v", resolved)
	}
	project.Spec.Subagent.Levels.Stage = nil
	resolved = ResolveProvider(project, "stage", defaults)
	if resolved.Model != "stage-default" || resolved.EndpointRef != "" || resolveImage(project, "stage", defaults) != "default-image" {
		t.Fatalf("Stage inherited legacy settings: %+v", resolved)
	}
	project.Spec.Subagent.Endpoint = "missing-profile"
	resolved = ResolveProvider(project, "stage", defaults)
	if resolved.EndpointRef != "missing-profile" || resolved.Endpoint != nil {
		t.Fatalf("unknown explicit profile silently replaced: %+v", resolved)
	}
}

var _ = Describe("Stage provider configuration storage", Label("envtest", "stage-provider"), func() {
	It("preserves the dedicated Stage config and its schema validation", func() {
		ctx := context.Background()
		project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "stage-provider-", Namespace: "default", Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, TargetRepo: "https://example.invalid/repo.git", OutcomePrompt: "Deliver the outcome"}}
		project.Spec.Subagent.Levels.Stage = &tidev1.LevelConfig{Model: "stage-model", Vendor: "openai", Image: "example.invalid/stage:fixture", Endpoint: "stage-profile", Params: map[string]string{"temperature": "0"}}
		Expect(k8sClient.Create(ctx, project)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, project)).To(Succeed()) })
		var stored tidev1.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &stored)).To(Succeed())
		Expect(stored.Spec.Subagent.Levels.Stage).To(Equal(project.Spec.Subagent.Levels.Stage))
		Expect(stored.Spec.Subagent.Levels.Plan).To(BeNil())
		for _, mutation := range []string{"vendor", "endpoint"} {
			bad := stored.DeepCopy()
			if mutation == "vendor" {
				bad.Spec.Subagent.Levels.Stage.Vendor = "unsupported"
			} else {
				bad.Spec.Subagent.Levels.Stage.Endpoint = "Invalid/Profile"
			}
			Expect(apierrors.IsInvalid(k8sClient.Update(ctx, bad))).To(BeTrue())
		}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &stored)).To(Succeed())
		Expect(stored.Spec.Subagent.Levels.Stage).To(Equal(project.Spec.Subagent.Levels.Stage))
	})
})
