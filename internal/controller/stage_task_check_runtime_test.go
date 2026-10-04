package controller

import (
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestStageTaskCheckRuntimeResolution(t *testing.T) {
	project, task := &tidev1.Project{}, &tidev1.Task{}
	task.Namespace = "test"
	task.Spec.Caps = &tidev1.Caps{WallClockSeconds: 10000, Iterations: 1000}
	r := &TaskReconciler{Deps: TaskReconcilerDeps{VerifierImage: "example.invalid/check@sha256:" + strings.Repeat("b", 64), VerifyDefaults: VerifyDefaults{Vendor: "openai", Model: "fixture-check-model"}}}
	provider, image, caps, err := r.resolveStageTaskCheckRuntime(project, task)
	if err != nil || provider.Vendor != "openai" || provider.Model != "fixture-check-model" || image != r.Deps.VerifierImage || caps.WallClockSeconds != 900 || caps.Iterations != 20 || caps.InputTokens != 1000000 || caps.OutputTokens != 131072 {
		t.Fatalf("independent check runtime did not preserve bounded verifier defaults: %v", err)
	}
	if task.Spec.Caps.WallClockSeconds != 10000 {
		t.Fatal("check resolution mutated authored executor caps")
	}
	r.Deps.VerifierImage = "check:latest"
	if _, _, _, err := r.resolveStageTaskCheckRuntime(project, task); err == nil {
		t.Fatal("mutable check image accepted")
	}
	r.Deps.VerifierImage = image
	r.Deps.VerifyDefaults.Vendor = "unsupported-provider"
	if _, _, _, err := r.resolveStageTaskCheckRuntime(project, task); err == nil {
		t.Fatal("unsupported independent verifier provider accepted")
	}
}
