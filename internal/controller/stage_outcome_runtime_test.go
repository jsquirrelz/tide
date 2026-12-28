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

func TestStageOutcomeRuntimeResolution(t *testing.T) {
	t.Parallel()
	p := &tidev1.Project{}
	s := &tidev1.Stage{}
	s.Namespace = "test"
	p.Spec.Subagent.Levels.Stage = &tidev1.LevelConfig{Vendor: "openai", Model: "stage-native-model"}
	p.Spec.Subagent.Levels.Task = &tidev1.LevelConfig{Vendor: "unsupported", Model: "wrong-task-model"}
	r := &StageReconciler{Deps: PlannerReconcilerDeps{VerifierImage: "example.invalid/outcome@sha256:" + strings.Repeat("b", 64)}}
	provider, image, caps, err := r.resolveStageOutcomeRuntime(p, s)
	if err != nil || provider.Vendor != "openai" || provider.Model != "stage-native-model" || image != r.Deps.VerifierImage || caps.WallClockSeconds != 3600 || caps.Iterations != 50 {
		t.Fatal("outcome runtime borrowed a Task/legacy container or lost verifier bounds", err)
	}
	r.Deps.VerifyDefaults = VerifyDefaults{Vendor: "openai", Model: "independent-verifier"}
	provider, _, _, err = r.resolveStageOutcomeRuntime(p, s)
	if err != nil || provider.Model != "independent-verifier" {
		t.Fatal("independent verifier model override ignored", err)
	}
	r.Deps.VerifierImage = "outcome:latest"
	if _, _, _, err := r.resolveStageOutcomeRuntime(p, s); err == nil {
		t.Fatal("mutable outcome image admitted")
	}
	r.Deps.VerifierImage = image
	r.Deps.VerifyDefaults.Vendor = "unsupported"
	if _, _, _, err := r.resolveStageOutcomeRuntime(p, s); err == nil {
		t.Fatal("unsupported outcome provider admitted")
	}
}
