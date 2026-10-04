package controller

import (
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestStageOutcomeRuntimeResolution(t *testing.T) {
	p := &tidev1.Project{}
	s := &tidev1.Stage{}
	s.Namespace = "test"
	p.Spec.Subagent.Levels.Stage = &tidev1.LevelConfig{Vendor: "openai", Model: "stage-native-model"}
	p.Spec.Subagent.Levels.Task = &tidev1.LevelConfig{Vendor: "unsupported", Model: "wrong-task-model"}
	r := &StageReconciler{Deps: PlannerReconcilerDeps{VerifierImage: "example.invalid/outcome@sha256:" + strings.Repeat("b", 64)}}
	provider, image, caps, err := r.resolveStageOutcomeRuntime(p, s)
	if err != nil || provider.Vendor != "openai" || provider.Model != "stage-native-model" || image != r.Deps.VerifierImage || caps.WallClockSeconds != 900 || caps.Iterations != 20 {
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
