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
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestStageTaskCheckRuntimeResolution(t *testing.T) {
	t.Parallel()
	project, task := &tidev1.Project{}, &tidev1.Task{}
	task.Namespace = "test"
	task.Spec.Caps = &tidev1.Caps{WallClockSeconds: 10000, Iterations: 1000}
	r := &TaskReconciler{Deps: TaskReconcilerDeps{VerifierImage: "example.invalid/check@sha256:" + strings.Repeat("b", 64), VerifyDefaults: VerifyDefaults{Vendor: "openai", Model: "fixture-check-model"}}}
	provider, image, caps, err := r.resolveStageTaskCheckRuntime(project, task)
	if err != nil || provider.Vendor != "openai" || provider.Model != "fixture-check-model" || image != r.Deps.VerifierImage || caps.WallClockSeconds != 3600 || caps.Iterations != 50 || caps.InputTokens != defaultInputTokens || caps.OutputTokens != defaultOutputTokens {
		t.Fatalf("independent check runtime did not preserve bounded verifier defaults: %v", err)
	}
	if task.Spec.Caps.WallClockSeconds != 10000 {
		t.Fatal("check resolution mutated authored executor caps")
	}
	for _, unpinned := range []string{"check:latest", ""} {
		r.Deps.VerifierImage = unpinned
		if _, _, _, err := r.resolveStageTaskCheckRuntime(project, task); err == nil {
			t.Fatalf("unpinned check image %q accepted", unpinned)
		}
	}
	r.Deps.VerifierImage = image
	r.Deps.VerifyDefaults.Levels = map[string]dispatch.LevelVerifyDefault{"task": {Panel: &dispatch.VerifyPanel{K: 3, Reduce: dispatch.VerifyPanelReduce{Strategy: "dominance", MinSuccess: 1}}}}
	if _, _, _, err := r.resolveStageTaskCheckRuntime(project, task); err == nil || !strings.Contains(err.Error(), "panels remain unqualified") {
		t.Fatalf("multi-seat verifier panel accepted: %v", err)
	}
	r.Deps.VerifyDefaults.Levels = nil
	r.Deps.VerifyDefaults.Vendor = "unsupported-provider"
	if _, _, _, err := r.resolveStageTaskCheckRuntime(project, task); err == nil {
		t.Fatal("unsupported independent verifier provider accepted")
	}
}
