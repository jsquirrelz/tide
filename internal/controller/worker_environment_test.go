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
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestProjectWorkerEnvironment(t *testing.T) {
	t.Parallel()
	executor := "registry.invalid/tools@sha256:" + strings.Repeat("a", 64)
	verifier := "registry.invalid/independent@sha256:" + strings.Repeat("b", 64)
	fallback := "registry.invalid/default@sha256:" + strings.Repeat("c", 64)
	p := &tidev1.Project{}
	task := &tidev1.Task{}
	task.Namespace = "test"
	p.Spec.Subagent.Image = executor
	p.Annotations = map[string]string{"tideproject.k8s/verification-image": verifier}
	defaults := ProviderDefaults{Models: map[string]string{"task": "gpt-5.4-mini"}, PerLevelVendors: map[string]string{"task": "openai"}}
	v := VerifyDefaults{Vendor: "openai", Model: "reviewer"}
	if _, _, _, err := resolveStageVerifierRuntime(p, "test", "task", fallback, v, defaults); err == nil {
		t.Fatal("unregistered environment silently used a verifier")
	}
}

func TestWorkerEnvironmentSelection(t *testing.T) {
	t.Parallel()
	exec := "registry.invalid:5000/tools@sha256:" + strings.Repeat("a", 64)
	check := "registry.invalid/independent@sha256:" + strings.Repeat("b", 64)
	other := "registry.invalid/fallback@sha256:" + strings.Repeat("c", 64)
	line := exec + " " + check
	for _, bad := range []string{line + "\n" + line, exec, exec + " tag:latest", line + " " + other, " ", "user:password@" + line, strings.ToUpper(line)} {
		if _, err := ParseWorkerEnvironments(bad); err == nil {
			t.Fatal("accepted malformed worker pair")
		}
	}
	pairs, err := ParseWorkerEnvironments(line + "\n" + other + " " + other)
	if err != nil {
		t.Fatal(err)
	}
	p, task := &tidev1.Project{}, &tidev1.Task{}
	task.Namespace = "test"
	p.Spec.Subagent.Image = exec
	p.Spec.Subagent.Model = "gpt-5.4-mini"
	defaults := ProviderDefaults{WorkerEnvironments: pairs, Models: map[string]string{"task": "gpt-5.4-mini"}, PerLevelVendors: map[string]string{"task": "openai"}}
	v := VerifyDefaults{Vendor: "openai", Model: "reviewer"}
	_, base, _, err := resolveStageVerifierRuntime(p, "test", "task", other, v, defaults)
	if err != nil || base != other {
		t.Fatal("changed legacy selection", err)
	}
	p.Annotations = map[string]string{verificationImageAnnotation: check}
	author, image, _, err := resolveStageTaskRuntime(p, task, defaults)
	if err != nil || image != exec || author.Model != "gpt-5.4-mini" {
		t.Fatal("executor selection failed", err)
	}
	for _, level := range []string{"task", "stage"} {
		reviewer, image, caps, err := resolveStageVerifierRuntime(p, "test", level, other, v, defaults)
		if err != nil || image != check || reviewer.Model != "reviewer" || caps.Iterations != 50 {
			t.Fatal("lost independent verifier", level, err)
		}
	}
	task.Spec.DispatchOverride = &tidev1.DispatchOverride{Image: other}
	if _, _, _, err := resolveStageTaskRuntime(p, task, defaults); err == nil {
		t.Fatal("task override escaped environment")
	}
	task.Spec.DispatchOverride = nil
	p.Spec.Subagent.Levels.Task = &tidev1.LevelConfig{Image: other}
	if _, _, _, err := resolveStageTaskRuntime(p, task, defaults); err == nil {
		t.Fatal("level override escaped environment")
	}
	p.Spec.Subagent.Levels.Task = nil
	p.Annotations[verificationImageAnnotation] = other
	if _, _, _, err := resolveStageTaskRuntime(p, task, defaults); err == nil {
		t.Fatal("mixed two authorized pairs")
	}
}
