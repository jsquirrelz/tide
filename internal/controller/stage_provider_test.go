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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestRolesResolveTheirOwnProfiles(t *testing.T) {
	raw, err := os.ReadFile("../../examples/inference/shared-server-endpoints.json")
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := pkgdispatch.ParseInferenceEndpoints(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	image := "example.invalid/worker@sha256:" + strings.Repeat("a", 64)
	defaults := ProviderDefaults{Endpoints: profiles, Image: image, Models: map[string]string{"stage": "unrelated", "task": "unrelated"}}
	planner := StageReconciler{}
	planner.Deps.HelmProviderDefaults = defaults
	planner.Deps.VerifierImage = image
	executor := TaskReconciler{}
	executor.Deps.HelmProviderDefaults = defaults
	executor.Deps.VerifierImage = image
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "agents"}}
	stage := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Namespace: project.Namespace}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Namespace: project.Namespace}}
	sub := &project.Spec.Subagent
	sub.Levels.Stage = &tidev1.LevelConfig{Endpoint: "planning-model"}
	sub.Levels.Task = &tidev1.LevelConfig{Endpoint: "coding-model"}
	sub.VerifierEndpoint = "planning-model"
	check := func(role, name string, got pkgdispatch.ProviderSpec, err error) {
		t.Helper()
		if err != nil || got.ValidateEndpoint(project.Namespace) != nil || got.EndpointRef != name ||
			got.Endpoint == nil || got.Endpoint.Digest != profiles[name].Digest || got.Model != profiles[name].Model {
			t.Fatalf("%s failed to resolve %s: %v", role, name, err)
		}
	}
	provider := ResolveProvider(project, stagePlannerLevel, defaults)
	check("planner", "planning-model", provider, nil)
	if !vendorOverrideModelSatisfied(project, stagePlannerLevel, provider.Vendor, defaults) {
		t.Error("the named planner's pinned model was ignored")
	}
	if err := planner.checkStageTaskProvider(project, task); err != nil {
		t.Errorf("task proposal: %v", err)
	}
	provider, _, _, err = resolveStageTaskRuntime(project, task, defaults)
	check("executor", "coding-model", provider, err)
	provider, _, _, err = executor.resolveStageTaskCheckRuntime(project, task)
	check("task check", "planning-model", provider, err)
	provider, _, _, err = planner.resolveStageOutcomeRuntime(project, stage)
	check("outcome check", "planning-model", provider, err)

	for _, override := range []*tidev1.DispatchOverride{{Model: profiles["planning-model"].Model}, {Vendor: "anthropic"}} {
		task.Spec.DispatchOverride = override
		if planner.checkStageTaskProvider(project, task) == nil {
			t.Fatal("conflicting proposal accepted")
		}
		if _, _, _, err := resolveStageTaskRuntime(project, task, defaults); err == nil {
			t.Fatal("conflicting executor accepted")
		}
	}
	task.Spec.DispatchOverride = nil
	sub.Levels.Stage.Model = profiles["coding-model"].Model
	if ResolveProvider(project, stagePlannerLevel, defaults).ValidateEndpoint(project.Namespace) == nil {
		t.Fatal("conflicting planner accepted")
	}
	sub.VerifierEndpoint = "missing"
	if _, _, _, err := executor.resolveStageTaskCheckRuntime(project, task); err == nil {
		t.Fatal("unknown verifier fell back")
	}
	task.Namespace = "ungranted"
	if _, _, _, err := resolveStageTaskRuntime(project, task, defaults); err == nil {
		t.Fatal("unauthorized namespace accepted")
	}
}

func TestStageProviderUsesDedicatedConfiguration(t *testing.T) {
	t.Parallel()
	var project tidev1.Project
	if err := json.Unmarshal([]byte(`{"spec":{"subagent":{"model":"global-model","image":"global-image","levels":{"stage":{"model":"stage-model","image":"stage-image","vendor":"openai","params":{"temperature":"0"}},"task":{"model":"task-model","image":"task-image"}}}}}`), &project); err != nil {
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
	if task := ResolveProvider(&project, "task", ProviderDefaults{}); task.Model != "task-model" {
		t.Fatalf("task resolution changed: %+v", task)
	}
}

func TestStageProviderEndpointAndFallback(t *testing.T) {
	t.Parallel()
	profile := pkgdispatch.InferenceEndpoint{Name: "stage-profile", Model: "profile-model", Protocol: "openai-chat", Revision: "v1"}
	defaults := ProviderDefaults{Endpoints: map[string]pkgdispatch.InferenceEndpoint{"stage-profile": profile}, Models: map[string]string{"stage": "stage-default", "task": "task-default"}, Image: "default-image"}
	project := &tidev1.Project{}
	project.Spec.Subagent.Levels.Task = &tidev1.LevelConfig{Model: "task-model", Image: "task-image", Endpoint: "task-profile"}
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
		t.Fatalf("Stage inherited task settings: %+v", resolved)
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
		Expect(stored.Spec.Subagent.Levels.Task).To(BeNil())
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
